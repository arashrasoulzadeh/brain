package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"time"
)

var durableObservationID = regexp.MustCompile(`^[0-9a-f]{64}$`)

const maxObservationHandoffs = 100000
const maxProjectObservationHandoffs = 10000

// PublishDurableHostObservation is a trusted host-only handoff for a committed
// effect with a stable external event identity. It atomically persists the
// selected observer plan and a deduplication receipt in the existing queue.
// A nil error acknowledges durable enqueue, not execution of observers.
// Unlike best-effort publication, missing durable storage, no authorized
// consumer, excessive fanout or a full queue cannot acknowledge a new event.
func (r *Registry) PublishDurableHostObservation(projectID, pluginID, version, event, id string, payload json.RawMessage) error {
	// Database changes require a live PostgreSQL lease, not this generic API.
	if pluginID == "database" && event == databaseObservationEvent {
		return ErrGrantDenied
	}
	store := r.observationStorage()
	if store == nil {
		return ErrLifecycleStorage
	}
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	return r.publishDurableHostObservationLocked(context.Background(), store, projectID, pluginID, version, event, id, payload)
}

func (r *Registry) publishDurableHostObservationLocked(ctx context.Context, store *SQLiteStorage, projectID, pluginID, version, event, id string, payload json.RawMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !durableObservationID.MatchString(id) || len(payload) > maxObservationPayload {
		return ErrInvalidWorkerRequest
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields == nil {
		return ErrInvalidWorkerRequest
	}
	canonical, err := json.Marshal(fields)
	if err != nil {
		return ErrInvalidWorkerRequest
	}
	manifest, err := r.durableObservationManifestLocked(projectID, pluginID, version)
	if err != nil {
		return err
	}
	intent := ObservationIntent{Event: event, Payload: canonical}
	if !manifest.acceptsObservation(intent, "host") {
		return ErrInvalidWorkerRequest
	}
	publisher := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: pluginID, Version: version, accessPrincipal: "host", requireAccessPolicy: r.accessInstalledLocked(projectID)}
	envelope, err := json.Marshal(Observation{ID: id, ProjectID: projectID, PluginID: pluginID, Version: version, Event: event, Payload: canonical})
	if err != nil {
		return ErrInvalidWorkerRequest
	}
	digest := sha256.Sum256(envelope)
	targets := r.observationTargetsLocked(publisher, event, envelope)
	if len(targets) > maxObservationDeliveries {
		return ErrObservationCapacity
	}
	deliveries := make([]observationDelivery, 0, len(targets))
	for _, target := range targets {
		// No observation is allowed to trigger its own publisher.
		if target.PluginID == pluginID {
			continue
		}
		target.Payload = envelope
		target.durableHostSource = &publisher
		if err := r.authorizeInvocationLocked(target, true); err != nil {
			continue
		}
		deliveries = append(deliveries, observationDelivery{ID: id, Publisher: publisher, Target: target, Source: "host", Principal: "host", RequireAccessPolicy: publisher.requireAccessPolicy, DurableHost: true})
	}
	return store.enqueueObservationHandoff(ctx, projectID, pluginID, id, hex.EncodeToString(digest[:]), deliveries, time.Now())
}

