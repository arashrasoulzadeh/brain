package plugin

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (r *Registry) BindSupervisor(supervisor *Supervisor) {
	r.supervisor = supervisor
}

func (r *Registry) BindWebSocketRegistry(webSockets *WebSocketRegistry) {
	r.webSockets = webSockets
}

func (r *Registry) BindWorkerFactory(factory func(projectID, pluginID, version string) (ContractWorker, error)) error {
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if r.scheduledOnly {
		return ErrWorkerUnavailable
	}
	r.workerFactory = factory
	return nil
}

// BindScheduledWorkerFactory selects an irreversible startup execution mode.
// The registry must not contain any previously bound workers or factory.
func (r *Registry) BindScheduledWorkerFactory(factory func(projectID, pluginID, version string) (*ScheduledWorker, error)) error {
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if factory == nil || r.scheduledOnly || r.workerFactory != nil || len(r.workers) != 0 {
		return ErrInvalidWorkerRequest
	}
	r.scheduledOnly = true
	r.workerFactory = func(projectID, pluginID, version string) (ContractWorker, error) {
		worker, err := factory(projectID, pluginID, version)
		if err != nil {
			return nil, err
		}
		if !matchesScheduledWorker(worker, projectID, pluginID, version) {
			return nil, ErrInvalidWorkerRequest
		}
		return worker, nil
	}
	return nil
}

func (r *Registry) scheduledExecutionRequired() bool {
	r.workerMu.RLock()
	defer r.workerMu.RUnlock()
	return r.scheduledOnly
}

func matchesScheduledWorker(worker *ScheduledWorker, projectID, pluginID, version string) bool {
	return worker != nil && worker.artifact != nil && worker.project == projectID &&
		worker.artifact.key.ID == pluginID && worker.artifact.key.Version == version
}

func (r *Registry) resolveProject(id string) (ProjectSnapshot, error) {
	r.readinessMu.RLock()
	resolve := r.projectResolver
	r.readinessMu.RUnlock()
	if resolve == nil {
		// Standalone registry fixtures have no project store.
		return ProjectSnapshot{ID: id, Active: true}, nil
	}
	model, err := resolve(id)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	if model.ID != id || !model.Active {
		return ProjectSnapshot{}, ErrProjectInvalid
	}
	return model, nil
}

// BindWorker attaches the host-created runtime worker for one project plugin.
// Lifecycle state remains authoritative; a bound worker alone can never execute.
func (r *Registry) BindWorker(projectID, id, version string, worker ContractWorker) error {
	if !isValidProjectID(projectID) || id == "" || version == "" || worker == nil {
		return ErrInvalidWorkerRequest
	}
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if r.scheduledOnly {
		scheduled, ok := worker.(*ScheduledWorker)
		if !ok || !matchesScheduledWorker(scheduled, projectID, id, version) {
			return ErrInvalidWorkerRequest
		}
	}
	r.workers[projectID+":"+id+"@"+version] = worker
	return nil
}

func (r *Registry) UnbindWorker(projectID, id, version string) {
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	delete(r.workers, projectID+":"+id+"@"+version)
}

// Invoke executes only an installed, ready, enabled and fully granted plugin.
func (r *Registry) Invoke(request WorkerRequest) (WorkerResponse, error) {
	return r.invokeWithGuard(request, nil)
}

func (r *Registry) invokeWithGuard(request WorkerRequest, guard func() error) (WorkerResponse, error) {
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, err
	}
	if err := validatePayloadProject(request); err != nil {
		return WorkerResponse{}, err
	}
	if guard != nil {
		if err := guard(); err != nil {
			return WorkerResponse{}, err
		}
	}
	if response, handled, err := r.invokePluginCall(request); handled {
		if err == nil && guard != nil {
			if err := guard(); err != nil {
				return WorkerResponse{}, err
			}
		}
		return response, err
	}
	response, err := r.invokeUsingWorker(request, false, nil, guard)
	return r.finishWorkerInvocation(request, response, err)
}

