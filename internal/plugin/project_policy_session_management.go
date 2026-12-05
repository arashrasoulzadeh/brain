package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

type PostgresSessionRestrictionResult struct {
	Username  string `json:"username"`
	Revoked   int64  `json:"revoked"`
	Suspended bool   `json:"suspended,omitempty"`
}

// RestrictPostgresAccessSessions is a trusted restrictive operator adapter.
// It uses the existing Auth manifest resource and operator policy, and
// requires a reviewed revision. No legacy refresh credential is accepted
// or mutated here; legacy issuance and refresh must remain frozen.
func (r *Registry) RestrictPostgresAccessSessions(ctx context.Context, store *database.Store, expected, operation, username string, authorize func() error) (PostgresSessionRestrictionResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) || !authUsername(username) {
		return PostgresSessionRestrictionResult{}, ErrActorDenied
	}
	if expected == "" {
		return PostgresSessionRestrictionResult{}, ErrModelConflict
	}
	suspend := operation == "auth.admin.accounts.suspend"
	if (operation != "auth.admin.sessions.revoke" && !suspend) || (suspend && strings.HasPrefix(username, "guest-")) {
		return PostgresSessionRestrictionResult{}, ErrGrantDenied
	}
	snapshot, err := store.LoadProjectPolicy(project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal), authorize)
	if err != nil {
		return PostgresSessionRestrictionResult{}, relationalError(err)
	}
	if snapshot.Revision != expected {
		return PostgresSessionRestrictionResult{}, ErrModelConflict
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return PostgresSessionRestrictionResult{}, err
	}
	version, err := view.sessionAuthVersionLocked(caller.ProjectID)
	if err != nil {
		return PostgresSessionRestrictionResult{}, err
	}
	var match HTTPRouteMatch
	count := 0
	for _, candidate := range view.HTTPRoutes(caller.ProjectID) {
		if candidate.PluginID == "auth" && candidate.Version == version && candidate.Operation == operation && candidate.Method == "POST" && candidate.Auth == "operator" {
			if current, ok := view.MatchHTTPRoute(caller.ProjectID, candidate.Method, candidate.Path); ok {
				match = current
				count++
			}
		}
	}
	if count != 1 {
		return PostgresSessionRestrictionResult{}, ErrGrantDenied
	}
	manifest := view.registered["auth@"+version].Manifest
	route, exists := manifest.Route(operation)
	function := "revokeSessions"
	if suspend {
		function = "suspendAccount"
	}
	if !exists || route.Helper != "sdk.request" || route.Capability != "auth.admin.manage" ||
		route.ResourceField != "username" || route.Function != function || route.Model != nil || route.Call != nil {
		return PostgresSessionRestrictionResult{}, ErrGrantDenied
	}
	payload, err := json.Marshal(map[string]string{"username": username})
	if err != nil {
		return PostgresSessionRestrictionResult{}, err
	}
	if err := manifest.ValidateAdminPayload("accounts", operation, payload); err != nil {
		return PostgresSessionRestrictionResult{}, err
	}
	request := WorkerRequest{Protocol: view.HostAPI, ProjectID: caller.ProjectID, PluginID: "auth", Version: version,
		Operation: operation, Payload: payload, accessPrincipal: caller.ActorID, requireAccessPolicy: true, httpRoute: &match, callContext: ctx}
	guard := func(current database.ProjectPolicySnapshot) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if current.Revision != expected || !bytes.Equal(current.Document, snapshot.Document) {
			return ErrActorDenied
		}
		if err := authorize(); err != nil {
			return err
		}
		return view.authorizeInvocationLocked(request, false)
	}
	if err := guard(snapshot); err != nil {
		return PostgresSessionRestrictionResult{}, err
	}
	revoked, err := store.RevokeProjectUserSessions(ctx, snapshot, username, suspend, guard)
	if err != nil {
		return PostgresSessionRestrictionResult{}, relationalError(err)
	}
	return PostgresSessionRestrictionResult{Username: username, Revoked: revoked, Suspended: suspend}, nil
}
