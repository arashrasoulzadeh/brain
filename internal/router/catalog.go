package router

import (
	"sort"
	"strings"

	"brain/internal/plugin"
)

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}
func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}
func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}
func arrStrProp(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}
func anyObjProp(desc string) map[string]any {
	return map[string]any{"type": "object", "description": desc}
}

// IsSystemAdminOperation reports whether an admin action belongs exclusively to
// the server control-plane namespace rather than a project namespace.
func IsSystemAdminOperation(operation string) bool {
	switch operation {
	case "project.create", "project.configure", "project.activate", "project.deactivate", "project.uninstall", "plugin.readiness":
		return true
	default:
		return false
	}
}

// RequiresAdminConfirmation reports whether an admin operation requires an
// explicit operator confirmation flag across HTTP, MCP, and CLI surfaces.
func RequiresAdminConfirmation(operation string) bool {
	switch operation {
	case "plugin.install.activate", "plugin.approve-capability", "plugin.remove", "plugin.revoke",
		"plugin.stop-immediate", "plugin.stop", "plugin.rollback", "plugin.disable.apply",
		"project.deactivate", "project.uninstall", "durable-data.delete", "plugin.admin.invoke":
		return true
	default:
		return false
	}
}

var builtinOperations = []Operation{
	// System read operations
	{
		Name: "system.projects.list", Scope: ScopeSystem, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List all projects visible to the authenticated operator",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "system.plugins.list", Scope: ScopeSystem, Auth: AuthOperator, ReadOnly: true,
		Summary: "List registered plugin manifests and optional project installations",
		InputSchema: objSchema(map[string]any{
			"project_id": strProp("Optional project ID to filter installations"),
		}),
	},
	{
		Name: "system.audit.list", Scope: ScopeSystem, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List host operator audit records",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "system.capabilities.list", Scope: ScopeSystem, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List system plugin capabilities and manifest contracts",
		InputSchema: objSchema(map[string]any{}),
	},

	// System control-plane mutations
	{
		Name: "project.create", Scope: ScopeSystem, Auth: AuthOperator,
		Summary: "Create a new isolated project namespace",
		InputSchema: objSchema(map[string]any{
			"project_id": strProp("Unique project identifier"),
			"name":       strProp("Display name"),
			"slug":       strProp("URL slug"),
			"values":     anyObjProp("Optional project settings"),
		}, "project_id"),
	},
	{
		Name: "project.configure", Scope: ScopeSystem, Auth: AuthOperator,
		Summary: "Update project name, slug, or configuration values",
		InputSchema: objSchema(map[string]any{
			"project_id": strProp("Target project identifier"),
			"name":       strProp("Display name"),
			"slug":       strProp("URL slug"),
			"values":     anyObjProp("Project configuration values"),
		}, "project_id"),
	},
	{
		Name: "project.activate", Scope: ScopeSystem, Auth: AuthOperator,
		Summary:     "Activate a project namespace",
		InputSchema: objSchema(map[string]any{"project_id": strProp("Target project identifier")}, "project_id"),
	},
	{
		Name: "project.deactivate", Scope: ScopeSystem, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Deactivate a project namespace (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"project_id": strProp("Target project identifier"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "project_id", "confirmed"),
	},
	{
		Name: "project.uninstall", Scope: ScopeSystem, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Uninstall a project namespace (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"project_id": strProp("Target project identifier"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "project_id", "confirmed"),
	},
	{
		Name: "plugin.readiness", Scope: ScopeSystem, Auth: AuthOperator,
		Summary: "Mark a registered plugin artifact version ready or not ready",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
			"ready":     boolProp("Readiness status"),
		}, "plugin_id", "version", "ready"),
	},

	// Project read operations
	{
		Name: "project.plugins.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List plugin manifests and installations for the active project",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "project.routes.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List active HTTP routes declared by installed plugins in the project",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "project.functions.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List function drafts and published versions for the active project",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "project.function-logs.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List recent function execution logs for the active project",
		InputSchema: objSchema(map[string]any{"name": strProp("Optional function name filter")}),
	},

	// Project plugin lifecycle & admin operations
	{
		Name: "plugin.install", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Install a plugin version into the active project",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
		}, "plugin_id", "version"),
	},
	{
		Name: "plugin.install.activate", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Install, grant approved capabilities, and activate a plugin version (requires confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id":    strProp("Plugin identifier"),
			"version":      strProp("Plugin version"),
			"capabilities": arrStrProp("Capabilities to grant"),
			"confirmed":    boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "confirmed"),
	},
	{
		Name: "plugin.enable", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Enable an installed plugin version",
		InputSchema: objSchema(map[string]any{
			"plugin_id":    strProp("Plugin identifier"),
			"version":      strProp("Plugin version"),
			"dependencies": arrStrProp("Optional dependency list (requires confirmed=true when supplied)"),
			"confirmed":    boolProp("Required when enabling dependencies"),
		}, "plugin_id", "version"),
	},
	{
		Name: "plugin.worker.start", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Start the isolated worker for an installed plugin version",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
		}, "plugin_id", "version"),
	},
	{
		Name: "plugin.remove", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Remove an installed plugin version (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "confirmed"),
	},
	{
		Name: "plugin.grant", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Grant a manifest capability to an installed plugin",
		InputSchema: objSchema(map[string]any{
			"plugin_id":  strProp("Plugin identifier"),
			"version":    strProp("Plugin version"),
			"capability": strProp("Capability name"),
		}, "plugin_id", "version", "capability"),
	},
	{
		Name: "plugin.grant-resource", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Grant a resource-scoped capability to an installed plugin",
		InputSchema: objSchema(map[string]any{
			"plugin_id":  strProp("Plugin identifier"),
			"version":    strProp("Plugin version"),
			"capability": strProp("Capability name"),
			"resource":   strProp("Resource identifier"),
		}, "plugin_id", "version", "capability", "resource"),
	},
	{
		Name: "plugin.configure", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Configure plugin settings for the active project",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
			"values":    anyObjProp("Configuration key/value map"),
		}, "plugin_id", "version", "values"),
	},
	{
		Name: "plugin.revoke", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Revoke a capability from an installed plugin (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id":  strProp("Plugin identifier"),
			"version":    strProp("Plugin version"),
			"capability": strProp("Capability name"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "capability", "confirmed"),
	},
	{
		Name: "plugin.approve-capability", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Approve a sensitive capability for an installed plugin (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id":  strProp("Plugin identifier"),
			"version":    strProp("Plugin version"),
			"capability": strProp("Capability name"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "capability", "confirmed"),
	},
	{
		Name: "plugin.promote", Scope: ScopeProject, Auth: AuthOperator,
		Summary:     "Promote a plugin version to active in the project",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version")}, "plugin_id", "version"),
	},
	{
		Name: "plugin.drain", Scope: ScopeProject, Auth: AuthOperator,
		Summary:     "Drain an installed plugin version",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version")}, "plugin_id", "version"),
	},
	{
		Name: "plugin.stop-immediate", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary:     "Immediately stop an installed plugin version (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version"), "confirmed": boolProp("Explicit confirmation required")}, "plugin_id", "version", "confirmed"),
	},
	{
		Name: "plugin.stop", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary:     "Stop an installed plugin version (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version"), "confirmed": boolProp("Explicit confirmation required")}, "plugin_id", "version", "confirmed"),
	},
	{
		Name: "plugin.resume", Scope: ScopeProject, Auth: AuthOperator,
		Summary:     "Resume a stopped plugin version",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version")}, "plugin_id", "version"),
	},
	{
		Name: "plugin.disable.preview", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Preview dependent plugins affected by disabling a plugin version",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version")}, "plugin_id", "version"),
	},
	{
		Name: "plugin.disable.apply", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Apply a reviewed plugin disable preview (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id":  strProp("Plugin identifier"),
			"version":    strProp("Plugin version"),
			"revision":   intProp("Preview revision"),
			"dependents": arrStrProp("Affected dependent plugins"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "revision", "confirmed"),
	},
	{
		Name: "plugin.recover", Scope: ScopeProject, Auth: AuthOperator,
		Summary:     "Recover a failed plugin worker",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version")}, "plugin_id", "version"),
	},
	{
		Name: "plugin.rollback", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary:     "Roll back to a previous plugin version (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{"plugin_id": strProp("Plugin identifier"), "version": strProp("Plugin version"), "confirmed": boolProp("Explicit confirmation required")}, "plugin_id", "version", "confirmed"),
	},
	{
		Name: "plugin.admin.inventory", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Search manifest-driven admin inventory for a plugin page",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"version":   strProp("Plugin version"),
			"page_id":   strProp("Admin page identifier"),
			"after":     strProp("Pagination cursor"),
			"search":    strProp("Search filter"),
			"limit":     intProp("Page size limit"),
		}, "plugin_id", "version", "page_id"),
	},
	{
		Name: "plugin.admin.revision", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Read current optimistic revision for an admin page operation",
		InputSchema: objSchema(map[string]any{
			"plugin_id":        strProp("Plugin identifier"),
			"version":          strProp("Plugin version"),
			"page_id":          strProp("Admin page identifier"),
			"target_operation": strProp("Plugin operation"),
			"payload":          anyObjProp("Operation payload"),
		}, "plugin_id", "version", "page_id", "target_operation"),
	},
	{
		Name: "plugin.admin.query", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Run a read-only plugin admin page query",
		InputSchema: objSchema(map[string]any{
			"plugin_id":        strProp("Plugin identifier"),
			"version":          strProp("Plugin version"),
			"page_id":          strProp("Admin page identifier"),
			"target_operation": strProp("Plugin operation"),
			"payload":          anyObjProp("Operation payload"),
		}, "plugin_id", "version", "page_id", "target_operation"),
	},
	{
		Name: "plugin.admin.invoke", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Run a mutating plugin admin page operation (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id":        strProp("Plugin identifier"),
			"version":          strProp("Plugin version"),
			"page_id":          strProp("Admin page identifier"),
			"target_operation": strProp("Plugin operation"),
			"payload":          anyObjProp("Operation payload"),
			"confirmed":        boolProp("Explicit confirmation required"),
		}, "plugin_id", "version", "page_id", "target_operation", "confirmed"),
	},
	{
		Name: "plugin.invoke", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Invoke a declared plugin operation directly as an operator",
		InputSchema: objSchema(map[string]any{
			"plugin_id":        strProp("Plugin identifier"),
			"version":          strProp("Plugin version"),
			"target_operation": strProp("Plugin operation"),
			"payload":          anyObjProp("Operation payload"),
		}, "plugin_id", "version", "target_operation"),
	},
	{
		Name: "durable-data.delete", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Delete a durable plugin state record (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"plugin_id": strProp("Plugin identifier"),
			"key":       strProp("Durable state key"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "plugin_id", "key", "confirmed"),
	},
}

