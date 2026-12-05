package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

// InvokePostgresDatabaseRoute is a staged trusted host adapter for the
// existing operator and anonymous published database routes. It derives
// actor and project independently of input, resolves the exact current
// manifest route, and runs its existing TypeScript approval through the
// installation's bound worker. The native SQL effect uses the same durable
// policy revision. Authenticated users use the separate session entry point.
// Watch routes remain closed until their delivery authority is migrated.
func (r *Registry) InvokePostgresDatabaseRoute(ctx context.Context, store *database.Store, relativePath string, payload json.RawMessage, authorize func() error) (WorkerResponse, error) {
	return r.invokePostgresDatabaseRoute(ctx, store, relativePath, payload, "", authorize)
}

// InvokePostgresDatabaseRouteWithSession derives the user exclusively from
// the seeded PostgreSQL session authority. The raw token never reaches the
// database worker, request payload, receipts or application SQL.
func (r *Registry) InvokePostgresDatabaseRouteWithSession(ctx context.Context, store *database.Store, projectID, token, relativePath string, payload json.RawMessage) (WorkerResponse, error) {
	if token == "" || len(token) > 1024 || !isValidProjectID(projectID) {
		return WorkerResponse{}, ErrActorDenied
	}
	return r.invokePostgresDatabaseRoute(project.WithCaller(ctx, projectID, database.ProjectSessionPrincipal), store, relativePath, payload, authTokenDigest(token), ctx.Err)
}

func (r *Registry) invokePostgresDatabaseRoute(ctx context.Context, store *database.Store, relativePath string, payload json.RawMessage, digest string, authorize func() error) (WorkerResponse, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		(digest == "" && (!validAccessPrincipal(caller.ActorID) || (caller.ActorID != "public" && !strings.HasPrefix(caller.ActorID, "operator:")) ||
			caller.ActorID == database.LegacyImportPrincipal)) ||
		(digest != "" && caller.ActorID != database.ProjectSessionPrincipal) {
		return WorkerResponse{}, ErrActorDenied
	}
	if len(payload) > 256*1024 || len(relativePath) > 1024 {
		return WorkerResponse{}, ErrInvalidWorkerRequest
	}
	payload = bytes.Clone(payload)
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields == nil || fields["projectId"] != nil || fields["project_id"] != nil {
		return WorkerResponse{}, ErrInvalidWorkerRequest
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return authorize()
	}
	snapshot, err := store.LoadProjectPolicy(project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal), guard)
	if err != nil {
		return WorkerResponse{}, relationalError(err)
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return WorkerResponse{}, err
	}
	match, ok := view.MatchHTTPRoute(caller.ProjectID, "POST", relativePath)
	if !ok || match.PluginID != "database" {
		return WorkerResponse{}, ErrGrantDenied
	}
	manifest := view.registered["database@"+match.Version].Manifest
	route, exists := manifest.Route(match.Operation)
	if !exists || route.Helper != "sdk.context" || route.Model != nil || route.Call != nil || route.WebSocketAdmission != "" {
		return WorkerResponse{}, ErrGrantDenied
	}
	var session *database.ProjectSessionBinding
	if digest != "" {
		kind, auth, published := publishedDatabaseKind(match.Operation)
		if !published || auth != "user" || match.Auth != "user" || databaseWatchOperation(match.Operation) {
			return WorkerResponse{}, ErrActorDenied
		}
		if _, err := database.DecodeCommand(kind, payload); err != nil {
			return WorkerResponse{}, relationalError(err)
		}
		binding, err := store.AuthenticateProjectSession(ctx, snapshot, digest, func(current database.ProjectPolicySnapshot) error {
			if current.Revision != snapshot.Revision || !bytes.Equal(current.Document, snapshot.Document) {
				return ErrActorDenied
			}
			if err := guard(); err != nil {
				return err
			}
			return view.authorizeSessionIdentityLocked(caller.ProjectID)
		})
		if err != nil {
			return WorkerResponse{}, relationalError(err)
		}
		session = &binding
		ctx = project.WithCaller(ctx, caller.ProjectID, binding.ActorID())
		caller, _ = project.CallerFromContext(ctx)
	} else if caller.ActorID == "public" {
		kind, auth, published := publishedDatabaseKind(match.Operation)
		if !published || auth != "public" || match.Auth != "public" || (kind != "records.get" && kind != "records.list") || route.Function != "preparePublishedRead" {
			return WorkerResponse{}, ErrActorDenied
		}
	} else {
		kind, ok := strings.CutPrefix(match.Operation, "database.")
		if !ok || match.Auth != "operator" || route.Function != "prepare" {
			return WorkerResponse{}, ErrActorDenied
		}
		if _, err := database.DecodeCommand(kind, payload); err != nil {
			return WorkerResponse{}, relationalError(err)
		}
	}
	request := WorkerRequest{Protocol: view.HostAPI, ProjectID: caller.ProjectID, PluginID: match.PluginID, Version: match.Version,
		Operation: match.Operation, Payload: payload, accessPrincipal: caller.ActorID, requireAccessPolicy: true, httpRoute: &match, nativeSession: session, callContext: ctx}
	if err := guard(); err != nil {
		return WorkerResponse{}, err
	}
	if err := view.authorizeInvocation(request, false); err != nil {
		return WorkerResponse{}, err
	}
	// Reuse the exact bound installation handle, including the scheduled
	// production handle. No external worker override or new worker factory
	// is admitted by this adapter.
	key := caller.ProjectID + ":database@" + match.Version
	r.workerMu.RLock()
	worker, scheduled := r.workers[key], r.scheduledOnly
	r.workerMu.RUnlock()
	if worker == nil || !worker.Ready() {
		return WorkerResponse{}, ErrWorkerNotReady
	}
	view.workers[key] = worker
	view.scheduledOnly = scheduled
	view.storagePlanner = relationalStoragePlanner{relational: store, registry: view, policy: &snapshot, policyGuard: guard}
	return view.invokeUsingWorker(request, false, nil, guard)
}
