package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"brain/internal/admin"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
)

// Router is the single unified operation router shared across HTTP API, MCP,
// and CLI presentation layers. All authorization, project isolation, confirmation
// enforcement, admin lifecycle commands, and manifest-declared plugin routes
// execute through this single boundary.
type Router struct {
	service  *admin.LifecycleService
	sessions *operator.Store
}

var _ Dispatcher = (*Router)(nil)

func New(service *admin.LifecycleService, sessions *operator.Store) *Router {
	return &Router{service: service, sessions: sessions}
}

func (r *Router) Service() *admin.LifecycleService { return r.service }
func (r *Router) Sessions() *operator.Store        { return r.sessions }

func (r *Router) resolveOperator(auth Auth) (operator.Actor, error) {
	if auth.HasActor && auth.OperatorActor.ID != "" {
		return auth.OperatorActor, nil
	}
	if r.sessions == nil || auth.OperatorToken == "" {
		return operator.Actor{}, newError(http.StatusForbidden, "forbidden", "operator authentication required")
	}
	actor, ok := r.sessions.ValidateSession(auth.OperatorToken)
	if !ok {
		return operator.Actor{}, newError(http.StatusForbidden, "forbidden", "operator authentication required")
	}
	return actor, nil
}

func (r *Router) resolveActiveProject(ctx context.Context, projectID string) (project.Project, error) {
	if p, ok := project.FromContext(ctx); ok && p.ID != "" && p.Active {
		if projectID == "" || projectID == p.ID || projectID == p.Slug {
			return p, nil
		}
	}
	if projectID == "" || r.service == nil || r.service.ProjectStore() == nil {
		return project.Project{}, newError(http.StatusNotFound, "not_found", "project not found")
	}
	store := r.service.ProjectStore()
	p, err := store.ResolveNamespace(projectID)
	if err != nil {
		if errors.Is(err, project.ErrInactive) {
			return project.Project{}, newError(http.StatusForbidden, "forbidden", "project inactive")
		}
		return project.Project{}, newError(http.StatusNotFound, "not_found", "project not found")
	}
	if p.ID == "" {
		return project.Project{}, newError(http.StatusNotFound, "not_found", "project not found")
	}
	if !p.Active {
		return project.Project{}, newError(http.StatusForbidden, "forbidden", "project inactive")
	}
	return p, nil
}

// ListOperations returns all operations visible in scope (and active project),
// filtered to those the caller's auth surface can legitimately invoke.
func (r *Router) ListOperations(ctx context.Context, scope Scope, projectID string, auth Auth) ([]Operation, error) {
	if r == nil || r.service == nil {
		return nil, newError(http.StatusNotFound, "not_found", "router unavailable")
	}
	isOperator := false
	if _, err := r.resolveOperator(auth); err == nil {
		isOperator = true
	}
	hasUser := auth.UserToken != ""

	var out []Operation
	switch scope {
	case ScopeSystem:
		if !isOperator {
			return nil, newError(http.StatusForbidden, "forbidden", "operator authentication required")
		}
		for _, op := range builtinOperations {
			if op.Scope == ScopeSystem {
				out = append(out, op)
			}
		}
		return out, nil
	case ScopeProject:
		p, err := r.resolveActiveProject(ctx, projectID)
		if err != nil {
			return nil, err
		}
		if isOperator {
			for _, op := range builtinOperations {
				if op.Scope == ScopeProject {
					out = append(out, op)
				}
			}
		}
		pluginOps := projectPluginOperations(r.service.ProjectHTTPRoutes(p.ID))
		for _, op := range pluginOps {
			switch op.Auth {
			case AuthPublic:
				out = append(out, op)
			case AuthUser:
				if hasUser || isOperator {
					out = append(out, op)
				}
			case AuthOperator:
				if isOperator {
					out = append(out, op)
				}
			}
		}
		return out, nil
	default:
		return nil, newError(http.StatusBadRequest, "bad_request", "invalid router scope")
	}
}

