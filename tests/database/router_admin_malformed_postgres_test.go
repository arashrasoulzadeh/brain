package database_test

import (
	"net/http"
	"testing"

	"brain/internal/router"
)

func verifyRouterDatabaseMalformedInput(t *testing.T, pid string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	for _, tc := range []struct {
		operation string
		field     string
	}{
		{"project.database.credentials.list", "limit"},
		{"project.database.credentials.issue", "scope"},
		{"project.database.credentials.rotate", "generation"},
		{"project.database.credentials.revoke", "id"},
		{"project.database.schema.inspect", "table"},
		{"project.database.migrations.preview", "definition"},
		{"project.database.migrations.audit", "after_seq"},
		{"project.database.migrations.suspend", "table"},
		{"project.database.migrations.apply", "definition"},
		{"project.database.migrations.rollback", "expected_fingerprint"},
		{"project.database.migrations.republish", "exposure"},
		{"project.functions.schedules.list", "limit"},
		{"project.functions.schedules.upsert", "schedule_id"},
		{"project.functions.schedules.delete", "schedule_id"},
		{"project.functions.triggers.list", "limit"},
		{"project.functions.triggers.upsert", "operations"},
		{"project.functions.triggers.delete", "trigger_id"},
		{"project.functions.jobs.dead-letter.list", "limit"},
		{"project.functions.jobs.dead-letter.requeue", "job_id"},
		{"project.workflows.runs.list", "workflow_name"},
		{"project.workflows.runs.get", "run_id"},
		{"project.workflows.runs.start", "version"},
		{"project.workflows.runs.replay", "run_id"},
		{"project.workflows.approvals.list", "pending_only"},
		{"project.workflows.approvals.decide", "decision"},
		{"project.database.watches.list", "table"},
		{"project.database.watches.revoke", "ticket_digest"},
		{"project.database.imports.list", "limit"},
		{"project.files.reconcile", "version"},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			res, err := call(pid, tc.operation, map[string]any{tc.field: []bool{true}})
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" || typed.Message != "invalid JSON input" || res.Data != nil || len(res.RawJSON) != 0 {
				t.Fatalf("malformed typed input did not fail before execution: %v", err)
			}
		})
	}
}
