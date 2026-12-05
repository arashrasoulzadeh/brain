package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

const databaseObservationEvent = "tableChanged"
const databaseObservationBatch = 4

// The first database consumer is a control-plane table invalidation. It never
// exports row contents, identifiers, old/new scopes or application user events.
func (r *Registry) authorizeDatabaseObservationSourceLocked(projectID, version string) error {
	if _, err := r.durableObservationManifestLocked(projectID, "database", version); err != nil {
		return err
	}
	installation := r.installations[projectID+":database@"+version]
	if installation.Config["observationDelivery"] != true || !r.accessInstalledLocked(projectID) {
		return ErrGrantDenied
	}
	return nil
}

func (r *Registry) authorizeDatabaseObservationLocked(projectID, version, table string) error {
	if err := r.authorizeDatabaseObservationSourceLocked(projectID, version); err != nil {
		return err
	}
	if _, err := database.QuoteIdentifier(table); err != nil || strings.HasPrefix(table, "_brain_") {
		return ErrGrantDenied
	}
	installation := r.installations[projectID+":database@"+version]
	manifest := r.registered["database@"+version].Manifest
	route, exists := manifest.Route("database.changes.list")
	if !exists || route.Auth != "operator" || route.Capability != "database.changes.read" || route.ResourceField != "table" ||
		!installation.Resources[route.Capability][table] {
		return ErrGrantDenied
	}
	payload, _ := json.Marshal(map[string]string{"table": table})
	return r.authorizeInvocationLocked(WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: "database", Version: version, Operation: route.Operation, Payload: payload, accessPrincipal: "host", requireAccessPolicy: true}, false)
}

// DrainDatabaseObservations uses the existing durable observation worker loop.
// Registry locks and the shared policy reservation precede the PostgreSQL
// lease transaction. No worker executes under these locks: observer execution
// is a later turn of the shared observation queue.
func (r *Registry) DrainDatabaseObservations(ctx context.Context, projectID, version string) (int, error) {
	if _, err := database.Names(projectID); err != nil {
		return 0, ErrProjectInvalid
	}
	r.storagePlannerMu.RLock()
	planner, ok := r.storagePlanner.(relationalStoragePlanner)
	r.storagePlannerMu.RUnlock()
	queue := r.observationStorage()
	if !ok || planner.relational == nil || queue == nil {
		return 0, ErrStoredResourceMissing
	}
	// Match the existing authenticated invocation lock order. Session and
	// account mutations cannot interleave with local recipient selection.
	_, unlockAuth := r.lockStorageInvocation(WorkerRequest{ProjectID: projectID, PluginID: "auth"})
	defer unlockAuth()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	guard := func() error {
		return r.authorizeDatabaseObservationSourceLocked(projectID, version)
	}
	delivery := fencedDatabaseDeliveryStore{registry: r, store: planner.relational, projectID: projectID}
	finished, err := database.DrainChangeBatch(ctx, delivery, databaseObservationBatch, time.Minute, guard, func(eventCtx context.Context, event database.DeliveryEvent) database.DeliveryOutcome {
		if !event.Lease.Scoped {
			return database.DeliveryOutcome{Status: "dead", Code: "invalid"}
		}
		table := event.Lease.Table
		authorize := func() error { return r.authorizeDatabaseObservationLocked(projectID, version, table) }
		err := r.handoffDatabaseObservationLocked(eventCtx, planner.relational, queue, projectID, version, event, authorize)
		switch {
		case err == nil:
			return database.DeliveryOutcome{Status: "delivered"}
		case errors.Is(err, database.ErrSchemaDrift), errors.Is(err, database.ErrScopeRequired):
			return database.DeliveryOutcome{Status: "dead", Code: "invalid"}
		case errors.Is(err, ErrGrantDenied), errors.Is(err, ErrActorDenied):
			return database.DeliveryOutcome{Status: "retry", Code: "denied"}
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, database.ErrDeliveryLease):
			return database.DeliveryOutcome{Status: "retry", Code: "timeout"}
		default:
			return database.DeliveryOutcome{Status: "retry", Code: "unavailable"}
		}
	})
	if err != nil {
		return finished, err
	}
	return finished, r.reclaimDatabaseHandoffs(ctx, planner.relational, queue, projectID, guard)
}

// handoffDatabaseObservationLocked holds the shared policy writer from
// before the native lease transaction through the durable SQLite commit.
// Recipient selection and insertion therefore cannot straddle a policy or
// session change. The native lease is acknowledged only in a later, separately
// fenced transaction; the receipt makes a failed acknowledgment recoverable.
func (r *Registry) handoffDatabaseObservationLocked(ctx context.Context, store *database.Store, queue *SQLiteStorage, projectID, version string, event database.DeliveryEvent, authorize func() error) error {
	tx, err := r.reserveRelationalPolicyLocked(ctx, projectID, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return store.WithLeasedChange(ctx, event.Lease, authorize, func(handoffCtx context.Context) error {
		watches, err := r.planDatabaseWatchesLocked(handoffCtx, queue, projectID, version, event.Lease)
		if err != nil {
			return err
		}
		payload, _ := json.Marshal(database.TableInvalidation{Table: event.Lease.Table})
		if err := r.publishDurableHostObservationLocked(handoffCtx, reservedObservationHandoff{tx: tx}, projectID, "database", version, databaseObservationEvent, event.ID, event.Lease.Sequence, payload, watches); err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		if err := handoffCtx.Err(); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if r.webSockets != nil && watches != nil && len(watches.Watches) > 0 {
			r.webSockets.notify(socketWatchKey{projectID, "database", version, event.Lease.Table})
		}
		return nil
	})
}

// Fair, single-project batches reuse the existing observation scheduler rather
// than spawning independent workers or scanning all projects every tick.
func (r *Registry) runDatabaseObservationTick(ctx context.Context, after string) string {
	type candidate struct{ key, project, version string }
	var candidates []candidate
	r.installationMu.RLock()
	for _, installation := range r.installations {
		if installation.PluginID == "database" && installation.Enabled && !installation.Draining && installation.Config["observationDelivery"] == true {
			candidates = append(candidates, candidate{installation.ProjectID + "@" + installation.Version, installation.ProjectID, installation.Version})
		}
	}
	r.installationMu.RUnlock()
	if len(candidates) == 0 || ctx.Err() != nil {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].key < candidates[j].key })
	index := sort.Search(len(candidates), func(i int) bool { return candidates[i].key > after })
	if index == len(candidates) {
		index = 0
	}
	selected := candidates[index]
	_, _ = r.DrainDatabaseObservations(ctx, selected.project, selected.version)
	return selected.key
}
