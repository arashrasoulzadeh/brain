package plugin

import (
	"context"
	"crypto/sha256"
	"database/sql"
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
	if r.storage != store {
		return ErrLifecycleStorage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := r.reserveRelationalPolicyLocked(ctx, projectID, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.publishDurableHostObservationLocked(ctx, reservedObservationHandoff{tx: tx}, projectID, pluginID, version, event, id, 0, payload, nil); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

type observationHandoffEnqueuer interface {
	enqueueObservationHandoff(context.Context, string, string, string, string, int64, []observationDelivery, *databaseWatchPlan, time.Time) error
}

type reservedObservationHandoff struct {
	tx *sql.Tx
}

func (s reservedObservationHandoff) enqueueObservationHandoff(ctx context.Context, projectID, publisher, id, digest string, sourceSequence int64, deliveries []observationDelivery, watches *databaseWatchPlan, now time.Time) error {
	return enqueueObservationHandoffTx(ctx, s.tx, projectID, publisher, id, digest, sourceSequence, deliveries, watches, now)
}

func (r *Registry) publishDurableHostObservationLocked(ctx context.Context, store observationHandoffEnqueuer, projectID, pluginID, version, event, id string, sourceSequence int64, payload json.RawMessage, watches *databaseWatchPlan) error {
	if (pluginID == "database" && event == databaseObservationEvent) != (sourceSequence > 0) || sourceSequence < 0 {
		return ErrInvalidWorkerRequest
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !durableObservationID.MatchString(id) || len(payload) > maxObservationPayload {
		return ErrInvalidWorkerRequest
	}
	fields, err := decodeObservationFields(payload)
	if err != nil {
		return err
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
	return store.enqueueObservationHandoff(ctx, projectID, pluginID, id, hex.EncodeToString(digest[:]), sourceSequence, deliveries, watches, time.Now())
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
	// A stale host must not dispatch a durable event or treat its local
	// policy as authoritative. This is a read, not a reservation across
	// worker execution. The success receipt takes the writer reservation.
	if err := r.checkDurableObservationPolicyLocked(request.executionContext(), request.ProjectID); err != nil {
		return err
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
		var invalidation struct {
			Table string `json:"table"`
		}
		if json.Unmarshal(event.Payload, &invalidation) != nil {
			return ErrInvalidWorkerRequest
		}
		return r.authorizeDatabaseObservationLocked(source.ProjectID, source.Version, invalidation.Table)
	}
	return nil
}

// A stale local snapshot is an availability failure, not proof that the
// event is permanently unauthorized. Leave the queue entry for a current host.
func (r *Registry) checkDurableObservationPolicyLocked(ctx context.Context, projectID string) error {
	store, ok := r.storage.(*SQLiteStorage)
	if !ok || store == nil {
		return ErrLifecycleStorage
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var encoded []byte
	if err := store.db.QueryRowContext(ctx, `SELECT value_json FROM plugin_state
WHERE project_id='' AND namespace='registry' AND state_key='lifecycle'`).Scan(&encoded); err != nil {
		return ErrLifecycleStorage
	}
	if err := r.verifyPolicySnapshotLocked(encoded, projectID, false); err != nil {
		return ErrLifecycleStorage
	}
	return nil
}

// The receipt outlives queue execution, including non-persisted observers.
// It is never time-expired. Database receipts can be reclaimed only after
// PostgreSQL proves the matching event terminal; other sources retain them.
func (s *SQLiteStorage) enqueueObservationHandoff(ctx context.Context, projectID, publisher, id, digest string, sourceSequence int64, deliveries []observationDelivery, watches *databaseWatchPlan, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := enqueueObservationHandoffTx(ctx, tx, projectID, publisher, id, digest, sourceSequence, deliveries, watches, now); err != nil {
		return err
	}
	return tx.Commit()
}

func enqueueObservationHandoffTx(ctx context.Context, tx *sql.Tx, projectID, publisher, id, digest string, sourceSequence int64, deliveries []observationDelivery, watches *databaseWatchPlan, now time.Time) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO plugin_observation_handoffs(project_id,publisher,observation_id,digest,created_at,source_sequence)
VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,publisher,observation_id) DO NOTHING`, projectID, publisher, id, digest, now.UnixMilli(), sourceSequence)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		var previous string
		var previousSequence int64
		if err := tx.QueryRowContext(ctx, `SELECT digest,source_sequence FROM plugin_observation_handoffs WHERE project_id=? AND publisher=? AND observation_id=?`, projectID, publisher, id).Scan(&previous, &previousSequence); err != nil {
			return err
		}
		if previous != digest || (previousSequence != 0 && previousSequence != sourceSequence) {
			return ErrModelConflict
		}
		if previousSequence == 0 && sourceSequence > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE plugin_observation_handoffs SET source_sequence=? WHERE project_id=? AND publisher=? AND observation_id=? AND source_sequence=0`, sourceSequence, projectID, publisher, id); err != nil {
				return err
			}
		}
		return nil
	}
	if len(deliveries) == 0 && watches == nil {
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
	if err := applyDatabaseWatchPlan(ctx, tx, watches, now); err != nil {
		return err
	}
	return nil
}
