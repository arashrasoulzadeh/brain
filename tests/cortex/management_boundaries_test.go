package cortex_test

import (
	"context"
	"errors"
	"testing"

	"brain/internal/cortex"
	"brain/internal/execution"
)

type drainWrite struct {
	id       string
	draining bool
}

type recordingDrainStore struct {
	writes []drainWrite
}

func (*recordingDrainStore) LoadOperatorDrains(context.Context, int) ([]string, error) {
	return nil, nil
}

func (s *recordingDrainStore) SaveOperatorDrain(_ context.Context, id string, draining bool) error {
	s.writes = append(s.writes, drainWrite{id, draining})
	return nil
}

func TestOperatorDrainRejectsInvalidCanceledAndOverCapacityChanges(t *testing.T) {
	f := setup(t, 0, 0, 2, 1)
	store := &recordingDrainStore{}
	ctx := context.Background()
	if err := f.scheduler.BindOperatorDrainStore(ctx, store); err != nil {
		t.Fatal(err)
	}
	register(t, f, "worker", 1, fast("worker"), runtime)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := f.scheduler.SetOperatorDrainContext(ctx, " ", true); !errors.Is(err, cortex.ErrInvalidNeuron) {
		t.Fatalf("blank identity admitted: %v", err)
	}
	if err := f.scheduler.SetOperatorDrainContext(canceled, "worker", true); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pause admitted: %v", err)
	}
	if len(store.writes) != 0 || f.scheduler.OperatorPaused("worker") || !f.scheduler.HasRuntime(runtime) {
		t.Fatal("rejected pause changed placement or persistence")
	}
	if err := f.scheduler.SetOperatorDrainContext(ctx, "offline", true); err != nil {
		t.Fatal(err)
	}
	if err := f.scheduler.SetOperatorDrainContext(ctx, "offline", true); err != nil {
		t.Fatal("idempotent pause failed at capacity", err)
	}
	if err := f.scheduler.SetOperatorDrainContext(ctx, "worker", true); !errors.Is(err, execution.ErrUnavailable) {
		t.Fatalf("pause budget exceeded: %v", err)
	}
	if len(store.writes) != 1 || store.writes[0] != (drainWrite{"offline", true}) || f.scheduler.OperatorPaused("worker") || !f.scheduler.HasRuntime(runtime) {
		t.Fatal("over-capacity pause changed placement or persistence")
	}
	if err := f.scheduler.WaitNeuronIdle(canceled, "offline"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled idle wait succeeded: %v", err)
	}
	if err := f.scheduler.WaitNeuronIdle(ctx, "worker"); !errors.Is(err, cortex.ErrInvalidNeuron) {
		t.Fatalf("idle wait allowed without operator pause: %v", err)
	}
	if err := f.scheduler.WaitNeuronIdle(ctx, "offline"); err != nil {
		t.Fatal("paused offline identity is not idle", err)
	}
	if err := f.scheduler.SetOperatorDrainContext(canceled, "offline", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled resume admitted: %v", err)
	}
	if len(store.writes) != 1 || !f.scheduler.OperatorPaused("offline") {
		t.Fatal("canceled resume cleared persisted pause")
	}
	if err := f.scheduler.SetOperatorDrainContext(ctx, "offline", false); err != nil {
		t.Fatal(err)
	}
	if err := f.scheduler.SetOperatorDrainContext(ctx, "worker", true); err != nil {
		t.Fatal("clearing pause did not release capacity", err)
	}
	if len(store.writes) != 3 || store.writes[1] != (drainWrite{"offline", false}) || store.writes[2] != (drainWrite{"worker", true}) || f.scheduler.OperatorPaused("offline") || !f.scheduler.OperatorPaused("worker") || f.scheduler.HasRuntime(runtime) {
		t.Fatal("valid replacement pause did not update placement and persistence")
	}
	if _, err := f.scheduler.Execute(ctx, f.request("blocked", "alpha")); !errors.Is(err, execution.ErrUnavailable) {
		t.Fatalf("paused worker accepted work: %v", err)
	}
	if err := f.scheduler.WaitNeuronIdle(ctx, "worker"); err != nil {
		t.Fatal(err)
	}
}