func (r *Registry) finishWorkerInvocation(request WorkerRequest, response WorkerResponse, err error) (WorkerResponse, error) {
	intents := response.Observations
	response.Observations = nil
	// invokeOnce releases storage, installation and readiness locks before delivery.
	if err == nil && response.Success && response.ErrorCode == "" {
		r.deliverObservations(request, intents)
	}
	return response, err
}

func (r *Registry) invokeOnce(request WorkerRequest, observer bool) (WorkerResponse, error) {
	return r.invokeUsingWorker(request, observer, nil, nil)
}

// invokeUsingWorker is shared by installed workers and credential-bound external
// workers. Only the trusted broker boundary can supply a worker override.
func (r *Registry) invokeUsingWorker(request WorkerRequest, observer bool, override ContractWorker, commitGuard func() error) (WorkerResponse, error) {
	if err := ValidateWorkerRequest(request, r.HostAPI); err != nil {
		return WorkerResponse{}, err
	}
	if err := validatePayloadProject(request); err != nil {
		return WorkerResponse{}, err
	}
	model, err := r.resolveProject(request.ProjectID)
	if err != nil {
		return WorkerResponse{}, err
	}
	request.Project = &model
	// Serialize read/modify/write plans for the same project and plugin.
	planner, unlock := r.lockStorageInvocation(request)
	defer unlock()
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, err
	}
	if err := r.authorizeInvocation(request, observer); err != nil {
		return WorkerResponse{}, err
	}
	if request.PluginID == "database" {
		if _, ok := planner.(relationalStoragePlanner); !ok {
			return WorkerResponse{}, ErrStoredResourceMissing
		}
	}
	key := request.ProjectID + ":" + request.PluginID + "@" + request.Version
	worker := override
	r.workerMu.RLock()
	if r.scheduledOnly && override != nil {
		r.workerMu.RUnlock()
		return WorkerResponse{}, ErrWorkerUnavailable
	}
	if worker == nil {
		worker = r.workers[key]
	}
	r.workerMu.RUnlock()
	if worker == nil || !worker.Ready() {
		return WorkerResponse{}, ErrWorkerNotReady
	}

	if !observer && override == nil {
		if result, handled, err := r.invokeModel(request); handled {
			return result, err
		}
	}

	// Prepare reads and proposed writes, but do not mutate durable state until
	// the worker has succeeded and lifecycle and grants have been rechecked.
	if planner == nil && (request.functionRead || requiresDurableAdminSnapshot(request)) {
		return WorkerResponse{}, ErrStoredResourceMissing
	}
	// The durable player ticket planner needs the host-validated installation
	// configuration to pin the expiry at creation. Never read a caller's context.
	if isMatchedArenaStart(request) || isMatchedRoomProvision(request) || request.PluginID == "matchmaking" && (request.Operation == "matchmaking.player.queue" || isMatchmakingPair(request)) {
		context, err := r.invocationContext(request, observer)
		if err != nil {
			return WorkerResponse{}, err
		}
		request.HostContext = context
	}
	prepared := request
	var commit func() error
	var atomicCommit func(*WorkerResponse, []observationDelivery) error
	if planner != nil {
		var err error
		_, relationalRead := planner.(relationalStoragePlanner)
		if request.functionRead && !(relationalRead && request.PluginID == "database") {
			// Other function reads cannot use response-dependent writes or commit effects.
			prepared, commit, err = planner.Prepare(request)
			if commit != nil {
				return WorkerResponse{}, ErrGrantDenied
			}
		} else if responsePlanner, ok := planner.(interface {
			prepareResponseWithObservations(WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error)
		}); ok {
			prepared, atomicCommit, err = responsePlanner.prepareResponseWithObservations(request)
		} else {
			prepared, commit, err = planner.Prepare(request)
		}
		if err != nil {
			return WorkerResponse{}, err
		}
		if prepared.ProjectID != request.ProjectID || prepared.PluginID != request.PluginID || prepared.Version != request.Version || prepared.Operation != request.Operation || prepared.Protocol != request.Protocol {
			return WorkerResponse{}, ErrInvalidWorkerRequest
		}
		// A trusted storage planner may enrich a payload but must never
		// substitute a different resource after authorization.
		r.readinessMu.RLock()
		route, _ := r.registered[request.PluginID+"@"+request.Version].Manifest.Route(request.Operation)
		r.readinessMu.RUnlock()
		if route.ResourceField != "" {
			before, beforeErr := invocationResource(request, route)
			after, afterErr := invocationResource(prepared, route)
			if beforeErr != nil || afterErr != nil || before != after {
				return WorkerResponse{}, ErrInvalidWorkerRequest
			}
		}
	}
	hostContext, err := r.invocationContext(request, observer)
	if err != nil {
		return WorkerResponse{}, err
	}
	if err := validateConfiguredFileUpload(request, hostContext.Config); err != nil {
		return WorkerResponse{}, err
	}
	prepared.HostContext = hostContext
	prepared.Project = &model
	prepared = prepared.WithContext(request.executionContext())
	response, err := InvokeForProject(worker, prepared, r.HostAPI, request.ProjectID)
	if err != nil || !response.Success || response.ErrorCode != "" {
		// A failed response-aware operation must never expose private state.
		if request.PluginID == "auth" && atomicCommit != nil {
			response.Payload = nil
			if response.ErrorCode != "" {
				response.ErrorCode = "authentication failed"
			}
		}
		return response, err
	}
	if response.Protocol != request.Protocol || (request.functionRead && len(response.Observations) != 0) {
		return WorkerResponse{}, ErrInvalidWorkerRequest
	}
	if _, err := r.resolveProject(request.ProjectID); err != nil {
		return WorkerResponse{}, err
	}
	if commitGuard != nil {
		if err := commitGuard(); err != nil {
			return WorkerResponse{}, err
		}
	}
	var deliveries []observationDelivery
	if atomicCommit != nil && !observer {
		deliveries = r.planWorkerObservations(request, response.Observations)
	}
	if request.httpRoute != nil || request.durableHostSource != nil || request.workerObservationSource != nil {
		r.lifecycleMu.RLock()
		defer r.lifecycleMu.RUnlock()
	}
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	if err := r.authorizeInvocationLocked(request, observer); err != nil {
		return WorkerResponse{}, err
	}
	// A cancelled caller must not authorize a new commit. Once a durable
	// transaction has started, cancellation cannot undo committed effects.
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, err
	}
	if atomicCommit != nil {
		if err := atomicCommit(&response, deliveries); err != nil {
			return WorkerResponse{}, err
		}
		if request.PluginID == "games" && request.Operation == "games.player.move" && request.httpRoute != nil && r.webSockets != nil {
			r.webSockets.notify(socketWatchKey{request.ProjectID, request.PluginID, request.Version, request.httpRoute.Params[request.httpRoute.ResourceField]})
		}
		for _, delivery := range deliveries {
			r.recordObservation("observation_queued", delivery.Target, delivery.detail())
		}
		if !observer {
			r.recordCommittedAdminObservationsLocked(request, response.Observations, "")
		}
		response.Observations = nil
	} else if commit != nil {
		if err := commit(); err != nil {
			return WorkerResponse{}, err
		}
	}
	return response, nil
}

