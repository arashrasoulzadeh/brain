package plugin

import (
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
)

// The published function database adapter is a trusted host adapter, not an RPC
// endpoint. The caller holds the durable publication permission lock. The
// operation is mapped onto the ordinary published database route for the
// original public or authenticated user, never an operator credential.
func (r *Registry) publishedFunctionDatabaseRequest(ctx context.Context, projectID, name, principal, sessionToken, operation string, payload json.RawMessage, allow func(string, string) bool) (WorkerRequest, error) {
	if ctx.Err() != nil || allow == nil || !validAccessPrincipal(principal) || name == "" {
		return WorkerRequest{}, ErrActorDenied
	}
	auth := "public"
	if principal != "public" {
		if !strings.HasPrefix(principal, "user:"+projectID+":") || sessionToken == "" || len(sessionToken) > 1024 {
			return WorkerRequest{}, ErrActorDenied
		}
		auth = "user"
	} else if sessionToken != "" {
		return WorkerRequest{}, ErrActorDenied
	}
	kind, ok := strings.CutPrefix(operation, "database.records.")
	if !ok {
		return WorkerRequest{}, ErrGrantDenied
	}
	switch kind {
	case "get", "list":
	case "insert", "update", "delete":
		if auth != "user" {
			return WorkerRequest{}, ErrActorDenied
		}
	default:
		return WorkerRequest{}, ErrGrantDenied
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields == nil || fields["projectId"] != nil || fields["project_id"] != nil {
		return WorkerRequest{}, ErrInvalidWorkerRequest
	}
	command, err := database.DecodeCommand("records."+kind, payload)
	if err != nil {
		return WorkerRequest{}, relationalError(err)
	}
	if command.RelatedTo != nil {
		return WorkerRequest{}, ErrGrantDenied
	}
	match, ok := r.MatchHTTPRoute(projectID, "POST", "/database/published/"+auth+"/"+kind)
	if !ok || match.PluginID != "database" || match.Operation != "database.published."+auth+"."+kind || match.Auth != auth || !allow(match.Capability, command.Table) {
		return WorkerRequest{}, ErrGrantDenied
	}
	request := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: match.PluginID, Version: match.Version,
		Operation: match.Operation, Payload: payload, httpRoute: &match, accessPrincipal: principal,
		requireAccessPolicy: true, publishedFunction: name, callContext: ctx}
	if auth == "user" {
		request.userSessionDigest = authTokenDigest(sessionToken)
	}
	return request, nil
}

func (r *Registry) CheckPublishedFunctionDatabase(ctx context.Context, projectID, name, principal, sessionToken, operation string, payload json.RawMessage, allow func(string, string) bool) error {
	request, err := r.publishedFunctionDatabaseRequest(ctx, projectID, name, principal, sessionToken, operation, payload, allow)
	if err != nil {
		return err
	}
	if request.userSessionDigest != "" {
		_, unlock := r.lockStorageInvocation(WorkerRequest{ProjectID: projectID, PluginID: "auth"})
		defer unlock()
	}
	return r.authorizeInvocation(request, false)
}

func (r *Registry) InvokePublishedFunctionDatabase(ctx context.Context, projectID, name, principal, sessionToken, operation string, payload json.RawMessage, allow func(string, string) bool) (WorkerResponse, error) {
	request, err := r.publishedFunctionDatabaseRequest(ctx, projectID, name, principal, sessionToken, operation, payload, allow)
	if err != nil {
		return WorkerResponse{}, err
	}
	if request.userSessionDigest != "" {
		// The outer published-function entrypoint already verified the raw
		// session. Recheck durable identity under the same auth stripe and
		// target admission/commit locks, without a second nested auth worker.
		planner, unlock := r.lockStorageInvocation(WorkerRequest{ProjectID: projectID, PluginID: "auth"})
		defer unlock()
		if _, ok := planner.(relationalStoragePlanner); !ok {
			return WorkerResponse{}, ErrStoredResourceMissing
		}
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
