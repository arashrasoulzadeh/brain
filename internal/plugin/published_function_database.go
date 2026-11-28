package plugin

import (
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
)

// InvokePublishedFunctionDatabase is a trusted host adapter, not an RPC
// endpoint. The caller holds the durable publication permission lock. The
// operation is mapped onto the ordinary published database route for the
// original public or authenticated user, never an operator credential.
func (r *Registry) InvokePublishedFunctionDatabase(ctx context.Context, projectID, name, principal, sessionToken, operation string, payload json.RawMessage, allow func(string, string) bool) (WorkerResponse, error) {
	if ctx.Err() != nil || allow == nil || !validAccessPrincipal(principal) || name == "" {
		return WorkerResponse{}, ErrActorDenied
	}
	auth := "public"
	if principal != "public" {
		if !strings.HasPrefix(principal, "user:"+projectID+":") || sessionToken == "" || len(sessionToken) > 1024 {
			return WorkerResponse{}, ErrActorDenied
		}
		auth = "user"
	} else if sessionToken != "" {
		return WorkerResponse{}, ErrActorDenied
	}
	kind, ok := strings.CutPrefix(operation, "database.records.")
	if !ok {
		return WorkerResponse{}, ErrGrantDenied
	}
	switch kind {
	case "get", "list":
	case "insert", "update", "delete":
		if auth != "user" {
			return WorkerResponse{}, ErrActorDenied
		}
	default:
		return WorkerResponse{}, ErrGrantDenied
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields == nil || fields["projectId"] != nil || fields["project_id"] != nil {
		return WorkerResponse{}, ErrInvalidWorkerRequest
	}
	command, err := database.DecodeCommand("records."+kind, payload)
	if err != nil {
		return WorkerResponse{}, relationalError(err)
	}
	match, ok := r.MatchHTTPRoute(projectID, "POST", "/database/published/"+auth+"/"+kind)
	if !ok || match.PluginID != "database" || match.Operation != "database.published."+auth+"."+kind || match.Auth != auth || !allow(match.Capability, command.Table) {
		return WorkerResponse{}, ErrGrantDenied
	}
	request := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: match.PluginID, Version: match.Version,
		Operation: match.Operation, Payload: payload, httpRoute: &match, accessPrincipal: principal,
		requireAccessPolicy: true, publishedFunction: name, callContext: ctx}
	if auth == "user" {
		// The outer published-function entrypoint already verified the raw
		// session. Recheck durable identity under the same auth stripe and
		// target admission/commit locks, without a second nested auth worker.
		planner, unlock := r.lockStorageInvocation(WorkerRequest{ProjectID: projectID, PluginID: "auth"})
		defer unlock()
		if _, ok := planner.(relationalStoragePlanner); !ok {
			return WorkerResponse{}, ErrStoredResourceMissing
		}
		request.userSessionDigest = authTokenDigest(sessionToken)
	}
	response, err := r.invokeUsingWorker(request, false, nil, nil)
	if err != nil || !response.Success || response.ErrorCode != "" || !json.Valid(response.Payload) {
		if err != nil {
			return WorkerResponse{}, err
		}
		return WorkerResponse{}, ErrGrantDenied
	}
	return response, nil
}
