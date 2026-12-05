package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"

	"brain/internal/database"
	"brain/internal/project"
)

// projectPolicyAccessStore is a private immutable broker view, not a writable
// registry adapter. Lifecycle management must change the authoritative
// PostgreSQL revision rather than mutate this request-local snapshot.
type projectPolicyAccessStore struct {
	document projectPolicyDocument
}

func (s *projectPolicyAccessStore) LoadRegistryState() (map[string]Installation, map[string]bool, error) {
	return nil, nil, ErrLifecycleStorage
}

func (s *projectPolicyAccessStore) SaveRegistryState(map[string]Installation, map[string]bool) error {
	return ErrLifecycleStorage
}

func (s *projectPolicyAccessStore) accessRuleAllows(projectID, principal, id, version, operation, capability, resource string) (bool, error) {
	if s == nil || projectID != s.document.ProjectID || !s.document.Active {
		return false, ErrActorDenied
	}
	allowed := false
	for _, rule := range s.document.AccessRules {
		fields := rule.Fields
		if rule.State != "active" || fields["principal"] != principal || fields["plugin"] != id ||
			fields["version"] != version || fields["operation"] != operation || fields["capability"] != capability ||
			(fields["resource"] != resource && (resource == "" || fields["resource"] != "*")) {
			continue
		}
		if !fields["allowed"].(bool) {
			return false, nil
		}
		allowed = true
	}
	return allowed, nil
}

func decodeProjectPolicy(snapshot database.ProjectPolicySnapshot) (projectPolicyDocument, error) {
	var document projectPolicyDocument
	if len(snapshot.Document) > maxLegacyPolicyBytes {
		return document, ErrLifecycleStorage
	}
	decoder := json.NewDecoder(bytes.NewReader(snapshot.Document))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil || decoder.Decode(new(any)) != io.EOF ||
		document.SchemaVersion != 1 || document.ProjectID != snapshot.ProjectID || !isValidProjectID(document.ProjectID) ||
		document.Installations == nil || document.Readiness == nil || document.AccessRules == nil ||
		len(document.AccessRules) > maxLegacyPolicyRules {
		return projectPolicyDocument{}, ErrLifecycleStorage
	}
	if !document.Active {
		return projectPolicyDocument{}, ErrProjectInvalid
	}
	seen := map[string]bool{}
	for _, rule := range document.AccessRules {
		if !validProjectPolicyRule(rule) || seen[rule.ID] {
			return projectPolicyDocument{}, ErrLifecycleStorage
		}
		seen[rule.ID] = true
	}
	return document, nil
}

// ExecutePostgresServerCredentialCommand is the host-only PostgreSQL policy
// path. The receiver supplies the discovered manifest catalog, not project
// state. No SQLite registry or worker is needed. The independently selected
// project revision remains pinned through credential authentication,
// execution and receipt replay.
func (r *Registry) ExecutePostgresServerCredentialCommand(ctx context.Context, store *database.Store, projectID, bearer, kind string, payload json.RawMessage) (json.RawMessage, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) {
		return nil, ErrActorDenied
	}
	snapshot, err := store.LoadProjectPolicy(project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal), ctx.Err)
	if err != nil {
		return nil, relationalError(err)
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return nil, err
	}
	view.storagePlanner = relationalStoragePlanner{relational: store, registry: view}
	return view.executeServerCredentialCommand(ctx, projectID, bearer, kind, payload, &snapshot)
}

// projectPolicyView restores only project-scoped, validated durable metadata.
// No process-local installations, workers or mutable storage are inherited.
func (r *Registry) projectPolicyView(snapshot database.ProjectPolicySnapshot) (*Registry, error) {
	projectID := snapshot.ProjectID
	document, err := decodeProjectPolicy(snapshot)
	if err != nil {
		return nil, err
	}
	view := NewRegistry(r.HostAPI)
	r.readinessMu.RLock()
	view.registered = maps.Clone(r.registered)
	r.readinessMu.RUnlock()
	for key, installation := range document.Installations {
		manifestKey := installation.PluginID + "@" + installation.Version
		if installation.ProjectID != projectID || installation.PluginID == "" || installation.Version == "" || key != projectID+":"+manifestKey {
			return nil, ErrLifecycleStorage
		}
		if _, exists := view.registered[manifestKey]; !exists {
			return nil, ErrLifecycleStorage
		}
		ready, exists := document.Readiness[manifestKey]
		if !exists {
			return nil, ErrLifecycleStorage
		}
		view.installations[key] = installation
		view.readiness[manifestKey] = ready
		if installation.Promoted {
			key := projectID + ":" + installation.PluginID
			if view.active[key] != "" {
				return nil, ErrLifecycleStorage
			}
			view.active[key] = installation.Version
		}
	}
	view.storage = &projectPolicyAccessStore{document: document}
	view.projectResolver = func(id string) (ProjectSnapshot, error) {
		if id != projectID {
			return ProjectSnapshot{}, ErrProjectInvalid
		}
		return ProjectSnapshot{ID: id, Active: document.Active}, nil
	}
	return view, nil
}
