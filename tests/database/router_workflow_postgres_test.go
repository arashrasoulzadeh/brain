package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterWorkflowReplay(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("workflow_router_replay", func(t *testing.T) {
		caller := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
		allow := func() error { return nil }
		def := database.WorkflowDefinition{
			WorkflowName: "router_workflow", Version: 1, Enabled: true,
			Steps: []database.WorkflowStepSpec{{Name: "review", Kind: "approval"}},
		}
		if err := store.SaveWorkflowDefinition(caller, def, allow); err != nil {
			t.Fatal(err)
		}
		def.Version = 2
		if err := store.SaveWorkflowDefinition(caller, def, allow); err != nil {
			t.Fatal(err)
		}
		def.WorkflowName = "router_other_workflow"
		def.Version = 1
		if err := store.SaveWorkflowDefinition(caller, def, allow); err != nil {
			t.Fatal(err)
		}
		const start = "project.workflows.runs.start"
		const get = "project.workflows.runs.get"
		const list = "project.workflows.runs.list"
		input := map[string]any{
			"workflow_name": "router_workflow", "version": 1,
			"idempotency_key": "router-start-key",
			"input":           map[string]any{"count": 7, "name": "first"},
		}
		for _, invalid := range []json.RawMessage{
			json.RawMessage(`[]`), json.RawMessage(`null`), json.RawMessage(`42`),
			json.RawMessage(`true`), json.RawMessage(`"text"`),
		} {
			bad, err := store.StartWorkflowRun(caller, "router_workflow", 1, "operator:integration", "invalid-input", invalid, allow)
			if !errors.Is(err, database.ErrWorkflowInvalid) || bad.RunID != "" {
				t.Fatalf("non-object workflow input was not rejected by storage: %v", err)
			}
			original := input["input"]
			input["input"] = invalid
			res, err := call(beta, start, input)
			input["input"] = original
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Message != database.ErrWorkflowInvalid.Error() || res.Data != nil {
				t.Fatalf("invalid workflow input returned unexpected response: %v", err)
			}
		}
		res, err := call(beta, start, input)
		if err != nil {
			t.Fatal(err)
		}
		run := res.Data.(database.WorkflowRun)
		if run.RunID == "" || run.Requester != "operator:integration" || run.WorkflowVersion != 1 {
			t.Fatal("invalid workflow identity")
		}
		res, err = call(beta, start, input)
		if err != nil || res.Data.(database.WorkflowRun).RunID != run.RunID {
			t.Fatalf("identical retry did not return original run: %v", err)
		}
		for _, tc := range []struct {
			field string
			value any
		}{
			{"workflow_name", "router_other_workflow"},
			{"version", 2},
			{"input", map[string]any{"count": 8, "name": "first"}},
		} {
			original := input[tc.field]
			input[tc.field] = tc.value
			res, err := call(beta, start, input)
			input[tc.field] = original
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || typed.Code != "conflict" || res.Data != nil {
				t.Fatalf("changed %s did not conflict: %v", tc.field, err)
			}
		}
		// JSON object key order is immaterial, but requester identity is not.
		same, err := store.StartWorkflowRun(caller, "router_workflow", 1, run.Requester, run.IdempotencyKey, json.RawMessage(`{"name":"first","count":7}`), allow)
		if err != nil || same.RunID != run.RunID {
			t.Fatalf("equivalent JSON retry failed: %v", err)
		}
		foreign, err := store.StartWorkflowRun(caller, "router_workflow", 1, "operator:other", run.IdempotencyKey, run.Input, allow)
		if !errors.Is(err, database.ErrIdempotency) || foreign.RunID != "" {
			t.Fatalf("another requester could replay the original run: %v", err)
		}
		denied := errors.New("fixture commit denied")
		uncommitted, err := store.StartWorkflowRun(caller, "router_workflow", 1, run.Requester, "denied-start", nil, func() error {
			return denied
		})
		if !errors.Is(err, denied) || uncommitted.RunID != "" || uncommitted.Input != nil {
			t.Fatalf("denied commit exposed an uncommitted workflow: %v", err)
		}
		res, err = call(beta, list, map[string]any{"workflow_name": "router_workflow"})
		if err != nil {
			t.Fatal(err)
		}
		rows := res.Data.(map[string]any)["runs"].([]database.WorkflowRun)
		if len(rows) != 1 || rows[0].RunID != run.RunID || string(rows[0].Input) != string(run.Input) {
			t.Fatal("conflicting retry changed the durable workflow inventory")
		}
		res, err = call(alpha, get, map[string]any{"run_id": run.RunID})
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || res.Data != nil {
			t.Fatalf("foreign project could read workflow run: %v", err)
		}
		res, err = call(beta, get, map[string]any{"run_id": run.RunID})
		if err != nil || res.Data.(map[string]any)["run"].(database.WorkflowRun).RunID != run.RunID {
			t.Fatalf("original run could not be retrieved: %v", err)
		}
	})
}
