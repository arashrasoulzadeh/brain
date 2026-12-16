package plugin

import (
	"context"
	"encoding/json"
	"strings"
)

// InvokeWithUserSession resolves the authenticated project user through the
// installed auth plugin before admitting the requested operation. The token
// is never attached to the target request or its invocation context.
// Session validity is checked at admission; policy is rechecked at commit.
func (r *Registry) InvokeWithUserSession(request WorkerRequest, token string) (WorkerResponse, error) {
	if ValidateWorkerRequest(request, r.HostAPI) != nil {
		return WorkerResponse{}, ErrActorDenied
	}
	actor, err := r.ResolveUserSessionContext(request.executionContext(), request.ProjectID, token)
	if err != nil {
		return WorkerResponse{}, err
	}
	request.accessPrincipal = "user:" + actor.ID
	request.originPrincipal = ""
	request.requireAccessPolicy = true
	if request.PluginID == "leaderboards" || isMatchedGame(request) || isMatchmakingPair(request) || isMatchedRoomProvision(request) || isMatchedArenaStart(request) || isMatchedArenaSnapshot(request) || request.PluginID == "arena" && (request.Operation == "arena.connect" || request.Operation == "arena.player.input") {
		request.userSessionDigest = authTokenDigest(token)
	}
	if request.PluginID == "database" {
		if _, auth, published := publishedDatabaseKind(request.Operation); published && auth == "user" {
			// Serialize with local auth session/account mutations, using the
			// existing auth storage stripe. Never attach the raw token.
			planner, unlock := r.lockStorageInvocation(WorkerRequest{ProjectID: request.ProjectID, PluginID: "auth"})
			defer unlock()
			if _, ok := planner.(relationalStoragePlanner); !ok {
				return WorkerResponse{}, ErrStoredResourceMissing
			}
			request.userSessionDigest = authTokenDigest(token)
		}
	}
	return r.Invoke(request)
}

// ResolveUserSession is for trusted adapters of existing host operations.
// It never exposes a token to the operation being authorized.
func (r *Registry) ResolveUserSession(projectID, token string) (InvocationActor, error) {
	return r.ResolveUserSessionContext(context.Background(), projectID, token)
}

// ResolveUserSessionContext keeps authentication inside the originating
// request's cancellation and deadline boundary, including scheduled workers.
func (r *Registry) ResolveUserSessionContext(ctx context.Context, projectID, token string) (InvocationActor, error) {
	if err := ctx.Err(); err != nil {
		return InvocationActor{}, err
	}
	if !isValidProjectID(projectID) || token == "" || len(token) > 1024 {
		return InvocationActor{}, ErrActorDenied
	}
	version, err := r.sessionAuthVersion(projectID)
	if err != nil {
		return InvocationActor{}, err
	}
	payload, _ := json.Marshal(map[string]string{"token": token})
	authRequest := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: "auth", Version: version, Operation: "auth.identity", Payload: payload, accessPrincipal: "host", requireAccessPolicy: true, callContext: ctx}
	identity, err := r.invokeOnce(authRequest, false)
	if err := ctx.Err(); err != nil {
		return InvocationActor{}, err
	}
	if err != nil || !identity.Success || identity.ErrorCode != "" || len(identity.Observations) != 0 {
		return InvocationActor{}, ErrActorDenied
	}
	var result struct {
		UserID string `json:"userId"`
	}
	if json.Unmarshal(identity.Payload, &result) != nil || !validAccessIdentity(result.UserID) || !strings.HasPrefix(result.UserID, projectID+":") || result.UserID == projectID+":" {
		return InvocationActor{}, ErrActorDenied
	}
	return invocationActor("user:" + result.UserID), nil
}

func (r *Registry) sessionAuthVersion(projectID string) (string, error) {
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	return r.sessionAuthVersionLocked(projectID)
}

func (r *Registry) sessionAuthVersionLocked(projectID string) (string, error) {
	if !r.accessInstalledLocked(projectID) {
		return "", ErrActorDenied
	}
	version := r.active[projectID+":auth"]
	if version == "" {
		for _, installation := range r.installations {
			if installation.ProjectID != projectID || installation.PluginID != "auth" || !installation.Enabled || installation.Draining {
				continue
			}
			if version != "" {
				return "", ErrActorDenied
			}
			version = installation.Version
		}
	}
	manifest, ok := r.registered["auth@"+version]
	route, declared := manifest.Manifest.Route("auth.identity")
	if !ok || !declared || route.Capability != "auth.session" || route.Helper != "sdk.request" || route.ResourceField != "" {
		return "", ErrActorDenied
	}
	return version, nil
}