// Execute dispatches one canonical host or manifest-declared plugin operation
// with identical auth, project-binding, and confirmation enforcement across
// HTTP, MCP, and CLI.
func (r *Router) Execute(ctx context.Context, req Request) (Response, error) {
	if r == nil || r.service == nil {
		return Response{}, newError(http.StatusNotFound, "not_found", "router unavailable")
	}
	opName := strings.TrimSpace(req.Operation)

	// 1. Direct HTTP plugin route dispatch when presented by HTTP adapter.
	if opName == "" && req.HTTPMethod != "" && req.HTTPPath != "" {
		return r.executePluginByHTTP(ctx, req)
	}
	if opName == "" {
		return Response{}, newError(http.StatusBadRequest, "bad_request", "operation required")
	}
	// Accept optional "plugin:" prefix alias for plugin routes.
	opName = strings.TrimPrefix(opName, "plugin:")

	// 2. Built-in host system & project operations.
	if spec, ok := LookupBuiltin(opName); ok {
		return r.executeBuiltin(ctx, spec, req)
	}

	// 3. Manifest-declared plugin operation (by operation name, e.g. from MCP or CLI).
	if req.Scope == ScopeSystem {
		return Response{}, newError(http.StatusForbidden, "forbidden", "plugin operations require project scope")
	}
	return r.executePluginByOperation(ctx, opName, req)
}

type adminActionInput struct {
	ProjectID       string          `json:"project_id"`
	PluginID        string          `json:"plugin_id"`
	Version         string          `json:"version"`
	Ready           bool            `json:"ready"`
	Capability      string          `json:"capability"`
	Capabilities    []string        `json:"capabilities"`
	Resource        string          `json:"resource"`
	Key             string          `json:"key"`
	Values          map[string]any  `json:"values"`
	Confirmed       bool            `json:"confirmed"`
	Revision        uint64          `json:"revision"`
	Dependents      []string        `json:"dependents"`
	Dependencies    *[]string       `json:"dependencies"`
	Name            string          `json:"name"`
	Slug            string          `json:"slug"`
	Payload         json.RawMessage `json:"payload"`
	TargetOperation string          `json:"target_operation"`
	PageID          string          `json:"page_id"`
	After           string          `json:"after"`
	Search          string          `json:"search"`
	Limit           int             `json:"limit"`
}

