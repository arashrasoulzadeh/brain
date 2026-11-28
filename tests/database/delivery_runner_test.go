package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

type deliveryStore struct {
	events   []database.ChangeLease
	outcomes []database.DeliveryOutcome
	fail     error
	claims   int
}

func (s *deliveryStore) ClaimChanges(_ context.Context, _ int, _ time.Duration, guard func() error) ([]database.ChangeLease, error) {
	s.claims++
	return s.events, guard()
}
func (s *deliveryStore) FinishChange(_ context.Context, _ int64, _ string, outcome database.DeliveryOutcome, guard func() error) error {
	if err := guard(); err != nil {
		return err
	}
	if s.fail != nil {
		return s.fail
	}
	s.outcomes = append(s.outcomes, outcome)
	return nil
}
func deliveryEvent() database.ChangeLease {
	return database.ChangeLease{Sequence: 1, Table: "widgets", Operation: "INSERT", RecordID: "00000000-0000-4000-8000-000000000001", RecordVersion: 1, OccurredAt: time.Now(), LeaseUntil: time.Now().Add(time.Minute), Token: "00000000-0000-4000-8000-000000000002"}
}
func TestStableChangeID(t *testing.T) {
	e := deliveryEvent()
	a, err := database.StableChangeID("alpha", e)
	if err != nil {
		t.Fatal(err)
	}
	e.Attempt++
	e.Token = "another"
	e.LeaseUntil = e.LeaseUntil.Add(time.Minute)
	b, _ := database.StableChangeID("alpha", e)
	c, _ := database.StableChangeID("beta", e)
	if a != b || a == c {
		t.Fatal("identity is not stable and project scoped")
	}
	e.OccurredAt = e.OccurredAt.Add(time.Second)
	d, _ := database.StableChangeID("alpha", e)
	if a == d {
		t.Fatal("identity collision after sequence reuse")
	}
}
func TestDrainChangeBatch(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	s := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}}
	allow := func() error { return nil }
	n, err := database.DrainChangeBatch(ctx, s, 1, time.Minute, allow, func(_ context.Context, e database.DeliveryEvent) database.DeliveryOutcome {
		if e.ProjectID != "alpha" || e.ID == "" {
			t.Fatal("invalid envelope")
		}
		return database.DeliveryOutcome{Status: "unexpected"}
	})
	if err != nil || n != 1 || s.outcomes[0].Status != "retry" {
		t.Fatalf("unexpected result %d %v %+v", n, err, s.outcomes)
	}
	s.fail = database.ErrDeliveryLease
	n, err = database.DrainChangeBatch(ctx, s, 1, time.Minute, allow, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		return database.DeliveryOutcome{Status: "delivered"}
	})
	if n != 0 || err != nil {
		t.Fatalf("stale lease must not acknowledge: %d %v", n, err)
	}
}
func TestDrainChangeBatchRevocation(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	s := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}}
	denied := errors.New("revoked")
	revoked := false
	allow := func() error {
		if revoked {
			return denied
		}
		return nil
	}
	n, err := database.DrainChangeBatch(ctx, s, 1, time.Minute, allow, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		revoked = true
		return database.DeliveryOutcome{Status: "delivered"}
	})
	if n != 0 || !errors.Is(err, denied) || len(s.outcomes) != 0 {
		t.Fatal("revoked delivery acknowledged")
	}
	_, err = database.DrainChangeBatch(context.Background(), s, 1, time.Minute, allow, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		t.Fatal("unauthorized consumer")
		return database.DeliveryOutcome{}
	})
	if !errors.Is(err, database.ErrScopeRequired) || s.claims != 1 {
		t.Fatal("untrusted claim admitted")
	}
}
