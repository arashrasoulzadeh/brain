package database_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterWorkflowApprovals(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("workflow_approval_router", func(t *testing.T) {
		caller := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
		allow := func() error { return nil }
		denied := errors.New("fixture authorization revoked")
		deny := func() error { return denied }
		const decide = "project.workflows.approvals.decide"
		const get = "project.workflows.runs.get"
		const list = "project.workflows.approvals.list"
		for _, decision := range []string{"approved", "rejected"} {
			t.Run(decision, func(t *testing.T) {
				run, err := store.StartWorkflowRun(caller, "router_workflow", 1, "operator:other", "approval-"+decision, nil, allow)
				if err != nil {
					t.Fatal(err)
				}
				uncommitted, err := store.RequestWorkflowApproval(caller, run.RunID, 0, "review", deny)
				if !errors.Is(err, denied) || uncommitted.ApprovalID != "" {
					t.Fatalf("denied approval request leaked a result: %v", err)
				}
				approval, err := store.RequestWorkflowApproval(caller, run.RunID, 0, "review", allow)
				if err != nil || approval.Decision != "pending" {
					t.Fatalf("request approval: %v", err)
				}
				retry, err := store.RequestWorkflowApproval(caller, run.RunID, 0, "review", allow)
				if err != nil || retry.ApprovalID != approval.ApprovalID {
					t.Fatalf("pending retry was not idempotent: %v", err)
				}
				hidden, steps, err := store.GetWorkflowRun(caller, run.RunID, deny)
				if !errors.Is(err, denied) || hidden.RunID != "" || steps != nil {
					t.Fatalf("denied read leaked workflow state: %v", err)
				}
				uncommitted, err = store.DecideWorkflowApproval(caller, approval.ApprovalID, "operator:integration", decision, "fixture", deny)
				if !errors.Is(err, denied) || uncommitted.ApprovalID != "" {
					t.Fatalf("denied decision leaked approval data: %v", err)
				}
				res, err := call(beta, list, map[string]any{"pending_only": true})
				if err != nil {
					t.Fatal(err)
				}
				rows := res.Data.(map[string]any)["approvals"].([]database.WorkflowApproval)
				if len(rows) != 1 || rows[0].ApprovalID != approval.ApprovalID || rows[0].Decision != "pending" {
					t.Fatal("denied decision changed pending approval")
				}
				in := map[string]any{"approval_id": approval.ApprovalID, "decision": decision}
				res, err = call(alpha, decide, in)
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || res.Data != nil {
					t.Fatalf("foreign project could decide approval: %v", err)
				}
				res, err = call(beta, decide, in)
				if err != nil {
					t.Fatal(err)
				}
				final := res.Data.(database.WorkflowApproval)
				if final.Decision != decision || final.Approver != "operator:integration" {
					t.Fatal("incorrect durable approval decision")
				}
				retry, err = store.RequestWorkflowApproval(caller, run.RunID, 0, "review", allow)
				if !errors.Is(err, database.ErrApprovalConflict) || retry.ApprovalID != "" {
					t.Fatalf("terminal approval could be reopened: %v", err)
				}
				res, err = call(beta, decide, in)
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || res.Data != nil {
					t.Fatalf("duplicate decision succeeded: %v", err)
				}
				res, err = call(beta, get, map[string]any{"run_id": run.RunID})
				if err != nil {
					t.Fatal(err)
				}
				result := res.Data.(map[string]any)
				got := result["run"].(database.WorkflowRun)
				ledger := result["steps"].([]database.WorkflowStepRecord)
				wantRun, wantStep := "running", "completed"
				if decision == "rejected" {
					wantRun, wantStep = "rejected", "rejected"
				}
				if got.State != wantRun || len(ledger) != 1 || ledger[0].State != wantStep {
					t.Fatalf("approval retry regressed workflow state: %s", got.State)
				}
			})
		}
	})
}
