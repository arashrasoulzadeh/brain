package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

// ExecuteServerCredentialCommand is a trusted host entry point, not a
// worker RPC or HTTP route. The transport must select the project independently
// of the bearer. The raw bearer and its durable binding stay in the host.
// Require the current database manifest, explicit table grant and Access
// Management host permission independently of the durable credential scope.
// PostgreSQL row policies remain authoritative.
func (r *Registry) ExecuteServerCredentialCommand(ctx context.Context, projectID, bearer, kind string, payload json.RawMessage) (json.RawMessage, error) {
	return r.executeServerCredentialCommand(ctx, projectID, bearer, kind, payload, nil)
}

func (r *Registry) executeServerCredentialCommand(ctx context.Context, projectID, bearer, kind string, payload json.RawMessage, policy *database.ProjectPolicySnapshot) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || !isValidProjectID(projectID) || bearer == "" || len(bearer) != 97 {
		return nil, ErrActorDenied
	}
	capability := "database.records.read"
	switch kind {
	case "records.get", "records.list", "records.aggregate":
	case "records.insert", "records.update", "records.delete":
		capability = "database." + kind
	default:
		return nil, ErrGrantDenied
	}
	if len(payload) > 256*1024 {
		return nil, ErrInvalidWorkerRequest
	}
	payload = append(json.RawMessage(nil), payload...)
	command, err := database.DecodeCommand(kind, payload)
	if err != nil {
		return nil, relationalError(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields["projectId"] != nil || fields["project_id"] != nil {
		return nil, ErrInvalidWorkerRequest
	}
	operation := "database." + kind
	path := "/database/records/" + strings.TrimPrefix(kind, "records.")
	// Keep local lifecycle and grant state stable through the SQL commit.
	// Durable credential revocation is independently fenced in PostgreSQL.
	r.lifecycleMu.RLock()
	defer r.lifecycleMu.RUnlock()
	r.readinessMu.RLock()
	defer r.readinessMu.RUnlock()
	r.installationMu.RLock()
	defer r.installationMu.RUnlock()
	match, ok := r.matchHTTPRouteLocked(projectID, "POST", path)
	if !ok || match.PluginID != "database" || match.Operation != operation ||
		match.Capability != capability || match.Auth != "operator" || match.ResourceField != "table" {
		return nil, ErrGrantDenied
	}
	request := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: "database", Version: match.Version,
		Operation: operation, Payload: payload, accessPrincipal: "host", requireAccessPolicy: true, httpRoute: &match, callContext: ctx}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		manifest := r.registered["database@"+match.Version].Manifest
		route, exists := manifest.Route(operation)
		installation := r.installations[projectID+":database@"+match.Version]
		if !exists || route.Helper != "sdk.context" || route.Function != "prepare" || route.Model != nil ||
			route.Call != nil || route.WebSocketAdmission != "" || !installation.Resources[capability][command.Table] {
			return ErrGrantDenied
		}
		// The existing production kill switches remain an independent
		// restriction in addition to the reviewed credential row policy.
		gate := "publishedReads"
		if command.IsWrite() {
			gate = "publishedWrites"
		}
		if installation.Config[gate] != true {
			return ErrActorDenied
		}
		return r.authorizeInvocationLocked(request, false)
	}
	if err := guard(); err != nil {
		return nil, err
	}
	if policy == nil {
		// Legacy compatibility uses the shared SQLite writer until the
		// PostgreSQL effect/receipt has committed or rolled back.
		release, err := r.fenceServerCredentialPolicyLocked(ctx, projectID)
		if err != nil {
			return nil, err
		}
		defer release()
		if err := guard(); err != nil {
			return nil, err
		}
	}
	r.storagePlannerMu.RLock()
	planner, ok := r.storagePlanner.(relationalStoragePlanner)
	r.storagePlannerMu.RUnlock()
	if !ok || planner.relational == nil {
		return nil, ErrStoredResourceMissing
	}
	storageContext := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
	if policy != nil {
		storageContext, err = database.WithPinnedProjectPolicy(storageContext, *policy, func(current database.ProjectPolicySnapshot) error {
			if current.ProjectID != policy.ProjectID || current.Revision != policy.Revision || !bytes.Equal(current.Document, policy.Document) {
				return ErrActorDenied
			}
			return guard()
		})
		if err != nil {
			return nil, relationalError(err)
		}
	}
	binding, err := planner.relational.AuthenticateServerCredential(storageContext, bearer, guard)
	if err != nil {
		return nil, relationalError(err)
	}
	var result json.RawMessage
	if command.IsWrite() {
		result, err = planner.relational.WriteCompiledServerCredentialCommand(storageContext, binding, kind, payload, guard)
	} else {
		result, err = planner.relational.ReadCompiledServerCredentialCommand(storageContext, binding, kind, payload, guard)
	}
	if err != nil {
		return nil, relationalError(err)
	}
	return result, nil
}
