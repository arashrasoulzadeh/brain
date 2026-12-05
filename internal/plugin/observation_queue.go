package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const maxObservationAttempts = 3
const observationCapacityDelay = 5 * time.Second
const maxPendingObservations = 10000
const maxPendingProjectObservations = 1000

var ErrObservationCapacity = errors.New("observation queue capacity reached")

type observationDelivery struct {
	ID                  string
	Publisher           WorkerRequest
	Target              WorkerRequest
	Source              string
	Principal           string
	RequireAccessPolicy bool
	DurableHost         bool
	Attempts            int
}

func (r *Registry) bindObservationStorage(storage *SQLiteStorage) {
	r.observationMu.Lock()
	defer r.observationMu.Unlock()
	r.observationStore = storage
}

func (r *Registry) observationStorage() *SQLiteStorage {
	r.observationMu.RLock()
	defer r.observationMu.RUnlock()
	return r.observationStore
}

// RunObservationDelivery is the single-process SQLite delivery loop. A failed
// observer never changes the publisher result. Multi-host delivery requires a
// shared queue with leases and is intentionally not enabled by this adapter.
func (r *Registry) RunObservationDelivery(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	databaseCursor := ""
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			_, _ = r.DrainObservations(now, maxObservationDeliveries)
			databaseCursor = r.runDatabaseObservationTick(ctx, databaseCursor)
		}
	}
}

// DrainObservations is a trusted host operation, not a worker-callable API.
// Queue attempts are serialized; project and grants are checked for every
// delivery, including after process restart.
func (r *Registry) DrainObservations(now time.Time, limit int) (int, error) {
	if limit < 1 || limit > maxObservationDeliveries {
		return 0, ErrInvalidWorkerRequest
	}
	r.observationDrainMu.Lock()
	defer r.observationDrainMu.Unlock()
	store := r.observationStorage()
	if store == nil {
		return 0, nil
	}
	deliveries, err := store.dueObservations(now, limit)
	if err != nil {
		return 0, err
	}
	for i, delivery := range deliveries {
		delivery.Publisher.accessPrincipal = delivery.Principal
		delivery.Publisher.requireAccessPolicy = delivery.RequireAccessPolicy
		delivery.Target.requireAccessPolicy = delivery.RequireAccessPolicy
		delivery.Target.accessPrincipal = pluginAccessPrincipal(delivery.Publisher.PluginID, delivery.Publisher.Version)
		delivery.Target.originPrincipal = delivery.Publisher.originalPrincipal()
		if delivery.DurableHost {
			delivery.Target.durableHostSource = &delivery.Publisher
		} else if delivery.Source == "" {
			delivery.Target.workerObservationSource = &delivery.Publisher
		}
		event, persist, err := r.validateQueuedObservation(delivery)
		// Lack of a compatible Neuron is not an observer execution attempt.
		// Keep the bounded durable queue intact until capacity returns. Never
		// defer an authorization failure, or infer non-execution from a result.
		if err == nil && r.observationAwaitingCapacity(delivery.Target) {
			if err := store.deferObservation(delivery, now.Add(observationCapacityDelay)); err != nil {
				return i, err
			}
			r.recordObservation("observation_waiting_capacity", delivery.Target, delivery.detail())
			continue
		}
		if err == nil {
			response, invokeErr := r.invokeOnce(delivery.Target, true)
			err = invokeErr
			if err == nil && (!response.Success || response.ErrorCode != "") {
				err = errors.New("observation handler failed")
			}
		}
		detail := delivery.Publisher.PluginID + "." + event.Event
		if err == nil && delivery.DurableHost {
			authorizationErr, storageErr := r.finishAuthorizedDurableObservation(store, delivery, persist, now)
			if storageErr != nil {
				return i, storageErr
			}
			if authorizationErr == nil {
				r.recordObservation("observation_delivered", delivery.Target, detail)
				continue
			}
			err = authorizationErr
		}
		if err == nil {
			if err := store.finishObservation(delivery, persist, now); err != nil {
				return i, err
			}
			r.recordObservation("observation_delivered", delivery.Target, detail)
			continue
		}
		// A stale host or unavailable policy authority cannot decide whether
		// this is a permanent denial. Do not spend or delete a queued attempt.
		if delivery.DurableHost && errors.Is(err, ErrLifecycleStorage) {
			return i, err
		}
		permanent := errors.Is(err, ErrGrantDenied) || errors.Is(err, ErrDisabled) ||
			errors.Is(err, ErrNotInstalled) || errors.Is(err, ErrNotRegistered) ||
			errors.Is(err, ErrInvalidWorkerRequest) || errors.Is(err, ErrProjectInvalid) || errors.Is(err, ErrActorDenied)
		if permanent || delivery.Attempts+1 >= maxObservationAttempts {
			if err := store.finishObservation(delivery, false, now); err != nil {
				return i, err
			}
			r.recordObservation("observation_failed", delivery.Target, detail)
			continue
		}
		if err := store.retryObservation(delivery, now); err != nil {
			return i, err
		}
		r.recordObservation("observation_retry", delivery.Target, detail)
	}
	return len(deliveries), nil
}

