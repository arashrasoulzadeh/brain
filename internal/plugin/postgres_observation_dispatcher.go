package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

// HandoffPostgresDatabaseChanges claims committed PostgreSQL outbox events
// across independent hosts, rotates matching PostgreSQL watches, enqueues
// observer deliveries into PostgreSQL _brain_observation_queue, wakes local
// WebSockets, and acknowledges outbox rows—all fenced by pinned project policy.
func (r *Registry) HandoffPostgresDatabaseChanges(ctx context.Context, store *database.Store, projectID, version string, limit int, leaseTTL time.Duration) (int, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) || limit < 1 || limit > 64 {
		return 0, ErrInvalidWorkerRequest
	}
	if leaseTTL <= 0 {
		leaseTTL = time.Minute
	}
	policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyCtx, ctx.Err)
	if err != nil {
		return 0, relationalError(err)
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return 0, err
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return view.authorizeDatabaseObservationSourceLocked(projectID, version)
	}
	pinPolicy := func(base context.Context) (context.Context, error) {
		return database.WithPinnedProjectPolicy(base, snapshot, func(current database.ProjectPolicySnapshot) error {
			if current.Revision != snapshot.Revision || !bytes.Equal(current.Document, snapshot.Document) {
				return ErrActorDenied
			}
			return guard()
		})
	}
	delivCtx, err := pinPolicy(project.WithCaller(ctx, projectID, database.DeliveryPrincipal))
	if err != nil {
		return 0, relationalError(err)
	}
	obsCtx, err := pinPolicy(project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal))
	if err != nil {
		return 0, relationalError(err)
	}
	events, err := store.ClaimChanges(delivCtx, limit, leaseTTL, guard)
	if err != nil {
		return 0, relationalError(err)
	}
	finished := 0
	for _, ev := range events {
		if !ev.Scoped {
			_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, guard)
			continue
		}
		table := ev.Table
		tableGuard := func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return view.authorizeDatabaseObservationLocked(projectID, version, table)
		}
		rotated, rotErr := store.RotateDatabaseWatchesForChange(delivCtx, version, ev, func(principal, sessionDigest string) error {
			return nil
		}, tableGuard)
		if rotErr != nil {
			_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "retry", Code: "denied"}, guard)
			continue
		}
		stableID, idErr := database.StableChangeID(projectID, ev)
		if idErr != nil {
			_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, guard)
			continue
		}
		payload, _ := json.Marshal(database.TableInvalidation{Table: table})
		deliveries := view.selectPostgresObservationDeliveries(projectID, "database", version, databaseObservationEvent, payload)
		if len(deliveries) > 0 {
			items := make([]database.ObservationQueueItem, 0, len(deliveries))
			for _, d := range deliveries {
				rawDelivery, _ := json.Marshal(d)
				items = append(items, database.ObservationQueueItem{
					TargetPlugin:  d.PluginID,
					TargetVersion: d.Version,
					Envelope:      rawDelivery,
				})
			}
			digestSum := sha256.Sum256(payload)
			plan := database.ObservationHandoff{
				Publisher:      "database",
				ID:             stableID,
				Digest:         hex.EncodeToString(digestSum[:]),
				SourceSequence: ev.Sequence,
				Deliveries:     items,
			}
			if err := store.WithinProject(obsCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				return database.EnqueueObservationHandoff(ctx, tx, ns, plan)
			}, tableGuard); err != nil {
				_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, guard)
				continue
			}
		}
		// Match and enqueue durable filtered record-change function triggers atomically
		// (automatically suppressed when ev.AsyncSource is true to prevent recursion,
		// while watches and realtime subscriptions above still fire).
		if !ev.AsyncSource {
			if err := store.WithinProject(delivCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				_, err := database.MatchAndEnqueueRecordTriggers(ctx, tx, ns, ev)
				return err
			}, tableGuard); err != nil {
				_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, guard)
				continue
			}
		}
		if err := store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "delivered"}, tableGuard); err != nil {
			continue
		}
		if r.webSockets != nil && rotated > 0 {
			r.webSockets.notify(socketWatchKey{projectID, "database", version, table})
		}
		finished++
	}
	return finished, nil
}

type postgresQueuedDelivery struct {
	PluginID  string          `json:"plugin_id"`
	Version   string          `json:"version"`
	Operation string          `json:"operation"`
	Payload   json.RawMessage `json:"payload"`
}