func (r *Registry) authorizeInvocation(request WorkerRequest, observer bool) error {
	if request.httpRoute != nil || request.durableHostSource != nil || request.workerObservationSource != nil {
		r.lifecycleMu.RLock()
		defer r.lifecycleMu.RUnlock()
	}
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	return r.authorizeInvocationLocked(request, observer)
}

func (r *Registry) authorizeInvocationLocked(request WorkerRequest, observer bool) error {
	if request.httpRoute != nil {
		if err := r.checkHTTPRouteLocked(request); err != nil {
			return err
		}
	}
	if err := r.authorizeDurableHostObservationLocked(request, observer); err != nil {
		return err
	}
	if source := request.workerObservationSource; source != nil {
		// A persisted worker event cannot carry more authority than its
		// original publisher. Recheck under the same locks as the effect.
		if !observer || source.ProjectID != request.ProjectID ||
			source.workerObservationSource != nil || source.durableHostSource != nil ||
			request.accessPrincipal != pluginAccessPrincipal(source.PluginID, source.Version) ||
			request.originalPrincipal() != source.originalPrincipal() {
			return ErrGrantDenied
		}
		if active := r.active[source.ProjectID+":"+source.PluginID]; active != "" && active != source.Version {
			return ErrDisabled
		}
		if active := r.active[request.ProjectID+":"+request.PluginID]; active != "" && active != request.Version {
			return ErrDisabled
		}
		if err := r.authorizeInvocationLocked(*source, false); err != nil {
			return err
		}
	}
	if request.requireAccessPolicy && !r.accessInstalledLocked(request.ProjectID) {
		return ErrActorDenied
	}
	if err := r.LifecycleStorageHealth(); err != nil {
		return err
	}
	if r.projectResolver != nil {
		model, err := r.projectResolver(request.ProjectID)
		if err != nil || model.ID != request.ProjectID || !model.Active {
			return ErrProjectInvalid
		}
	}
	manifestKey := request.PluginID + "@" + request.Version
	installation, installed := r.installations[request.ProjectID+":"+manifestKey]
	if !installed {
		return ErrNotInstalled
	}
	if !installation.Enabled || (installation.Draining && (installation.DrainUntil.IsZero() || !time.Now().Before(installation.DrainUntil))) {
		return ErrDisabled
	}
	if !r.readiness[manifestKey] {
		return ErrNotReady
	}
	registered, exists := r.registered[manifestKey]
	if !exists {
		return ErrGrantDenied
	}
	route, declared := registered.Manifest.Route(request.Operation)
	if request.functionRead && (!declared || !validFunctionReadRoute(registered.Manifest, route) || !route.FunctionRead || installation.Draining || !strings.HasPrefix(request.accessPrincipal, "operator:") || !validAccessPrincipal(request.accessPrincipal)) {
		return ErrGrantDenied
	}
	observerResource := ""
	if observer {
		if installation.Draining {
			return ErrDisabled
		}
		for _, subscription := range registered.Manifest.Observers {
			if subscription.operation() == request.Operation {
				route, declared = Route{Capability: subscription.Capability}, true
				var err error
				observerResource, err = r.observerResourceLocked(request, subscription)
				if err != nil {
					return err
				}
				if resources := installation.Resources[route.Capability]; (subscription.ResourceField != "" || len(resources) > 0) && !resources[observerResource] {
					return ErrGrantDenied
				}
				break
			}
		}
	}
	if !declared || route.Helper == "host.admin" || !installation.Grants[route.Capability] {
		return ErrGrantDenied
	}
	for _, capability := range registered.Manifest.Capabilities {
		if !installation.Grants[capability] {
			return ErrGrantDenied
		}
	}
	resource, scopeErr := invocationResource(request, route)
	if observer {
		resource = observerResource
	}
	if resources := installation.Resources[route.Capability]; len(resources) > 0 && (scopeErr != nil || resource == "" || !resources[resource]) {
		return ErrGrantDenied
	}
	if request.functionTransaction != nil {
		if observer || scopeErr != nil {
			return ErrGrantDenied
		}
		if err := r.authorizeFunctionTransactionLocked(request, route, installation); err != nil {
			return err
		}
	}
	if request.publishedFunction != "" {
		if observer || request.PluginID != "database" || request.httpRoute == nil || !r.accessInstalledLocked(request.ProjectID) {
			return ErrActorDenied
		}
		kind, _, published := publishedDatabaseKind(request.Operation)
		switch kind {
		case "records.get", "records.list":
		case "records.insert", "records.update", "records.delete":
			if installation.Config["functionWrites"] != true {
				return ErrActorDenied
			}
		default:
			return ErrActorDenied
		}
		if !published {
			return ErrActorDenied
		}
		if err := r.authorizeHostOperationLocked(request.ProjectID, request.accessPrincipal, "functions", "functions.call", request.publishedFunction); err != nil {
			return err
		}
	}
	if request.PluginID == "database" {
		if _, _, published := publishedDatabaseKind(request.Operation); published {
			if observer || scopeErr != nil {
				return ErrActorDenied
			}
			if err := r.authorizePublishedDatabaseLocked(request, route, installation, resource); err != nil {
				return err
			}
		}
	}
	if isMatchedGame(request) && request.httpRoute != nil {
		if !r.matchedGameDependenciesAvailableLocked(request.ProjectID, registered.Manifest) {
			return ErrDependencyMissing
		}
	}
	if isMatchedArenaStart(request) && request.httpRoute != nil {
		if err := r.authorizeMatchedArenaStartLocked(request, registered.Manifest, installation); err != nil {
			return err
		}
	}
	if isMatchedRoomProvision(request) && request.httpRoute != nil {
		if !r.matchedRoomDependencyAvailableLocked(request.ProjectID, registered.Manifest) {
			return ErrDependencyMissing
		}
		if request.HostContext != nil {
			planned, err := matchedRoomCapacity(request.HostContext)
			if err != nil {
				return err
			}
			current, err := matchedRoomCapacity(&InvocationContext{Config: installation.Config})
			if err != nil {
				return err
			}
			if planned != current {
				return ErrModelConflict
			}
			for _, dependency := range request.HostContext.Available {
				if strings.HasPrefix(dependency, "matchmaking@") && !r.invocationDependencyAvailableLocked(request.ProjectID, dependency) {
					return ErrDependencyMissing
				}
			}
		}
	}
	return r.authorizeAccessLocked(request.ProjectID, request.accessPrincipal, request.PluginID, request.Version, request.Operation, route.Capability, resource, scopeErr)
}

