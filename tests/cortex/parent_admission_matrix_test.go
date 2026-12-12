package cortex_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"brain/internal/cortex"
	"brain/internal/execution"
)

func TestNestedPlacementRejectsMismatchedAndRevokedParentScopes(t *testing.T) {
	f := setup(t, 4, 4, 4, 2)
	parentCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	parent := f.request("parent", "alpha")
	child := f.request("child", parent.ProjectID)
	child.ParentID, child.TraceID, child.Deadline = parent.ID, parent.TraceID, parent.Deadline
	// A detached scope lets each test exercise scheduler admission rather
	// than having an inherited context deadline reject the request first.
	bound := execution.WithParent(context.Background(), parent)
	childCalls := 0
	register(t, f, "a", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		for _, tc := range []struct {
			name   string
			ctx    context.Context
			mutate func(*execution.Request)
		}{
			{"missing scope", context.Background(), func(*execution.Request) {}},
			{"wrong scope", execution.WithParent(context.Background(), f.request(parent.ID, "beta")), func(*execution.Request) {}},
			{"trace", bound, func(r *execution.Request) { r.TraceID = "other-trace" }},
			{"project", bound, func(r *execution.Request) { r.ProjectID, r.Auth.ProjectID = "beta", "beta" }},
			{"original caller", bound, func(r *execution.Request) { r.Auth.OriginalCaller = "user:other" }},
			{"effective caller", bound, func(r *execution.Request) { r.Auth.Caller = "user:other" }},
			{"deadline extension", bound, func(r *execution.Request) { r.Deadline = parent.Deadline.Add(time.Second) }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				wrong := child
				tc.mutate(&wrong)
				if err := wrong.Validate(time.Now()); err != nil {
					t.Fatalf("fixture rejected before ancestry check: %v", err)
				}
				got, err := f.scheduler.Execute(tc.ctx, wrong)
				if !errors.Is(err, execution.ErrInvalidRequest) || got.ID != "" || childCalls != 0 {
					t.Fatalf("invalid child admitted: %+v, %v", got, err)
				}
				if view := f.scheduler.Snapshot(); view.Running != 1 || view.Queued != 0 || view.Executions.Assigned != 1 {
					t.Fatalf("rejected child changed scheduler state: %+v", view)
				}
			})
		}
		if got, err := f.scheduler.Execute(bound, child); err != nil || got.Status != execution.Succeeded || childCalls != 1 {
			t.Fatalf("valid child rejected: %+v, %v", got, err)
		}
		// The parent is still active, but cancellation has revoked its scope.
		cancel()
		if got, err := f.scheduler.Execute(bound, child); !errors.Is(err, execution.ErrInvalidRequest) || got.ID != "" || childCalls != 1 {
			t.Fatalf("canceled parent admitted child: %+v, %v", got, err)
		}
		return result(req, "a"), nil
	}), runtime)
	register(t, f, "b", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		childCalls++
		return result(req, "b"), nil
	}), runtime)
	if _, err := f.scheduler.Execute(parentCtx, parent); !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation not fenced: %v", err)
	}
	if got, err := f.scheduler.Execute(bound, child); !errors.Is(err, execution.ErrInvalidRequest) || got.ID != "" || childCalls != 1 {
		t.Fatalf("completed parent admitted child: %+v, %v", got, err)
	}
	if view := f.scheduler.Snapshot(); view.Running != 0 || view.Queued != 0 || view.Executions != (cortex.ExecutionTotals{Assigned: 2, Succeeded: 1, Cancelled: 1}) {
		t.Fatalf("incorrect terminal accounting: %+v", view)
	}
}
