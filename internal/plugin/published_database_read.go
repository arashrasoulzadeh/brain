package plugin

import (
	"strings"
	"time"
)

// Published database operations are explicitly distinct from operator
// operations. This is the host storage mapping, not a second permission model.
func publishedDatabaseKind(operation string) (kind, auth string, ok bool) {
	switch operation {
	case "database.published.public.get":
		return "records.get", "public", true
	case "database.published.public.list":
		return "records.list", "public", true
	case "database.published.public.watch.open":
		return "watch.open", "public", true
	case "database.published.public.watch.poll":
		return "watch.poll", "public", true
	case "database.published.public.watch.renew":
		return "watch.renew", "public", true
	case "database.published.public.watch.close":
		return "watch.close", "public", true
	case "database.published.user.get":
		return "records.get", "user", true
	case "database.published.user.list":
		return "records.list", "user", true
	case "database.published.user.watch.open":
		return "watch.open", "user", true
	case "database.published.user.watch.poll":
		return "watch.poll", "user", true
	case "database.published.user.watch.renew":
		return "watch.renew", "user", true
	case "database.published.user.watch.close":
		return "watch.close", "user", true
	case "database.published.user.insert":
		return "records.insert", "user", true
	case "database.published.user.update":
		return "records.update", "user", true
	case "database.published.user.delete":
		return "records.delete", "user", true
	default:
		return "", "", false
	}
}

// Called under the same registry locks as all other operation admission and
// commit checks. The ordinary actor policy is still applied by the caller.
func (r *Registry) authorizePublishedDatabaseLocked(request WorkerRequest, route Route, installation Installation, resource string) error {
	kind, auth, ok := publishedDatabaseKind(request.Operation)
	capability, function, gate := "database.published.read", "preparePublishedRead", "publishedReads"
	watch := databaseWatchOperation(request.Operation)
	if !watch && kind != "records.get" && kind != "records.list" {
		capability = "database.published." + strings.TrimPrefix(kind, "records.")
		function, gate = "preparePublishedWrite", "publishedWrites"
	}
	if !ok || request.httpRoute == nil || request.functionRead || request.originalPrincipal() != request.accessPrincipal ||
		route.Auth != auth || route.Method != "POST" || route.Capability != capability ||
		route.ResourceField != "table" || route.Helper != "sdk.context" || route.Function != function ||
		route.Model != nil || route.Call != nil || route.WebSocketAdmission != "" || installation.Draining ||
		installation.Config[gate] != true || !r.accessInstalledLocked(request.ProjectID) {
		return ErrActorDenied
	}
	if watch && (installation.Config["publishedSubscriptions"] != true || installation.Config["observationDelivery"] != true) {
		return ErrActorDenied
	}
	if resource == "" || !installation.Resources[route.Capability][resource] {
		return ErrGrantDenied // A project-wide capability is insufficient.
	}
	if auth == "public" {
		if request.accessPrincipal != "public" || request.userSessionDigest != "" || request.nativeSession != nil {
			return ErrActorDenied
		}
		if watch {
			return r.authorizeDatabaseWatchReadLocked(request, resource)
		}
		return nil
	}
	prefix := "user:" + request.ProjectID + ":"
	if !strings.HasPrefix(request.accessPrincipal, prefix) || (request.nativeSession == nil && len(request.userSessionDigest) != 64) {
		return ErrActorDenied
	}
	username := strings.TrimPrefix(request.accessPrincipal, prefix)
	if !authUsername(username) {
		return ErrActorDenied
	}
	if err := r.authorizeSessionIdentityLocked(request.ProjectID); err != nil {
		return err
	}
	if request.nativeSession != nil {
		// Native authority is only accepted by the immutable PostgreSQL
		// policy view. The storage planner pins the binding through SQL
		// commit; this branch never reads or trusts a legacy session.
		if _, ok := r.storage.(*projectPolicyAccessStore); !ok || watch ||
			request.userSessionDigest != "" || request.nativeSession.ProjectID != request.ProjectID ||
			request.nativeSession.ActorID() != request.accessPrincipal {
			return ErrActorDenied
		}
		return nil
	}
	storage, ok := r.storage.(*SQLiteStorage)
	if !ok || storage == nil {
		return ErrActorDenied
	}
	session, err := readAuthState[durableAuthSession](storage, request.ProjectID, authSessionsNamespace, request.userSessionDigest)
	if err != nil || session == nil || session.ProjectID != request.ProjectID || session.Username != username || session.ExpiresAt <= time.Now().UnixMilli() {
		return ErrActorDenied
	}
	if !strings.HasPrefix(username, "guest-") {
		account, err := readAuthState[durableAuthAccount](storage, request.ProjectID, authAccountsNamespace, username)
		if err != nil || account == nil || account.Username != username || account.UserID != request.ProjectID+":"+username || account.Suspended {
			return ErrActorDenied
		}
	}
	if watch {
		return r.authorizeDatabaseWatchReadLocked(request, resource)
	}
	return nil
}

func (r *Registry) authorizeSessionIdentityLocked(projectID string) error {
	// Recheck the existing auth installation and its host identity grant.
	// Do not dispatch another worker or reacquire registry locks here.
	version, err := r.sessionAuthVersionLocked(projectID)
	if err != nil {
		return ErrActorDenied
	}
	authInstall := r.installations[projectID+":auth@"+version]
	if authInstall.Draining {
		return ErrActorDenied
	}
	authRequest := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: "auth", Version: version, Operation: "auth.identity", Payload: []byte("{}"), accessPrincipal: "host", requireAccessPolicy: true}
	if err := r.authorizeInvocationLocked(authRequest, false); err != nil {
		return ErrActorDenied
	}
	return nil
}
