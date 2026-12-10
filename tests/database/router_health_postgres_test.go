package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterDatabaseHealth(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("database_health_router", func(t *testing.T) {
		trigger := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
		watch := project.WithCaller(ctx, beta, database.WatchStorePrincipal)
		allow := func() error { return nil }
		const operation = "project.database.health"
		read := func(pid string) database.DatabaseHealthSnapshot {
			t.Helper()
			res, err := call(pid, operation, map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			return res.Data.(database.DatabaseHealthSnapshot)
		}
		before := read(beta)
		if !before.Connected || before.TableCount < 1 || before.PendingJobs != 0 || before.DeadLetterJobs != 0 || before.PendingApprovals != 0 {
			t.Fatalf("unexpected baseline health: %+v", before)
		}
		job := database.FunctionJob{
			IdempotencyKey: "router-health-dead", TriggerKind: "workflow", TriggerID: "router-health",
			FunctionName: "router_fixture", PublishedVersion: 1,
		}
		dead, err := store.EnqueueFunctionJob(trigger, job, allow)
		if err != nil {
			t.Fatal(err)
		}
		claimed, err := store.ClaimFunctionJobs(trigger, 1, 30*time.Second, allow)
		if err != nil || len(claimed) != 1 || claimed[0].JobID != dead {
			t.Fatalf("claim health fixture: %v", err)
		}
		if err := store.FinishFunctionJob(trigger, dead, claimed[0].LeaseToken, database.DeliveryOutcome{Status: "dead", Code: "consumer_error"}, allow); err != nil {
			t.Fatal(err)
		}
		job.IdempotencyKey = "router-health-pending"
		if _, err := store.EnqueueFunctionJob(trigger, job, allow); err != nil {
			t.Fatal(err)
		}
		run, err := store.StartWorkflowRun(trigger, "router_workflow", 1, "operator:other", "router-health-approval", nil, allow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.RequestWorkflowApproval(trigger, run.RunID, 0, "review", allow); err != nil {
			t.Fatal(err)
		}
		snap := read(beta)
		if snap.TableCount != before.TableCount || snap.PendingJobs != 1 || snap.DeadLetterJobs != 1 || snap.PendingApprovals != 1 {
			t.Fatalf("health missed real durable records: %+v", snap)
		}
		other := read(alpha)
		if other.PendingJobs != 0 || other.DeadLetterJobs != 0 || other.PendingApprovals != 0 {
			t.Fatal("foreign project health exposed job or approval counts")
		}
		denied := errors.New("fixture guard denied")
		for _, failAt := range []int{1, 2, 3} {
			checks := 0
			guard := func() error {
				checks++
				if checks == failAt {
					return denied
				}
				return nil
			}
			got, err := store.DatabaseHealth(watch, guard)
			if !errors.Is(err, denied) || got != (database.DatabaseHealthSnapshot{}) {
				t.Fatalf("health leaked partial snapshot after denial at %d: %v", failAt, err)
			}
		}
		if got, err := store.DatabaseHealth(project.WithCaller(ctx, beta, "public"), allow); !errors.Is(err, database.ErrScopeRequired) || got != (database.DatabaseHealthSnapshot{}) {
			t.Fatalf("public caller accessed host health: %v", err)
		}
	})
}
