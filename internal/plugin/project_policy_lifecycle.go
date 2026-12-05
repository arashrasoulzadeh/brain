package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

// ProjectPolicyRestriction selects an existing restrictive lifecycle action.
// It never enables a project, installs a plugin or changes publication gates.
type ProjectPolicyRestriction struct {
	Action     string
	PluginID   string
	Version    string
	Capability string
}

// RestrictPostgresProjectPolicy commits one confirmed restrictive lifecycle
// change against a reviewed project revision. The catalog is used to validate
// the installation; no live workers or SQLite authority are inherited.
// Existing PostgreSQL-authoritative effects serialize against the same row.
// The caller must independently authenticate the operator and freeze legacy
// writers; this does not stop workers belonging to the legacy runtime.
func (r *Registry) RestrictPostgresProjectPolicy(ctx context.Context, store *database.Store, expected string, restriction ProjectPolicyRestriction, authorize func() error) (string, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) {
		return "", ErrActorDenied
	}
	if expected == "" {
		return "", ErrModelConflict
	}
	switch restriction.Action {
	case "project.deactivate":
		if restriction.PluginID != "" || restriction.Version != "" || restriction.Capability != "" {
			return "", ErrInvalidWorkerRequest
		}
	case "plugin.revoke", "plugin.stop-immediate":
		if restriction.PluginID == "" || restriction.Version == "" ||
			(restriction.Action == "plugin.revoke" && restriction.Capability == "") ||
			(restriction.Action == "plugin.stop-immediate" && restriction.Capability != "") {
			return "", ErrInvalidWorkerRequest
		}
	default:
		return "", ErrGrantDenied
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return authorize()
	}
	policyContext := project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyContext, guard)
	if err != nil {
		return "", relationalError(err)
	}
	if snapshot.Revision != expected {
		return "", ErrModelConflict
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return "", err
	}
	document := view.storage.(*projectPolicyAccessStore).document
	// Only the request-local registry may be changed. Its immutable access
	// store is not a writable adapter, and the sole persistence point is CAS.
	view.storage = nil
	switch restriction.Action {
	case "project.deactivate":
		document.Active = false
	case "plugin.revoke":
		if err := view.Revoke(caller.ProjectID, restriction.PluginID, restriction.Version, restriction.Capability); err != nil {
			return "", err
		}
	case "plugin.stop-immediate":
		if err := view.StopImmediately(caller.ProjectID, restriction.PluginID, restriction.Version); err != nil {
			return "", err
		}
	}
	document.Installations = view.installations
	body, err := json.Marshal(document)
	if err != nil || len(body) > maxLegacyPolicyBytes {
		return "", ErrLifecycleStorage
	}
	next, err := store.ReplaceProjectPolicy(policyContext, expected, body, guard)
	if errors.Is(err, database.ErrProjectPolicy) {
		return "", ErrModelConflict
	}
	if err != nil {
		return "", relationalError(err)
	}
	return next.Revision, nil
}