// Callers hold lifecycle, readiness and installation locks. Source and target
// must still be the uniquely selected, fully granted and ready versions.
func (r *Registry) durableObservationManifestLocked(projectID, pluginID, version string) (Manifest, error) {
	if !isValidProjectID(projectID) || r.LifecycleStorageHealth() != nil {
		return Manifest{}, ErrLifecycleStorage
	}
	if r.projectResolver != nil {
		model, err := r.projectResolver(projectID)
		if err != nil || model.ID != projectID || !model.Active {
			return Manifest{}, ErrProjectInvalid
		}
	}
	key := pluginID + "@" + version
	registered, ok := r.registered[key]
	installation, installed := r.installations[projectID+":"+key]
	if !ok || !installed || !installation.Enabled || installation.Draining || !r.readiness[key] {
		return Manifest{}, ErrGrantDenied
	}
	if active := r.active[projectID+":"+pluginID]; active != "" {
		if active != version {
			return Manifest{}, ErrGrantDenied
		}
	} else {
		count := 0
		for _, candidate := range r.installations {
			if candidate.ProjectID == projectID && candidate.PluginID == pluginID && candidate.Enabled && !candidate.Draining {
				count++
			}
		}
		if count != 1 {
			return Manifest{}, ErrGrantDenied
		}
	}
	for _, capability := range registered.Manifest.Capabilities {
		if !installation.Grants[capability] {
			return Manifest{}, ErrGrantDenied
		}
	}
	return registered.Manifest, nil
}

func (r *Registry) authorizeDurableHostObservationLocked(request WorkerRequest, observer bool) error {
	source := request.durableHostSource
	if source == nil {
		return nil
	}
	if !observer || source.ProjectID != request.ProjectID || source.PluginID == request.PluginID ||
		request.originalPrincipal() != "host" || request.accessPrincipal != pluginAccessPrincipal(source.PluginID, source.Version) {
		return ErrGrantDenied
	}
	manifest, err := r.durableObservationManifestLocked(source.ProjectID, source.PluginID, source.Version)
	if err != nil {
		return err
	}
	if _, err := r.durableObservationManifestLocked(request.ProjectID, request.PluginID, request.Version); err != nil {
		return err
	}
	var event Observation
	if json.Unmarshal(request.Payload, &event) != nil || !durableObservationID.MatchString(event.ID) || event.ProjectID != source.ProjectID ||
		event.PluginID != source.PluginID || event.Version != source.Version || request.Operation != observationPrefix+source.PluginID+"/"+event.Event ||
		!manifest.acceptsObservation(ObservationIntent{Event: event.Event, Payload: event.Payload}, "host") {
		return ErrInvalidWorkerRequest
	}
	if source.PluginID == "database" && event.Event == databaseObservationEvent {
		var invalidation struct { Table string `json:"table"` }
		if json.Unmarshal(event.Payload, &invalidation) != nil {
			return ErrInvalidWorkerRequest
		}
		return r.authorizeDatabaseObservationLocked(source.ProjectID, source.Version, invalidation.Table)
	}
	return nil
}

// The receipt outlives queue execution, including non-persisted observers.
// It is deliberately never time-expired: upstream may retry after a long
// outage. Bounded capacity fails closed until an upstream-aware cleanup
// protocol is installed; do not silently forget acknowledged identities.
func (s *SQLiteStorage) enqueueObservationHandoff(ctx context.Context, projectID, publisher, id, digest string, deliveries []observationDelivery, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO plugin_observation_handoffs(project_id,publisher,observation_id,digest,created_at)
VALUES(?,?,?,?,?) ON CONFLICT(project_id,publisher,observation_id) DO NOTHING`, projectID, publisher, id, digest, now.UnixMilli())
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		var previous string
		if err := tx.QueryRowContext(ctx, `SELECT digest FROM plugin_observation_handoffs WHERE project_id=? AND publisher=? AND observation_id=?`, projectID, publisher, id).Scan(&previous); err != nil {
			return err
		}
		if previous != digest {
			return ErrModelConflict
		}
		return tx.Commit()
	}
	if len(deliveries) == 0 {
		return ErrGrantDenied
	}
	var global, scoped int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM plugin_observation_handoffs`).Scan(&global); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM plugin_observation_handoffs WHERE project_id=?`, projectID).Scan(&scoped); err != nil {
		return err
	}
	if global > maxObservationHandoffs || scoped > maxProjectObservationHandoffs {
		return ErrObservationCapacity
	}
	for _, delivery := range deliveries {
		if err := enqueueSQLiteObservation(tx, delivery, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
