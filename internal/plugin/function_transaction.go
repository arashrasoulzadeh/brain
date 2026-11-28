package plugin

import (
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
)

type functionTransactionScope struct {
	source HTTPRouteMatch
	name   string
	allow  func(string) error
}

// InvokeFunctionTransactionContext is a trusted host commit boundary for a
// successful scheduled operator function. The caller must hold its saved
// function revision/permission lock through return. allow must only check
// that locked snapshot; it must never acquire registry or lifecycle locks.
// No worker can directly create this invocation scope.
func (r *Registry) InvokeFunctionTransactionContext(ctx context.Context, projectID, principal, name string, payload json.RawMessage, allow func(string) error) (WorkerResponse, error) {
	if ctx.Err() != nil || allow == nil || !strings.HasPrefix(principal, "operator:") || !validAccessPrincipal(principal) {
		return WorkerResponse{}, ErrActorDenied
	}
	bound, err := database.BindFunctionTransaction(name, payload)
	if err != nil {
		return WorkerResponse{}, relationalError(err)
	}
	source, err := r.resolveFunctionOperation(projectID, "functions.invoke")
	if err != nil || source.PluginID != "functions" || source.ResourceField != "name" {
		return WorkerResponse{}, ErrGrantDenied
	}
	target, err := r.resolveFunctionOperation(projectID, "database.records.transaction")
	if err != nil || target.PluginID != "database" {
		return WorkerResponse{}, ErrGrantDenied
	}
	request := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: target.PluginID, Version: target.Version, Operation: target.Operation, Payload: bound, accessPrincipal: principal, requireAccessPolicy: true, httpRoute: &target, functionTransaction: &functionTransactionScope{source: source, name: name, allow: allow}}.WithContext(ctx)
	response, err := r.invokeUsingWorker(request, false, nil, nil)
	if err != nil {
		return WorkerResponse{}, err
	}
	if !response.Success || response.ErrorCode != "" || !json.Valid(response.Payload) {
		return WorkerResponse{}, ErrGrantDenied
	}
	return response, nil
}

// The normal invocation admission and PostgreSQL commit guard both call
// this check with registry locks held. Reuse the original function route and
// actor policy rather than trusting a detached function capability.
func (r *Registry) authorizeFunctionTransactionLocked(request WorkerRequest, route Route, installation Installation) error {
	scope := request.functionTransaction
	if scope == nil || scope.allow == nil || request.PluginID != "database" || request.Operation != "database.records.transaction" ||
		request.httpRoute == nil || request.functionRead || request.originalPrincipal() != request.accessPrincipal ||
		!strings.HasPrefix(request.accessPrincipal, "operator:") || !validAccessPrincipal(request.accessPrincipal) ||
		route.Auth != "operator" || route.Helper != "sdk.context" || route.Capability != "database.records.transaction" ||
		route.ResourceField != "" || route.Model != nil || route.Call != nil || route.WebSocketAdmission != "" ||
		installation.Draining || installation.Config["functionWrites"] != true || !r.accessInstalledLocked(request.ProjectID) {
		return ErrGrantDenied
	}
	if err := scope.allow(route.Capability); err != nil {
		return err
	}
	source := scope.source
	if source.PluginID != "functions" || source.Operation != "functions.invoke" || source.Auth != "operator" || source.ResourceField != "name" || source.projectID != request.ProjectID {
		return ErrGrantDenied
	}
	payload, _ := json.Marshal(map[string]string{"name": scope.name})
	sourceRequest := WorkerRequest{Protocol: r.HostAPI, ProjectID: request.ProjectID, PluginID: source.PluginID, Version: source.Version, Operation: source.Operation, Payload: payload, accessPrincipal: request.accessPrincipal, requireAccessPolicy: true, httpRoute: &source}
	return r.authorizeInvocationLocked(sourceRequest, false)
}