func (r *Router) executeBuiltin(ctx context.Context, spec Operation, req Request) (Response, error) {
	if req.Scope != "" && req.Scope != spec.Scope {
		return Response{}, newError(http.StatusForbidden, "forbidden", "admin operation belongs to a different namespace")
	}
	actor, err := r.resolveOperator(req.Auth)
	if err != nil {
		return Response{}, err
	}

	rawFields, err := ParseJSONObject(req.Input)
	if err != nil {
		return Response{}, err
	}

	var cmd adminActionInput
	confirmed := req.Confirmed
	if isDatabaseOrWorkflowOp(spec.Name) || isStudioFunctionOp(spec.Name) {
		if rawConf, ok := rawFields["confirmed"]; ok {
			var flag bool
			if json.Unmarshal(rawConf, &flag) != nil {
				return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid confirmation field")
			}
			confirmed = confirmed || flag
		}
	} else if len(bytes.TrimSpace(req.Input)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(req.Input))
		dec.UseNumber()
		if err := dec.Decode(&cmd); err != nil {
			return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid admin command")
		}
		confirmed = confirmed || cmd.Confirmed
	}
	if spec.RequiresConfirmation && !confirmed {
		return Response{}, newError(http.StatusBadRequest, "confirmation_required", "explicit confirmation required")
	}

	var boundProject project.Project
	if spec.Scope == ScopeProject && (req.Scope == ScopeProject || r.service.ProjectStore() != nil) {
		if p, pErr := r.resolveActiveProject(ctx, req.ProjectID); pErr == nil {
			boundProject = p
			if !CheckProjectIdentity(boundProject, rawFields) {
				return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid project command")
			}
			// Always bind authoritative project ID from host context, never caller JSON.
			cmd.ProjectID = boundProject.ID
		} else if req.Scope == ScopeProject {
			return Response{}, pErr
		}
	}
	if boundProject.ID == "" {
		boundProject.ID = cmd.ProjectID
	}

	switch spec.Name {
	case "system.projects.list":
		projects, err := r.service.ListProjects(actor)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: projects}, nil

	case "system.plugins.list":
		manifests, installations, err := r.service.ListPlugins(actor, cmd.ProjectID)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: map[string]any{"manifests": manifests, "installations": installations}}, nil

	case "system.audit.list":
		records, err := r.service.AuditRecords(actor)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: records}, nil

	case "system.capabilities.list":
		manifests, err := r.service.SystemCapabilities(actor)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: manifests}, nil

	case "project.plugins.list":
		manifests, installations, err := r.service.ListPlugins(actor, boundProject.ID)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: map[string]any{"manifests": manifests, "installations": installations}}, nil

	case "project.routes.list":
		routes := r.service.ProjectHTTPRoutes(boundProject.ID)
		namespace := boundProject.Slug
		if namespace == "" {
			namespace = boundProject.ID
		}
		for i := range routes {
			routes[i].Path = "/" + namespace + routes[i].Path
		}
		return Response{Data: routes}, nil

	case "project.functions.list":
		drafts, err := r.service.ListFunctionDrafts(actor, boundProject.ID)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: drafts}, nil

	case "project.function-logs.list":
		logs, err := r.service.ListFunctionLogs(actor, boundProject.ID, cmd.Name)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: logs}, nil
	}

	if resp, handled, dbErr := r.executeDatabaseAndWorkflowAdmin(ctx, spec, actor, boundProject, req.Input, confirmed); handled {
		return resp, dbErr
	}
	if resp, handled, fnErr := r.executeStudioFunctionOp(ctx, spec, actor, boundProject, req.Input); handled {
		return resp, fnErr
	}

	switch spec.Name {
	case "project.create":
		if cmd.Name != "" || cmd.Slug != "" || cmd.Values != nil {
			err = r.service.CreateProjectWithDetails(actor, cmd.ProjectID, cmd.Name, cmd.Slug, cmd.Values)
		} else {
			err = r.service.CreateProject(actor, cmd.ProjectID)
		}
	case "project.configure":
		err = r.service.ConfigureProject(actor, cmd.ProjectID, cmd.Name, cmd.Slug, cmd.Values)
	case "project.activate":
		err = r.service.SetProjectActive(actor, cmd.ProjectID, true)
	case "project.deactivate":
		err = r.service.SetProjectActive(actor, cmd.ProjectID, false)
	case "project.uninstall":
		err = r.service.UninstallProject(actor, cmd.ProjectID)
	case "plugin.readiness":
		err = r.service.SetPluginReadiness(actor, cmd.PluginID, cmd.Version, cmd.Ready)
	case "plugin.install":
		err = r.service.InstallPlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.install.activate":
		err = r.service.InstallAndActivatePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Capabilities)
	case "plugin.enable":
		if cmd.Dependencies != nil {
			if !confirmed {
				return Response{}, newError(http.StatusBadRequest, "confirmation_required", "dependency activation requires confirmation")
			}
			err = r.service.EnablePluginWithDependencies(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, *cmd.Dependencies)
		} else {
			err = r.service.EnablePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
		}
	case "plugin.worker.start":
		err = r.service.StartPluginWorker(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.remove":
		err = r.service.RemovePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.grant":
		err = r.service.GrantCapability(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Capability)
	case "plugin.grant-resource":
		err = r.service.GrantResource(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Capability, cmd.Resource)
	case "plugin.configure":
		for key, value := range cmd.Values {
			if number, ok := value.(json.Number); ok {
				integer, parseErr := number.Int64()
				if parseErr != nil || int64(int(integer)) != integer {
					return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid integer configuration")
				}
				cmd.Values[key] = int(integer)
			}
		}
		err = r.service.ConfigurePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Values)
	case "plugin.admin.inventory":
		limit := cmd.Limit
		if limit == 0 {
			limit = 50
		}
		inventory, invErr := r.service.AdminInventorySearch(actor, cmd.PageID, admin.PluginInvocation{ProjectID: cmd.ProjectID, PluginID: cmd.PluginID, Version: cmd.Version}, cmd.After, cmd.Search, limit)
		if invErr != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", invErr.Error())
		}
		return Response{Data: inventory}, nil
	case "plugin.admin.revision":
		revision, revErr := r.service.AdminPageRevision(actor, cmd.PageID, admin.PluginInvocation{ProjectID: cmd.ProjectID, PluginID: cmd.PluginID, Version: cmd.Version, Operation: cmd.TargetOperation, Payload: cmd.Payload})
		if revErr != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", revErr.Error())
		}
		return Response{Data: map[string]uint64{"revision": revision}}, nil
	case "plugin.admin.invoke", "plugin.admin.query":
		invoke := r.service.InvokeAdminPage
		if spec.Name == "plugin.admin.query" {
			invoke = r.service.QueryAdminPage
		}
		resp, invokeErr := invoke(actor, cmd.PageID, admin.PluginInvocation{ProjectID: cmd.ProjectID, PluginID: cmd.PluginID, Version: cmd.Version, Operation: cmd.TargetOperation, Payload: cmd.Payload})
		if invokeErr != nil {
			status, code := http.StatusForbidden, "forbidden"
			if errors.Is(invokeErr, plugin.ErrTableRevision) || errors.Is(invokeErr, plugin.ErrModelConflict) {
				status, code = http.StatusConflict, "conflict"
			}
			return Response{}, newError(status, code, invokeErr.Error())
		}
		return Response{Data: resp}, nil
	case "plugin.invoke":
		resp, invokeErr := r.service.InvokePlugin(actor, admin.PluginInvocation{ProjectID: cmd.ProjectID, PluginID: cmd.PluginID, Version: cmd.Version, Operation: cmd.TargetOperation, Payload: cmd.Payload})
		if invokeErr != nil {
			status, code := http.StatusForbidden, "forbidden"
			if errors.Is(invokeErr, plugin.ErrTableRevision) || errors.Is(invokeErr, plugin.ErrModelConflict) {
				status, code = http.StatusConflict, "conflict"
			}
			return Response{}, newError(status, code, invokeErr.Error())
		}
		return Response{Data: resp}, nil
	case "plugin.revoke":
		err = r.service.RevokeCapability(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Capability)
	case "plugin.approve-capability":
		err = r.service.ApprovePluginCapability(actor, cmd.ProjectID, cmd.PluginID, cmd.Version, cmd.Capability)
	case "plugin.promote":
		err = r.service.PromotePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.drain":
		err = r.service.DrainPlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.stop-immediate":
		err = r.service.StopPluginImmediately(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.stop":
		err = r.service.StopPlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.resume":
		err = r.service.ResumePlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.disable.preview":
		preview, previewErr := r.service.PreviewDisable(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
		if previewErr != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", previewErr.Error())
		}
		return Response{Data: preview}, nil
	case "plugin.disable.apply":
		err = r.service.ApplyDisable(actor, plugin.DisablePreview{ProjectID: cmd.ProjectID, PluginID: cmd.PluginID, Version: cmd.Version, Revision: cmd.Revision, Dependents: cmd.Dependents})
	case "plugin.recover":
		err = r.service.RecoverPlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "plugin.rollback":
		err = r.service.RollbackPlugin(actor, cmd.ProjectID, cmd.PluginID, cmd.Version)
	case "durable-data.delete":
		err = r.service.DeleteDurableData(actor, cmd.ProjectID, cmd.PluginID, cmd.Key)
	default:
		return Response{}, newError(http.StatusBadRequest, "bad_request", "unsupported admin operation")
	}

	if err != nil {
		return Response{}, newError(http.StatusForbidden, "forbidden", err.Error())
	}
	return Response{NoContent: true}, nil
}