func (r *Registry) selectPostgresObservationDeliveries(projectID, sourcePlugin, sourceVersion, eventName string, payload []byte) []postgresQueuedDelivery {
	var out []postgresQueuedDelivery
	for _, inst := range r.installations {
		if inst.ProjectID != projectID || !inst.Enabled || inst.Draining || inst.PluginID == sourcePlugin {
			continue
		}
		reg, ok := r.registered[inst.PluginID+"@"+inst.Version]
		if !ok || !r.readiness[inst.PluginID+"@"+inst.Version] {
			continue
		}
		for _, sub := range reg.Manifest.Observers {
			if sub.Plugin == sourcePlugin && sub.Event == eventName {
				if !inst.Grants[sub.Capability] {
					continue
				}
				out = append(out, postgresQueuedDelivery{
					PluginID:  inst.PluginID,
					Version:   inst.Version,
					Operation: sub.operation(),
					Payload:   append(json.RawMessage(nil), payload...),
				})
				if len(out) >= maxObservationDeliveries {
					return out
				}
			}
		}
	}
	return out
}

// DrainPostgresObservations claims leased deliveries from PostgreSQL
// _brain_observation_queue across independent hosts (FOR UPDATE SKIP LOCKED),
// executes observer workers with recursion prevention, and finishes or retries
// under pinned project policy.
func (r *Registry) DrainPostgresObservations(ctx context.Context, store *database.Store, projectID string, limit int, leaseTTL time.Duration) (int, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) || limit < 1 || limit > 32 {
		return 0, ErrInvalidWorkerRequest
	}
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Second
	}
	policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyCtx, ctx.Err)
	if err != nil {
		return 0, relationalError(err)
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return 0, err
	}
	obsCtx, err := database.WithPinnedProjectPolicy(
		project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal),
		snapshot,
		func(current database.ProjectPolicySnapshot) error {
			if current.Revision != snapshot.Revision || !bytes.Equal(current.Document, snapshot.Document) {
				return ErrActorDenied
			}
			return ctx.Err()
		},
	)
	if err != nil {
		return 0, relationalError(err)
	}
	claims, err := store.ClaimObservations(obsCtx, limit, leaseTTL, ctx.Err)
	if err != nil {
		return 0, relationalError(err)
	}
	delivered := 0
	for _, claim := range claims {
		var d postgresQueuedDelivery
		if json.Unmarshal(claim.Envelope, &d) != nil || d.PluginID != claim.Key.TargetPlugin || d.Version != claim.Key.TargetVersion {
			_ = store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, false, ctx.Err)
			continue
		}
		targetGuard := func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return view.authorizePostgresObserverDelivery(projectID, d.PluginID, d.Version, d.Operation)
		}
		if err := targetGuard(); err != nil {
			_ = store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "retry", Code: "denied"}, false, ctx.Err)
			continue
		}
		key := projectID + ":" + d.PluginID + "@" + d.Version
		r.workerMu.RLock()
		worker := r.workers[key]
		r.workerMu.RUnlock()
		if worker == nil || !worker.Ready() {
			_ = store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, false, ctx.Err)
			continue
		}
		req := WorkerRequest{
			Protocol:  r.HostAPI,
			ProjectID: projectID,
			PluginID:  d.PluginID,
			Version:   d.Version,
			Operation: d.Operation,
			Payload:   d.Payload,
		}
		resp, invokeErr := InvokeForProject(worker, req, r.HostAPI, projectID)
		if invokeErr != nil || !resp.Success || resp.ErrorCode != "" {
			code := "consumer_error"
			if errors.Is(invokeErr, ErrInvalidWorkerRequest) {
				code = "invalid"
			}
			_ = store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "retry", Code: code}, false, ctx.Err)
			continue
		}
		// Recursion prevention: observer responses cannot trigger further observation fanout.
		if len(resp.Observations) != 0 {
			_ = store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, false, ctx.Err)
			continue
		}
		if err := store.FinishObservation(obsCtx, claim.Key, claim.Token, database.DeliveryOutcome{Status: "delivered"}, true, targetGuard); err == nil {
			delivered++
		}
	}
	return delivered, nil
}

func (r *Registry) authorizePostgresObserverDelivery(projectID, pluginID, version, operation string) error {
	inst, ok := r.installations[projectID+":"+pluginID+"@"+version]
	if !ok || !inst.Enabled || inst.Draining || inst.Version != version {
		return ErrGrantDenied
	}
	if !r.readiness[pluginID+"@"+version] {
		return ErrGrantDenied
	}
	reg, ok := r.registered[pluginID+"@"+version]
	if !ok {
		return ErrNotRegistered
	}
	for _, sub := range reg.Manifest.Observers {
		if sub.operation() == operation && inst.Grants[sub.Capability] {
			return nil
		}
	}
	return ErrGrantDenied
}
