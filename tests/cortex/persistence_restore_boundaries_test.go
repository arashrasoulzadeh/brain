package cortex_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"brain/internal/cortex"
	"brain/internal/execution"
)

type restoreDrainStore struct {
	ids   []string
	err   error
	limit int
}

func (s *restoreDrainStore) LoadOperatorDrains(_ context.Context, limit int) ([]string, error) {
	s.limit = limit
	return s.ids, s.err
}

func (s *restoreDrainStore) SaveOperatorDrain(context.Context, string, bool) error {
	return nil
}

type restoreHistoryStore struct {
	rows  []cortex.ExecutionTrace
	err   error
	limit int
}

func (s *restoreHistoryStore) LoadRecentExecutions(_ context.Context, limit int) ([]cortex.ExecutionTrace, error) {
	s.limit = limit
	return s.rows, s.err
}

func (s *restoreHistoryStore) AppendExecutionTrace(context.Context, cortex.ExecutionTrace, int) error {
	return nil
}

func TestOperatorDrainRestoreRejectsInvalidSnapshotsAtomically(t *testing.T) {
	loadErr := errors.New("drain snapshot unavailable")
	oversized := make([]string, 4097)
	for i := range oversized {
		oversized[i] = fmt.Sprintf("worker-%d", i)
	}
	for _, tc := range []struct {
		name  string
		store *restoreDrainStore
		want  error
	}{
		{"load failure", &restoreDrainStore{ids: []string{"worker"}, err: loadErr}, loadErr},
		{"oversized snapshot", &restoreDrainStore{ids: oversized}, cortex.ErrInvalidConfig},
		{"duplicate identity", &restoreDrainStore{ids: []string{"worker", "worker"}}, cortex.ErrInvalidNeuron},
		{"blank identity", &restoreDrainStore{ids: []string{"worker", " "}}, cortex.ErrInvalidNeuron},
		{"oversized identity", &restoreDrainStore{ids: []string{"worker", strings.Repeat("x", 1025)}}, cortex.ErrInvalidNeuron},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t, 0, 0, 2, 1)
			register(t, f, "worker", 1, fast("worker"), runtime)
			ctx := context.Background()
			if err := f.scheduler.BindOperatorDrainStore(ctx, nil); !errors.Is(err, cortex.ErrInvalidConfig) {
				t.Fatalf("nil drain store: %v", err)
			}
			if err := f.scheduler.BindOperatorDrainStore(ctx, tc.store); !errors.Is(err, tc.want) || tc.store.limit != 4097 {
				t.Fatalf("restore error=%v load limit=%d", err, tc.store.limit)
			}
			if view := f.scheduler.Snapshot(); len(view.OperatorPaused) != 0 || view.Neurons[0].OperatorDraining || !f.scheduler.HasRuntime(runtime) {
				t.Fatal("rejected snapshot changed placement", view)
			}
			// Failed binding must not prevent a subsequent correct restore.
			valid := &restoreDrainStore{ids: []string{"worker"}}
			if err := f.scheduler.BindOperatorDrainStore(ctx, valid); err != nil {
				t.Fatal(err)
			}
			if !f.scheduler.OperatorPaused("worker") || f.scheduler.HasRuntime(runtime) {
				t.Fatal("correct snapshot did not pause worker")
			}
			if _, err := f.scheduler.Execute(ctx, f.request("paused", "alpha")); !errors.Is(err, execution.ErrUnavailable) {
				t.Fatalf("paused worker admitted execution: %v", err)
			}
		})
	}
}

func TestExecutionHistoryRestoreRejectsInvalidSnapshotsAtomically(t *testing.T) {
	loadErr := errors.New("history snapshot unavailable")
	rows := make([]cortex.ExecutionTrace, 129)
	for i := range rows {
		rows[i] = cortex.ExecutionTrace{ExecutionID: fmt.Sprintf("previous-%d", i), NeuronID: "worker", Outcome: "succeeded"}
	}
	for _, tc := range []struct {
		name  string
		store *restoreHistoryStore
		want  error
	}{
		{"load failure", &restoreHistoryStore{rows: rows[:1], err: loadErr}, loadErr},
		{"oversized snapshot", &restoreHistoryStore{rows: rows}, cortex.ErrInvalidConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t, 0, 0, 2, 1)
			ctx := context.Background()
			if err := f.scheduler.BindExecutionHistory(ctx, nil); !errors.Is(err, cortex.ErrInvalidConfig) {
				t.Fatalf("nil history store: %v", err)
			}
			if err := f.scheduler.BindExecutionHistory(ctx, tc.store); !errors.Is(err, tc.want) || tc.store.limit != 128 {
				t.Fatalf("restore error=%v load limit=%d", err, tc.store.limit)
			}
			if view := f.scheduler.Snapshot(); view.HistoryPersistent || view.HistoryDegraded || len(view.Recent) != 0 || view.Executions != (cortex.ExecutionTotals{}) {
				t.Fatal("rejected snapshot changed history", view)
			}
			valid := &restoreHistoryStore{rows: rows[:128]}
			if err := f.scheduler.BindExecutionHistory(ctx, valid); err != nil {
				t.Fatal(err)
			}
			view := f.scheduler.Snapshot()
			if !view.HistoryPersistent || view.HistoryDegraded || len(view.Recent) != 128 || view.Executions != (cortex.ExecutionTotals{}) {
				t.Fatal("valid snapshot not restored", view)
			}
			for i, row := range view.Recent {
				if row != rows[i] {
					t.Fatalf("restored history order changed at %d", i)
				}
			}
			register(t, f, "worker", 1, fast("worker"), runtime)
			if _, err := f.scheduler.Execute(ctx, f.request("new", "alpha")); err != nil {
				t.Fatal(err)
			}
			view = f.scheduler.Snapshot()
			if len(view.Recent) != 128 || view.Recent[0].ExecutionID != "new" || view.Recent[127] != rows[126] || view.Executions.Assigned != 1 || view.Executions.Succeeded != 1 {
				t.Fatal("restored history did not retain bounded order", view)
			}
		})
	}
}
