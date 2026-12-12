package cortex_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"brain/internal/cortex"
	"brain/internal/execution"
)

type blockedParentHistory struct {
	started chan context.Context
	release chan struct{}
}

func (*blockedParentHistory) LoadRecentExecutions(context.Context, int) ([]cortex.ExecutionTrace, error) {
	return nil, nil
}

func (s *blockedParentHistory) AppendExecutionTrace(ctx context.Context, trace cortex.ExecutionTrace, _ int) error {
	if trace.TraceID != "original-parent" || trace.ExecutionID != "root" {
		return nil
	}
	s.started <- ctx
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestNestedResultFencedAcrossParentIDReuseDuringHistoryWrite(t *testing.T) {
	f := setup(t, 0, 0, 4, 2)
	history := &blockedParentHistory{started: make(chan context.Context, 1), release: make(chan struct{})}
	if err := f.scheduler.BindExecutionHistory(context.Background(), history); err != nil {
		t.Fatal(err)
	}
	childStarted := make(chan struct{})
	replacementStarted := make(chan struct{})
	childRelease, replacementRelease := make(chan struct{}), make(chan struct{})
	var childOnce, replacementOnce, historyOnce sync.Once
	releaseChild := func() { childOnce.Do(func() { close(childRelease) }) }
	releaseReplacement := func() { replacementOnce.Do(func() { close(replacementRelease) }) }
	releaseHistory := func() { historyOnce.Do(func() { close(history.release) }) }
	defer releaseChild()
	defer releaseReplacement()
	defer releaseHistory()
	type completion struct {
		result execution.Result
		err    error
	}
	childDone := make(chan completion, 1)
	register(t, f, "a", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		if req.ProjectID == "beta" {
			close(replacementStarted)
			<-replacementRelease
			return result(req, "a"), nil
		}
		child := f.request("child", req.ProjectID)
		child.ParentID, child.TraceID, child.Deadline = req.ID, req.TraceID, req.Deadline
		bound := execution.WithParent(context.Background(), req)
		go func() {
			v, err := f.scheduler.Execute(bound, child)
			childDone <- completion{v, err}
		}()
		select {
		case <-childStarted:
			return result(req, "a"), nil
		case <-time.After(time.Second):
			return execution.Result{}, errors.New("child did not start")
		}
	}), runtime)
	register(t, f, "b", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		close(childStarted)
		// Simulate a runtime that returns success despite cancellation.
		<-childRelease
		return result(req, "b"), nil
	}), runtime)
	submit := func(req execution.Request) <-chan completion {
		done := make(chan completion, 1)
		go func() {
			v, err := f.scheduler.Execute(context.Background(), req)
			done <- completion{v, err}
		}()
		return done
	}
	parent := f.request("root", "alpha")
	parent.TraceID = "original-parent"
	originalDone := submit(parent)
	var historyCtx context.Context
	select {
	case historyCtx = <-history.started:
	case <-time.After(time.Second):
		t.Fatal("original parent did not reach history persistence")
	}
	// The original parent has released its slot, but persistence has not
	// returned. A new assignment with the same ID is not the child's parent.
	replacement := f.request(parent.ID, "beta")
	replacement.TraceID = "replacement-parent"
	replacementDone := submit(replacement)
	select {
	case <-replacementStarted:
	case <-time.After(time.Second):
		t.Fatal("replacement parent did not start")
	}
	releaseChild()
	select {
	case got := <-childDone:
		if historyCtx.Err() != nil {
			t.Fatal("history write timed out before testing the fence")
		}
		if !errors.Is(got.err, context.Canceled) || got.result.ID != "" || len(got.result.Output) != 0 {
			t.Fatalf("old child escaped its parent fence: %+v, %v", got.result, got.err)
		}
	case <-time.After(time.Second):
		t.Fatal("child did not complete while history was blocked")
	}
	releaseReplacement()
	releaseHistory()
	for _, done := range []<-chan completion{originalDone, replacementDone} {
		select {
		case got := <-done:
			if got.err != nil || got.result.Status != execution.Succeeded {
				t.Fatalf("parent unexpectedly failed: %+v, %v", got.result, got.err)
			}
		case <-time.After(time.Second):
			t.Fatal("parent did not complete")
		}
	}
	view := f.scheduler.Snapshot()
	if view.Running != 0 || view.Queued != 0 || view.Executions != (cortex.ExecutionTotals{Assigned: 3, Succeeded: 2, Cancelled: 1}) || view.HistoryDegraded {
		t.Fatalf("incorrect terminal accounting: %+v", view)
	}
}