// StartWorker starts a worker for an already enabled installation that lost its
// runtime process. Lifecycle and grants are rechecked before the worker starts.
func (r *Registry) StartWorker(projectID, id, version string) error {
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	if err := r.LifecycleStorageHealth(); err != nil {
		return err
	}
	installation, installed := r.installations[projectID+":"+id+"@"+version]
	if !installed {
		return ErrNotInstalled
	}
	if !installation.Enabled || installation.Draining {
		return ErrDisabled
	}
	if !r.readiness[id+"@"+version] {
		return ErrNotReady
	}
	registered, ok := r.registered[id+"@"+version]
	if !ok {
		return ErrNotRegistered
	}
	for _, capability := range registered.Manifest.Capabilities {
		if !installation.Grants[capability] {
			return ErrGrantDenied
		}
	}
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if r.workerFactory == nil {
		return ErrWorkerUnavailable
	}
	key := projectID + ":" + id + "@" + version
	worker := r.workers[key]
	if worker != nil && worker.Ready() {
		return nil
	}
	worker, err := r.workerFactory(projectID, id, version)
	if err != nil {
		return err
	}
	if worker == nil {
		return ErrWorkerUnavailable
	}
	if err := worker.Start(); err != nil {
		return err
	}
	r.workers[key] = worker
	return nil
}

