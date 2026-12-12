package cortex_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"brain/internal/cortex"
	"brain/internal/execution"
)

func TestNestedPlacementCannotDiscardAncestryOrOutliveParent(t *testing.T) {
	f := setup(t, 4, 4, 4, 2)
	childStarted := make(chan struct{})
	childDone := make(chan error, 1)
	register(t, f, "a", 1, executorFunc(func(_ context.Context, parent execution.Request) (execution.Result, error) {
		// Use a detached context to prove that the scheduler itself fences
		// child lifetime, independently of inherited context cancellation.
		bound := execution.WithParent(context.Background(), parent)
		child := f.request("child", parent.ProjectID)
		child.ParentID, child.TraceID, child.Deadline = parent.ID, parent.TraceID, parent.Deadline
		for _, parentID := range []string{"", "other-parent"} {
			wrong := child
			wrong.ParentID = parentID
			if _, err := f.scheduler.Execute(bound, wrong); !errors.Is(err, execution.ErrInvalidRequest) {
				t.Errorf("bound ancestry discarded or substituted: %q, %v", parentID, err)
			}
		}
		if view := f.scheduler.Snapshot(); view.Running != 1 || view.Queued != 0 || view.Executions.Assigned != 1 {
			t.Error("invalid ancestry changed placement", view)
		}
		go func() {
			_, err := f.scheduler.Execute(bound, child)
			childDone <- err
		}()
		select {
		case <-childStarted:
		case err := <-childDone:
			return execution.Result{}, err
		case <-time.After(3 * time.Second):
			return execution.Result{}, errors.New("child did not start")
		}
		return result(parent, "a"), nil
	}), runtime)
	register(t, f, "b", 1, executorFunc(func(ctx context.Context, child execution.Request) (execution.Result, error) {
		if child.ParentID != "root" || child.TraceID != "root" {
			return execution.Result{}, errors.New("incorrect child ancestry")
		}
		close(childStarted)
		select {
		case <-ctx.Done():
			// Even a successful runtime reply after cancellation is fenced.
			return result(child, "b"), nil
		case <-time.After(3 * time.Second):
			return execution.Result{}, errors.New("child outlived parent")
		}
	}), runtime)
	if _, err := f.scheduler.Execute(context.Background(), f.request("root", "alpha")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-childDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("detached child not canceled: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("detached child did not terminate")
	}
	view := f.scheduler.Snapshot()
	if view.Running != 0 || view.Queued != 0 || view.Executions != (cortex.ExecutionTotals{Assigned: 2, Succeeded: 1, Cancelled: 1}) {
		t.Fatal("parent/child accounting not fenced", view)
	}
}
