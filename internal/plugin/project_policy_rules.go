package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

// ProjectPolicyRuleResult preserves the existing model response while exposing
// the authoritative policy revision needed for a subsequent confirmed write.
type ProjectPolicyRuleResult struct {
	Revision string          `json:"revision"`
	Result   json.RawMessage `json:"result"`
}

// ExecutePostgresAccessRuleCommand is a trusted host adapter for the existing
// Access Management model routes. The host supplies the authenticated operator
// and project through context, and must independently reauthorize at commit.
// A write requires both the reviewed policy revision and, for revocation, the
// existing rule revision. No workers or SQLite storage are involved.
func (r *Registry) ExecutePostgresAccessRuleCommand(ctx context.Context, store *database.Store, expected, operation string, payload json.RawMessage, authorize func() error) (ProjectPolicyRuleResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) {
		return ProjectPolicyRuleResult{}, ErrActorDenied
	}
	var action string
	switch operation {
	case "access.rules.create":
		action = "create"
	case "access.rules.revoke":
		action = "transition"
	case "access.rules.read":
		action = "read"
	case "access.rules.list":
		action = "list"
	default:
		return ProjectPolicyRuleResult{}, ErrGrantDenied
	}
	write := action == "create" || action == "transition"
	if write && expected == "" {
		return ProjectPolicyRuleResult{}, ErrModelConflict
	}
	if len(payload) > 16384 {
		return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
	}
	payload = bytes.Clone(payload)
	if trimmed := bytes.TrimSpace(payload); len(trimmed) == 0 || trimmed[0] != '{' {
		return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
	}
	var input modelInput
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
	}
	if action == "list" {
		if input.ID != "" || input.Revision != "" || input.Fields != nil || (input.After != "" && !recordIDPattern.MatchString(input.After)) {
			return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
		}
	} else if !recordIDPattern.MatchString(input.ID) || input.After != "" {
		return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
	}
	if (action != "create" && input.Fields != nil) || (action != "transition" && input.Revision != "") {
		return ProjectPolicyRuleResult{}, ErrInvalidWorkerRequest
	}
	policyContext := project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyContext, authorize)
	if err != nil {
		return ProjectPolicyRuleResult{}, relationalError(err)
	}
	if expected != "" && snapshot.Revision != expected {
		return ProjectPolicyRuleResult{}, ErrModelConflict
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return ProjectPolicyRuleResult{}, err
	}
	_, available := view.accessProviderLocked(caller.ProjectID)
	if !available {
		return ProjectPolicyRuleResult{}, ErrActorDenied
	}
	var match HTTPRouteMatch
	count := 0
	for _, candidate := range view.HTTPRoutes(caller.ProjectID) {
		if candidate.PluginID == accessPluginID && candidate.Operation == operation && candidate.Method == "POST" && candidate.Auth == "operator" {
			if current, ok := view.MatchHTTPRoute(caller.ProjectID, candidate.Method, candidate.Path); ok {
				match = current
				count++
			}
		}
	}
	if count != 1 {
		return ProjectPolicyRuleResult{}, ErrGrantDenied
	}
	manifest := view.registered[match.PluginID+"@"+match.Version].Manifest
	route, exists := manifest.Route(operation)
	if !exists || route.Helper != "host.model" || route.Model == nil || route.Model.Name != accessRuleModel || route.Model.Action != action ||
		(action == "transition" && route.Model.Transition != "revoke") {
		return ProjectPolicyRuleResult{}, ErrGrantDenied
	}
	request := WorkerRequest{Protocol: view.HostAPI, ProjectID: caller.ProjectID, PluginID: match.PluginID, Version: match.Version,
		Operation: operation, Payload: payload, accessPrincipal: caller.ActorID, requireAccessPolicy: true, httpRoute: &match, callContext: ctx}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		return view.authorizeInvocationLocked(request, false)
	}
	if err := guard(); err != nil {
		return ProjectPolicyRuleResult{}, err
	}
	document := view.storage.(*projectPolicyAccessStore).document
	var result any
	index := -1
	for i, record := range document.AccessRules {
		if record.ID == input.ID {
			index = i
			break
		}
	}
	switch action {
	case "list":
		records := append([]modelRecord{}, document.AccessRules...)
		sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
		page := make([]modelRecord, 0, 20)
		for _, record := range records {
			if record.ID > input.After {
				page = append(page, record)
				if len(page) == 20 {
					break
				}
			}
		}
		result = page
	case "read":
		if index < 0 {
			return ProjectPolicyRuleResult{}, ErrModelConflict
		}
		result = document.AccessRules[index]
	case "create":
		if index >= 0 {
			return ProjectPolicyRuleResult{}, ErrModelConflict
		}
		if len(document.AccessRules) >= maxLegacyPolicyRules {
			return ProjectPolicyRuleResult{}, ErrLifecycleStorage
		}
		if err := view.validateAccessRuleLocked(request); err != nil {
			return ProjectPolicyRuleResult{}, err
		}
		revision, err := newModelRevision()
		if err != nil {
			return ProjectPolicyRuleResult{}, err
		}
		record := modelRecord{ID: input.ID, Revision: revision, State: accessRuleSpec.Initial, Fields: input.Fields}
		document.AccessRules = append(document.AccessRules, record)
		result = record
	case "transition":
		transition := accessRuleSpec.Transitions["revoke"]
		if index < 0 || input.Revision == "" || document.AccessRules[index].Revision != input.Revision || document.AccessRules[index].State != transition.From {
			return ProjectPolicyRuleResult{}, ErrModelConflict
		}
		record := document.AccessRules[index]
		record.Revision, err = newModelRevision()
		if err != nil {
			return ProjectPolicyRuleResult{}, err
		}
		record.State = transition.To
		document.AccessRules = append([]modelRecord(nil), document.AccessRules...)
		document.AccessRules[index] = record
		result = record
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return ProjectPolicyRuleResult{}, err
	}
	if !write {
		// Read/list results are released only after the current revision and
		// operator authorization have been fenced through transaction commit.
		err = store.WithinProjectPolicy(ctx, snapshot, func(current database.ProjectPolicySnapshot) error {
			if !bytes.Equal(current.Document, snapshot.Document) {
				return ErrActorDenied
			}
			return guard()
		}, func(context.Context, *sql.Tx, database.Namespace) error { return nil })
		if err != nil {
			return ProjectPolicyRuleResult{}, relationalError(err)
		}
		return ProjectPolicyRuleResult{Revision: snapshot.Revision, Result: encoded}, nil
	}
	body, err := json.Marshal(document)
	if err != nil || len(body) > maxLegacyPolicyBytes {
		return ProjectPolicyRuleResult{}, ErrLifecycleStorage
	}
	next, err := store.ReplaceProjectPolicy(policyContext, snapshot.Revision, body, guard)
	if err != nil {
		if errors.Is(err, database.ErrProjectPolicy) {
			return ProjectPolicyRuleResult{}, ErrModelConflict
		}
		return ProjectPolicyRuleResult{}, relationalError(err)
	}
	return ProjectPolicyRuleResult{Revision: next.Revision, Result: encoded}, nil
}