// stopBoundWorker removes the actual runtime worker, not just supervisor state.
// The caller holds the installation lock so no new invocation can be admitted.
func (r *Registry) stopBoundWorker(key string) error {
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	worker := r.workers[key]
	delete(r.workers, key)
	if worker == nil {
		return nil
	}
	if err := worker.Stop(); err != nil && !errors.Is(err, ErrTypeScriptWorkerStopped) {
		return err
	}
	return nil
}

func validatePayloadProject(request WorkerRequest) error {
	var payload map[string]json.RawMessage
	if json.Unmarshal(request.Payload, &payload) == nil {
		// Durable snapshots are reserved for the trusted host storage adapter.
		if _, supplied := payload["_brainGame"]; request.PluginID == "games" && supplied {
			return ErrInvalidWorkerRequest
		}
		if _, supplied := payload["_brainArena"]; request.PluginID == "arena" && supplied {
			return ErrInvalidWorkerRequest
		}
		if _, supplied := payload["_brainAuth"]; request.PluginID == "auth" && supplied {
			return ErrInvalidWorkerRequest
		}
		if _, supplied := payload["_brainInvites"]; request.PluginID == "invites" && supplied {
			return ErrInvalidWorkerRequest
		}
		if _, supplied := payload["_brainSubscriptions"]; request.PluginID == "subscriptions" && supplied {
			return ErrInvalidWorkerRequest
		}
		for _, key := range []string{"projectId", "project_id"} {
			if value, exists := payload[key]; exists {
				var id string
				if json.Unmarshal(value, &id) != nil || id != request.ProjectID {
					return ErrInvalidWorkerRequest
				}
			}
		}
	}
	return nil
}
