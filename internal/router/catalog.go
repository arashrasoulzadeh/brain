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
	// --- PostgreSQL Credentials ---
	{
		Name: "project.database.credentials.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "List host-managed PostgreSQL server credentials (non-secret metadata only)",
		InputSchema: objSchema(map[string]any{
			"after": strProp("Pagination cursor credential ID"),
			"limit": intProp("Page size (1..100)"),
		}),
	},
	{
		Name: "project.database.credentials.issue", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Issue a new scoped PostgreSQL server credential (host-only secret shown once; requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"scope":       map[string]any{"type": "array", "description": "Scoped table/operation grants"},
			"ttl_seconds": intProp("Credential lifetime in seconds"),
			"confirmed":   boolProp("Explicit confirmation required"),
		}, "scope", "confirmed"),
	},
	{
		Name: "project.database.credentials.rotate", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Rotate an active PostgreSQL server credential (invalidates previous secret; requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"id":          strProp("Credential ID"),
			"generation":  intProp("Expected current generation"),
			"ttl_seconds": intProp("New lifetime in seconds"),
			"confirmed":   boolProp("Explicit confirmation required"),
		}, "id", "generation", "confirmed"),
	},
	{
		Name: "project.database.credentials.revoke", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Revoke a PostgreSQL server credential immediately (requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"id":        strProp("Credential ID"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "id", "confirmed"),
	},
	// --- Advanced Migrations & Relationships ---
	{
		Name: "project.database.schema.inspect", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Inspect PostgreSQL table schema, indexes, foreign keys, constraints, and read-exposure status",
		InputSchema: objSchema(map[string]any{"table": strProp("Table name")}, "table"),
	},
	{
		Name: "project.database.migrations.preview", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Preview SQL plan and dependency impact of a schema or destructive migration without mutating data",
		InputSchema: objSchema(map[string]any{"definition": anyObjProp("Migration definition")}, "definition"),
	},
	{
		Name: "project.database.migrations.audit", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Review durable PostgreSQL migration audit events for a table",
		InputSchema: objSchema(map[string]any{
			"table":     strProp("Optional table name filter"),
			"after_seq": intProp("Optional sequence cursor"),
			"limit":     intProp("Page size"),
		}),
	},
	{
		Name: "project.database.migrations.suspend", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Suspend table read/write exposure prior to destructive migration (requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"table":     strProp("Table name"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "table", "confirmed"),
	},
	{
		Name: "project.database.migrations.apply", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Apply a reviewed destructive or type-changing migration with verified backup prerequisite (requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"definition": anyObjProp("Migration definition"),
			"mode":       strProp("Execution mode (apply)"),
			"backup":     anyObjProp("Verified backup prerequisite (backup_id, digest, verified_at)"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "definition", "backup", "confirmed"),
	},
	{
		Name: "project.database.migrations.rollback", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Roll back suspended exposure for a table (requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"table":                strProp("Table name"),
			"expected_fingerprint": strProp("Expected schema fingerprint"),
			"confirmed":            boolProp("Explicit confirmation required"),
		}, "table", "expected_fingerprint", "confirmed"),
	},
	{
		Name: "project.database.migrations.republish", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Republish a suspended table with reviewed read exposure after migration (requires recent auth and confirmation)",
		InputSchema: objSchema(map[string]any{
			"table":                strProp("Table name"),
			"migration_id":         strProp("Completed migration ID"),
			"expected_version":     intProp("Expected schema version"),
			"expected_fingerprint": strProp("Expected schema fingerprint"),
			"exposure":             anyObjProp("Reviewed ReadExposure policy"),
			"confirmed":            boolProp("Explicit confirmation required"),
		}, "table", "migration_id", "expected_version", "expected_fingerprint", "exposure", "confirmed"),
	},
	// --- Scheduled & Record-Change Triggers + Durable Workflows ---
	{
		Name: "project.functions.schedules.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List UTC cron function schedules in the project",
		InputSchema: objSchema(map[string]any{"limit": intProp("Page size")}),
	},
	{
		Name: "project.functions.schedules.upsert", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Create or update a UTC cron schedule for a published function",
		InputSchema: objSchema(map[string]any{
			"schedule_id":       strProp("Schedule ID"),
			"function_name":     strProp("Published function name"),
			"published_version": intProp("Pinned published function version"),
			"cron_expr":         strProp("5-field UTC cron expression"),
			"enabled":           boolProp("Whether the schedule is enabled"),
		}, "schedule_id", "function_name", "published_version", "cron_expr"),
	},
	{
		Name: "project.functions.schedules.delete", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Delete a function schedule (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"schedule_id": strProp("Schedule ID"),
			"confirmed":   boolProp("Explicit confirmation required"),
		}, "schedule_id", "confirmed"),
	},
	{
		Name: "project.functions.triggers.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List record-change function triggers in the project",
		InputSchema: objSchema(map[string]any{"limit": intProp("Page size")}),
	},
	{
		Name: "project.functions.triggers.upsert", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Create or update a record-change trigger for a published function",
		InputSchema: objSchema(map[string]any{
			"trigger_id":        strProp("Trigger ID"),
			"table_name":        strProp("Target table name"),
			"operations":        arrStrProp("Operations (insert, update, delete)"),
			"filter":            anyObjProp("Optional equality filter map"),
			"function_name":     strProp("Published function name"),
			"published_version": intProp("Pinned published function version"),
			"enabled":           boolProp("Whether the trigger is enabled"),
			"max_fanout":        intProp("Maximum fan-out (1..16)"),
		}, "trigger_id", "table_name", "operations", "function_name", "published_version"),
	},
	{
		Name: "project.functions.triggers.delete", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Delete a record-change trigger (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"trigger_id": strProp("Trigger ID"),
			"confirmed":  boolProp("Explicit confirmation required"),
		}, "trigger_id", "confirmed"),
	},
	{
		Name: "project.functions.jobs.dead-letter.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List dead-letter durable function jobs",
		InputSchema: objSchema(map[string]any{"limit": intProp("Page size")}),
	},
	{
		Name: "project.functions.jobs.dead-letter.requeue", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Requeue a dead-letter function job for retry (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"job_id":    strProp("Dead-letter job ID"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "job_id", "confirmed"),
	},
	{
		Name: "project.workflows.runs.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "List durable workflow runs in the project",
		InputSchema: objSchema(map[string]any{
			"workflow_name": strProp("Optional workflow name filter"),
			"limit":         intProp("Page size"),
		}),
	},
	{
		Name: "project.workflows.runs.get", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Inspect one durable workflow run and its step ledger",
		InputSchema: objSchema(map[string]any{"run_id": strProp("Workflow run ID")}, "run_id"),
	},
	{
		Name: "project.workflows.runs.start", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Start a durable workflow run",
		InputSchema: objSchema(map[string]any{
			"workflow_name":   strProp("Workflow name"),
			"version":         intProp("Workflow version"),
			"idempotency_key": strProp("Idempotency key"),
			"input":           anyObjProp("Initial workflow JSON input"),
		}, "workflow_name", "version", "idempotency_key"),
	},
	{
		Name: "project.workflows.runs.replay", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Reset a failed durable workflow run for deterministic replay (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"run_id":    strProp("Workflow run ID"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "run_id", "confirmed"),
	},
	{
		Name: "project.workflows.approvals.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "List workflow approvals (pending or historical)",
		InputSchema: objSchema(map[string]any{
			"pending_only": boolProp("Filter to pending approvals only"),
			"limit":        intProp("Page size"),
		}),
	},
	{
		Name: "project.workflows.approvals.decide", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Approve or reject a pending workflow approval step (distinct approver and explicit confirmation required)",
		InputSchema: objSchema(map[string]any{
			"approval_id": strProp("Approval ID"),
			"decision":    strProp("approved or rejected"),
			"reason":      strProp("Audit reason for decision"),
			"confirmed":   boolProp("Explicit confirmation required"),
		}, "approval_id", "decision", "confirmed"),
	},
	// --- Database Watch Subscriptions ---
	{
		Name: "project.database.watches.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "List authorized database watch subscriptions in the project",
		InputSchema: objSchema(map[string]any{
			"table": strProp("Optional table name filter"),
			"limit": intProp("Page size"),
		}),
	},
	{
		Name: "project.database.watches.health", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Inspect aggregate health metrics for project database watch subscriptions",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "project.database.watches.revoke", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Revoke an active database watch subscription immediately (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"ticket_digest": strProp("64-hex watch ticket digest"),
			"confirmed":     boolProp("Explicit confirmation required"),
		}, "ticket_digest", "confirmed"),
	},
	// --- Database Health, Imports & File Reconciliation ---
	{
		Name: "project.database.health", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "Inspect live PostgreSQL pool, table, watch, job, approval, and import health metrics",
		InputSchema: objSchema(map[string]any{}),
	},
	{
		Name: "project.database.imports.list", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary:     "List resumable SQLite-to-PostgreSQL import checkpoints and verification status",
		InputSchema: objSchema(map[string]any{"limit": intProp("Page size")}),
	},
	{
		Name: "project.files.reconcile", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Reconcile project file metadata and clean orphan binary chunks (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"version":   strProp("Files plugin version (default 0.1.0)"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "confirmed"),
	},
	// --- Functions Studio Authoring & Lifecycle ---
	{
		Name: "project.functions.get", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Inspect one function draft and its pinned immutable published versions",
		InputSchema: objSchema(map[string]any{
			"name": strProp("Function name"),
		}, "name"),
	},
	{
		Name: "project.functions.create", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Create a project-scoped function draft",
		InputSchema: objSchema(map[string]any{
			"name":             strProp("Function name"),
			"source":           strProp("JavaScript module source"),
			"function_version": intProp("Initial version (default 1)"),
			"public":           boolProp("Configure public route visibility"),
			"permissions":      arrStrProp("Configured capability/resource permissions"),
			"method":           strProp("Optional HTTP method (source config is authoritative)"),
		}, "name", "source"),
	},
	{
		Name: "project.functions.update", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Save updated source code and draft version for an existing function",
		InputSchema: objSchema(map[string]any{
			"name":             strProp("Function name"),
			"source":           strProp("JavaScript module source"),
			"function_version": intProp("Positive draft version number"),
		}, "name", "source", "function_version"),
	},
	{
		Name: "project.functions.permissions", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Update configured permissions and public visibility for a function",
		InputSchema: objSchema(map[string]any{
			"name":        strProp("Function name"),
			"permissions": arrStrProp("Configured capability/resource permissions"),
			"public":      boolProp("Public route enabled flag"),
		}, "name"),
	},
	{
		Name: "project.functions.test", Scope: ScopeProject, Auth: AuthOperator, ReadOnly: true,
		Summary: "Run host preflight validation on function source without saving or executing",
		InputSchema: objSchema(map[string]any{
			"name":   strProp("Function name"),
			"source": strProp("JavaScript module source"),
		}, "name", "source"),
	},
	{
		Name: "project.functions.run", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Execute function source in an isolated operator-authorized sandbox with JSON input",
		InputSchema: objSchema(map[string]any{
			"name":   strProp("Function name"),
			"source": strProp("JavaScript module source"),
			"input":  map[string]any{"description": "JSON input payload"},
		}, "name", "source"),
	},
	{
		Name: "project.functions.publish", Scope: ScopeProject, Auth: AuthOperator,
		Summary: "Pin and activate an immutable published version of a saved function draft",
		InputSchema: objSchema(map[string]any{
			"name":   strProp("Function name"),
			"method": strProp("Optional method hint (source config is authoritative)"),
		}, "name"),
	},
	{
		Name: "project.functions.rollback", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Roll back the active published function pointer to a previously pinned immutable version (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"name":             strProp("Function name"),
			"function_version": intProp("Previously published version to activate"),
			"confirmed":        boolProp("Explicit confirmation required"),
		}, "name", "function_version", "confirmed"),
	},
	{
		Name: "project.functions.delete", Scope: ScopeProject, Auth: AuthOperator, RequiresConfirmation: true,
		Summary: "Delete an unpublished (private) function draft (requires explicit confirmation)",
		InputSchema: objSchema(map[string]any{
			"name":      strProp("Function name"),
			"confirmed": boolProp("Explicit confirmation required"),
		}, "name", "confirmed"),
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
