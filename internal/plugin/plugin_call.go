package plugin

import "slices"

const maxPluginCallDepth = 2

// PluginCall is a fixed, manifest-declared dependency operation, not a
// caller-selected target. Pure calls remain source-free; setting Effectful
// permits authorized storage/model dependency calls under dual-installation
// admission and commit fencing with bounded call depth.
type PluginCall struct {
	Plugin    string `yaml:"plugin" json:"plugin"`
	Version   string `yaml:"version" json:"version"`
	Operation string `yaml:"operation" json:"operation"`
	Effectful bool   `yaml:"effectful,omitempty" json:"effectful,omitempty"`
}

func (c *PluginCall) valid(m Manifest, capability string) bool {
	if c == nil || c.Plugin == m.ID || !eventIdentifier.MatchString(c.Plugin) || !eventIdentifier.MatchString(c.Operation) || c.Version == "" {
		return false
	}
	key := c.Plugin + "@" + c.Version
	return capability == "call."+c.Plugin+"."+c.Operation && (slices.Contains(m.Dependencies, key) || slices.Contains(m.OptionalDependencies, key))
}

func (r *Registry) checkPluginCall(source, target WorkerRequest) error {
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	return r.checkPluginCallLocked(source, target)
}

func (r *Registry) checkPluginCallLocked(source, target WorkerRequest) error {
	if source.callDepth >= maxPluginCallDepth {
		return ErrGrantDenied
	}
	srcReg, srcOK := r.registered[source.PluginID+"@"+source.Version]
	if !srcOK {
		return ErrGrantDenied
	}
	srcRoute, srcDeclared := srcReg.Manifest.Route(source.Operation)
	if !srcDeclared || srcRoute.Call == nil {
		return ErrGrantDenied
	}
	effectful := srcRoute.Call.Effectful
	for _, request := range []WorkerRequest{source, target} {
		if err := r.authorizeInvocationLocked(request, false); err != nil {
			return err
		}
		key := request.PluginID + "@" + request.Version
		installation := r.installations[request.ProjectID+":"+key]
		route, _ := r.registered[key].Manifest.Route(request.Operation)
		if installation.Draining {
			return ErrGrantDenied
		}
		if !effectful && len(installation.Resources[route.Capability]) > 0 {
			return ErrGrantDenied
		}
		if active, ok := r.active[request.ProjectID+":"+request.PluginID]; ok && active != request.Version {
			return ErrGrantDenied
		}
	}
	manifest := r.registered[target.PluginID+"@"+target.Version].Manifest
	route, ok := manifest.Route(target.Operation)
	if !ok {
		return ErrGrantDenied
	}
	if !effectful {
		if !manifest.Declarative || (route.Helper != "sdk.response" && route.Helper != "sdk.pipeline") {
			return ErrGrantDenied
		}
		if route.Pipeline != nil {
			for _, step := range route.Pipeline.Steps {
				if step.Helper == "observe.fire" {
					return ErrGrantDenied
				}
			}
		}
		return nil
	}
	// Effectful dependency calls may invoke declared models or worker-backed
	// routes, but never admin-only routes or recursive host.call chains into
	// another source without depth checks.
	if route.Helper == "host.admin" {
		return ErrGrantDenied
	}
	return nil
}

func (r *Registry) invokePluginCall(request WorkerRequest) (WorkerResponse, bool, error) {
	r.readinessMu.RLock()
	manifest := r.registered[request.PluginID+"@"+request.Version].Manifest
	route, exists := manifest.Route(request.Operation)
	r.readinessMu.RUnlock()
	if !exists || route.Helper != "host.call" {
		return WorkerResponse{}, false, nil
	}
	if err := ValidateWorkerRequest(request, r.HostAPI); err != nil {
		return WorkerResponse{}, true, err
	}
	effectful := route.Call.Effectful
	target := WorkerRequest{
		Protocol:            request.Protocol,
		ProjectID:           request.ProjectID,
		PluginID:            route.Call.Plugin,
		Version:             route.Call.Version,
		Operation:           route.Call.Operation,
		Payload:             request.Payload,
		accessPrincipal:     pluginAccessPrincipal(request.PluginID, request.Version),
		originPrincipal:     request.originalPrincipal(),
		requireAccessPolicy: request.requireAccessPolicy,
		callContext:         request.callContext,
		callDepth:           request.callDepth + 1,
	}
	if err := r.checkPluginCall(request, target); err != nil {
		return WorkerResponse{}, true, err
	}
	if effectful {
		// Re-check BOTH source and target installation grants inside the
		// target's storage commit guard so revocation mid-call rolls back.
		commitGuard := func() error {
			return r.checkPluginCall(request, target)
		}
		if resp, handled, err := r.invokePluginCall(target); handled {
			if err != nil {
				return WorkerResponse{}, true, err
			}
			if err := r.checkPluginCall(request, target); err != nil {
				return WorkerResponse{}, true, err
			}
			return resp, true, nil
		}
		if resp, handled, err := r.invokeModel(target); handled {
			if err != nil {
				return WorkerResponse{}, true, err
			}
			if err := r.checkPluginCall(request, target); err != nil {
				return WorkerResponse{}, true, err
			}
			return resp, true, nil
		}
		resp, err := r.invokeUsingWorker(target, false, nil, commitGuard)
		return resp, true, err
	}
	r.workerMu.RLock()
	sourceWorker := r.workers[request.ProjectID+":"+request.PluginID+"@"+request.Version]
	targetWorker := r.workers[target.ProjectID+":"+target.PluginID+"@"+target.Version]
	r.workerMu.RUnlock()
	if sourceWorker == nil || !sourceWorker.Ready() || targetWorker == nil || !targetWorker.Ready() {
		return WorkerResponse{}, true, ErrWorkerNotReady
	}
	context, err := r.invocationContext(target, false)
	if err != nil {
		return WorkerResponse{}, true, err
	}
	target.HostContext = context
	// No storage adapter, nested call, or observation dispatch is possible on
	// this pure path. Recheck both grants before returning even a pure result.
	response, err := InvokeForProject(targetWorker, target, r.HostAPI, target.ProjectID)
	if err != nil {
		return WorkerResponse{}, true, err
	}
	if len(response.Observations) != 0 || response.Protocol != target.Protocol {
		return WorkerResponse{}, true, ErrInvalidWorkerRequest
	}
	if err := r.checkPluginCall(request, target); err != nil {
		return WorkerResponse{}, true, err
	}
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, true, err
	}
	return response, true, nil
}