func (r *Router) executePluginByHTTP(ctx context.Context, req Request) (Response, error) {
	p, err := r.resolveActiveProject(ctx, req.ProjectID)
	if err != nil {
		return Response{}, err
	}
	route, found := r.service.MatchHTTPRoute(p.ID, req.HTTPMethod, req.HTTPPath)
	if !found {
		return Response{}, newError(http.StatusNotFound, "not_found", formatStatusText(http.StatusNotFound))
	}
	return r.invokeMatchedPluginRoute(ctx, p, route, req)
}

func (r *Router) executePluginByOperation(ctx context.Context, operation string, req Request) (Response, error) {
	p, err := r.resolveActiveProject(ctx, req.ProjectID)
	if err != nil {
		return Response{}, err
	}
	routes := r.service.ProjectHTTPRoutes(p.ID)
	var declared *plugin.HTTPRouteMatch
	for i := range routes {
		if routes[i].Operation == operation {
			declared = &routes[i]
			break
		}
	}
	if declared == nil {
		return Response{}, newError(http.StatusNotFound, "not_found", "unknown operation: "+operation)
	}
	fields, err := ParseJSONObject(req.Input)
	if err != nil {
		return Response{}, err
	}
	// Resolve any {param} or :param placeholders from input so MatchHTTPRoute binds the exact path.
	resolvedPath := declared.Path
	for _, seg := range strings.Split(strings.Trim(declared.Path, "/"), "/") {
		var param string
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && len(seg) > 2 {
			param = seg[1 : len(seg)-1]
		} else if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			param = seg[1:]
		} else {
			continue
		}
		raw, ok := fields[param]
		if !ok {
			return Response{}, newError(http.StatusBadRequest, "bad_request", "missing route parameter: "+param)
		}
		var val string
		if json.Unmarshal(raw, &val) != nil || val == "" || strings.Contains(val, "/") {
			return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid route parameter: "+param)
		}
		resolvedPath = strings.Replace(resolvedPath, seg, val, 1)
	}
	route, found := r.service.MatchHTTPRoute(p.ID, declared.Method, resolvedPath)
	if !found {
		return Response{}, newError(http.StatusNotFound, "not_found", formatStatusText(http.StatusNotFound))
	}
	return r.invokeMatchedPluginRoute(ctx, p, route, req)
}