var builtinIndex = func() map[string]Operation {
	idx := make(map[string]Operation, len(builtinOperations))
	for _, op := range builtinOperations {
		idx[op.Name] = op
	}
	return idx
}()

// LookupBuiltin returns a built-in host operation descriptor by canonical name.
func LookupBuiltin(name string) (Operation, bool) {
	op, ok := builtinIndex[name]
	return op, ok
}

// projectPluginOperations converts active manifest-declared HTTP routes for one
// project into canonical router.Operation descriptors with generated JSON schemas.
func projectPluginOperations(routes []plugin.HTTPRouteMatch) []Operation {
	ops := make([]Operation, 0, len(routes))
	seen := make(map[string]bool, len(routes))
	for _, rt := range routes {
		if rt.Operation == "" || seen[rt.Operation] {
			continue
		}
		seen[rt.Operation] = true
		props := map[string]any{}
		var required []string
		for _, seg := range strings.Split(strings.Trim(rt.Path, "/"), "/") {
			var param string
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && len(seg) > 2 {
				param = seg[1 : len(seg)-1]
			} else if strings.HasPrefix(seg, ":") && len(seg) > 1 {
				param = seg[1:]
			}
			if param != "" {
				props[param] = strProp("Route parameter " + param)
				required = append(required, param)
			}
		}
		if rt.ResourceField != "" {
			if _, exists := props[rt.ResourceField]; !exists {
				props[rt.ResourceField] = strProp("Target resource " + rt.ResourceField)
				required = append(required, rt.ResourceField)
			}
		}
		schema := map[string]any{
			"type":                 "object",
			"properties":           props,
			"additionalProperties": true,
		}
		if len(required) > 0 {
			schema["required"] = required
		}
		auth := AuthOperator
		switch rt.Auth {
		case "user":
			auth = AuthUser
		case "public":
			auth = AuthPublic
		}
		ops = append(ops, Operation{
			Name:          rt.Operation,
			Scope:         ScopeProject,
			Auth:          auth,
			Summary:       rt.PluginID + " (" + rt.Version + ") " + rt.Method + " " + rt.Path,
			ReadOnly:      rt.Method == "GET",
			PluginID:      rt.PluginID,
			PluginVersion: rt.Version,
			HTTPMethod:    rt.Method,
			HTTPPath:      rt.Path,
			ResourceField: rt.ResourceField,
			InputSchema:   schema,
		})
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].Name < ops[j].Name })
	return ops
}
