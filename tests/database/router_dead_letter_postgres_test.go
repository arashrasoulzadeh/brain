package database_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterDeadLetterJobs(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("dead_letter_router", func(t *testing.T) {
		const listOp = "project.functions.jobs.dead-letter.list"
		const requeueOp = "project.functions.jobs.dead-letter.requeue"
		list := func(pid string, input any, want int) []database.FunctionJob {
			t.Helper()
			res, err := call(pid, listOp, input)
			if err != nil {
				t.Fatal(err)
			}
			rows, ok := res.Data.(map[string]any)["jobs"].([]database.FunctionJob)
			if !ok || rows == nil || len(rows) != want {
				t.Fatalf("dead-letter inventory: got %d jobs, want %d non-null jobs", len(rows), want)
			}
			return rows
		}
		list(beta, map[string]any{}, 0)
		list(beta, map[string]any{"limit": 1}, 0)
		for _, limit := range []int{-1, 101} {
			_, err := call(beta, listOp, map[string]any{"limit": limit})
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" {
				t.Fatalf("invalid page size %d was accepted: %v", limit, err)
			}
		}

		caller := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
		allow := func() error { return nil }
		id, err := store.EnqueueFunctionJob(caller, database.FunctionJob{
			IdempotencyKey: "router-dead-letter", TriggerKind: "workflow", TriggerID: "router-fixture",
			FunctionName: "router_fixture", PublishedVersion: 1,
		}, allow)
		if err != nil {
			t.Fatal(err)
		}
		claimed, err := store.ClaimFunctionJobs(caller, 1, 30*time.Second, allow)
		if err != nil || len(claimed) != 1 || claimed[0].JobID != id {
			t.Fatalf("claim fixture job: %v", err)
		}
		if err := store.FinishFunctionJob(caller, id, claimed[0].LeaseToken, database.DeliveryOutcome{Status: "dead", Code: "consumer_error"}, allow); err != nil {
			t.Fatal(err)
		}
		if rows := list(beta, map[string]any{}, 1); rows[0].JobID != id || rows[0].State != "dead" {
			t.Fatal("dead-letter fixture missing")
		}
		list(alpha, map[string]any{}, 0)
		input := map[string]any{"job_id": id}
		_, err = call(alpha, requeueOp, input)
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || typed.Code != "conflict" {
			t.Fatalf("foreign project requeue was not denied: %v", err)
		}
		res, err := call(beta, requeueOp, input)
		if err != nil || res.Data.(map[string]any)["requeued"] != true {
			t.Fatalf("requeue failed: %v", err)
		}
		list(beta, map[string]any{}, 0)
		_, err = call(beta, requeueOp, input)
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || typed.Code != "conflict" {
			t.Fatalf("duplicate requeue was not denied: %v", err)
		}
		claimed, err = store.ClaimFunctionJobs(caller, 1, 30*time.Second, allow)
		if err != nil || len(claimed) != 1 || claimed[0].JobID != id || claimed[0].Attempts != 1 {
			t.Fatalf("requeued job was not claimable with reset attempts: %v", err)
		}
		if err := store.FinishFunctionJob(caller, id, claimed[0].LeaseToken, database.DeliveryOutcome{Status: "delivered"}, allow); err != nil {
			t.Fatal(err)
		}
	})
}