func (r *Router) invokeMatchedPluginRoute(ctx context.Context, p project.Project, route plugin.HTTPRouteMatch, req Request) (Response, error) {
	credential := ""
	switch route.Auth {
	case "operator":
		actor, err := r.resolveOperator(req.Auth)
		if err != nil {
			return Response{}, newError(http.StatusForbidden, "forbidden", "forbidden")
		}
		credential = actor.ID
	case "user":
		if req.Auth.UserToken == "" {
			return Response{}, newError(http.StatusForbidden, "forbidden", "forbidden")
		}
		credential = req.Auth.UserToken
	case "public":
	default:
		return Response{}, newError(http.StatusForbidden, "forbidden", "forbidden")
	}

	noStore := route.PluginID == "auth" || route.PluginID == "leaderboards" ||
		(route.PluginID == "database" && (strings.HasPrefix(route.Operation, "database.published.user.watch.") ||
			strings.HasPrefix(route.Operation, "database.published.public.watch.")))

	if route.PluginID == "auth" && (route.Operation == "auth.resume" || route.Operation == "auth.refresh") && req.RawQuery != "" {
		return Response{NoStore: true}, newError(http.StatusBadRequest, "bad_request", "auth recovery requires a JSON body")
	}

	fields := make(map[string]json.RawMessage)
	for key, val := range req.QueryParams {
		encoded, _ := json.Marshal(val)
		fields[key] = encoded
	}
	if len(bytes.TrimSpace(req.Input)) > 0 {
		body, err := ParseJSONObject(req.Input)
		if err != nil {
			return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "invalid JSON object")
		}
		for key, value := range body {
			if _, duplicate := fields[key]; duplicate {
				return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "conflicting request fields")
			}
			fields[key] = value
		}
	}
	for key, value := range route.Params {
		if supplied, exists := fields[key]; exists {
			var typed string
			if json.Unmarshal(supplied, &typed) != nil || typed != value {
				return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "conflicting route parameter")
			}
		}
		encoded, _ := json.Marshal(value)
		fields[key] = encoded
	}
	if !CheckProjectIdentity(p, fields) {
		return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "conflicting project identity")
	}
	// Never forward caller-supplied project identity into an isolated worker.
	delete(fields, "project_id")
	delete(fields, "projectId")
	delete(fields, "project")

	payload, err := json.Marshal(fields)
	if err != nil {
		return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "invalid payload")
	}

	response, err := r.service.InvokeHTTPRouteContext(ctx, p.ID, route, payload, credential)
	if err != nil {
		status, code := http.StatusForbidden, "forbidden"
		if errors.Is(err, plugin.ErrTableRevision) || errors.Is(err, plugin.ErrModelConflict) {
			status, code = http.StatusConflict, "conflict"
		}
		if errors.Is(err, plugin.ErrNotInstalled) || errors.Is(err, plugin.ErrDisabled) ||
			errors.Is(err, plugin.ErrNotReady) || errors.Is(err, plugin.ErrNotRegistered) ||
			errors.Is(err, plugin.ErrProjectInvalid) {
			status, code = http.StatusNotFound, "not_found"
		}
		return Response{NoStore: noStore}, newError(status, code, formatStatusText(status))
	}
	if !response.Success || response.ErrorCode != "" {
		return Response{NoStore: noStore}, newError(http.StatusBadRequest, "bad_request", "plugin invocation rejected")
	}
	if len(response.Payload) > 0 && !json.Valid(response.Payload) {
		return Response{NoStore: noStore}, newError(http.StatusBadGateway, "bad_gateway", "invalid plugin response")
	}
	if len(response.Payload) == 0 {
		return Response{RawJSON: []byte("{}"), NoStore: noStore}, nil
	}
	return Response{RawJSON: response.Payload, NoStore: noStore}, nil
}