// Only scheduled handles advertise cluster availability. Preserve existing
// missing/failed legacy-worker retry behavior and never count busy slots as
// absence of compatible capacity.
func (r *Registry) observationAwaitingCapacity(request WorkerRequest) bool {
	r.workerMu.RLock()
	worker := r.workers[request.ProjectID+":"+request.PluginID+"@"+request.Version]
	r.workerMu.RUnlock()
	scheduled, ok := worker.(*ScheduledWorker)
	return ok && scheduled.Ready() && !scheduled.ExecutionAvailable()
}

func (r *Registry) validateQueuedObservation(delivery observationDelivery) (Observation, bool, error) {
	var event Observation
	publisher, target := delivery.Publisher, delivery.Target
	if err := json.Unmarshal(target.Payload, &event); err != nil || event.ID != delivery.ID ||
		event.ProjectID != publisher.ProjectID || target.ProjectID != publisher.ProjectID ||
		event.PluginID != publisher.PluginID || event.Version != publisher.Version ||
		target.Operation != observationPrefix+publisher.PluginID+"/"+event.Event ||
		(delivery.Source != "" && delivery.Source != "host") {
		return event, false, ErrInvalidWorkerRequest
	}
	if _, err := r.resolveProject(target.ProjectID); err != nil {
		return event, false, ErrProjectInvalid
	}
	if delivery.DurableHost {
		if delivery.Source != "host" || delivery.Principal != "host" {
			return event, false, ErrInvalidWorkerRequest
		}
		// Check the durable snapshot before local version/manifest checks
		// can misclassify an event as a permanent failure.
		if err := r.authorizeInvocation(target, true); err != nil {
			return event, false, err
		}
	}
	if delivery.Source == "" {
		if err := r.authorizeInvocation(publisher, false); err != nil {
			return event, false, err
		}
	}
	if version, ok := r.ActiveVersion(target.ProjectID, target.PluginID); ok && version != target.Version {
		return event, false, ErrDisabled
	}
	r.readinessMu.RLock()
	registeredPublisher, published := r.registered[publisher.PluginID+"@"+publisher.Version]
	registeredTarget, subscribed := r.registered[target.PluginID+"@"+target.Version]
	r.readinessMu.RUnlock()
	if !published || !subscribed || !registeredPublisher.Manifest.acceptsObservation(ObservationIntent{Event: event.Event, Payload: event.Payload}, delivery.Source) {
		return event, false, ErrInvalidWorkerRequest
	}
	for _, spec := range registeredPublisher.Manifest.Events {
		if spec.Name == event.Event && spec.ResourceField != "" && !delivery.DurableHost {
			return event, false, ErrGrantDenied
		}
	}
	for _, spec := range registeredTarget.Manifest.Observers {
		if spec.operation() == target.Operation {
			if err := r.authorizeInvocation(target, true); err != nil {
				return event, false, err
			}
			return event, spec.Persist, nil
		}
	}
	return event, false, ErrGrantDenied
}

// Recheck source and recipient authorization while committing a durable
// receipt, so concurrent revocation cannot authorize a success receipt.
func (r *Registry) finishAuthorizedDurableObservation(store *SQLiteStorage, delivery observationDelivery, persist bool, now time.Time) (error, error) {
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	if r.storage != store {
		return nil, ErrLifecycleStorage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := r.reserveRelationalPolicyLocked(ctx, delivery.Target.ProjectID, false)
	if err != nil {
		return nil, ErrLifecycleStorage
	}
	defer tx.Rollback()
	if err := r.authorizeInvocationLocked(delivery.Target, true); err != nil {
		return err, nil
	}
	if err := finishObservationTx(tx, delivery, persist, now); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, tx.Commit()
}
