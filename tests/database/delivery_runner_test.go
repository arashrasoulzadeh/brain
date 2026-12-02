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
	claimErr error
	renewed  []int64
	renew    func(int64, string, time.Duration) (time.Time, error)
}

func (s *deliveryStore) ClaimChanges(_ context.Context, _ int, _ time.Duration, guard func() error) ([]database.ChangeLease, error) {
	s.claims++
	if s.claimErr != nil {
		return nil, s.claimErr
	}
	return s.events, guard()
}
func (s *deliveryStore) RenewChangeLease(_ context.Context, sequence int64, token string, lease time.Duration, guard func() error) (time.Time, error) {
	if err := guard(); err != nil {
		return time.Time{}, err
	}
	s.renewed = append(s.renewed, sequence)
	if s.renew != nil {
		return s.renew(sequence, token, lease)
	}
	return time.Now().Add(lease), nil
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

func TestDrainChangeBatchRenewsBeforeDispatch(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	first, second := deliveryEvent(), deliveryEvent()
	second.Sequence = 2
	// A database timestamp may appear expired to a fast host clock.
	second.LeaseUntil = time.Now().Add(-time.Hour)
	databaseUntil := time.Now().Add(-time.Minute)
	s := &deliveryStore{events: []database.ChangeLease{first, second}}
	s.renew = func(sequence int64, token string, lease time.Duration) (time.Time, error) {
		if token != first.Token || lease != time.Minute {
			t.Fatal("renewal changed claim identity or duration")
		}
		if sequence == first.Sequence {
			return time.Time{}, database.ErrDeliveryLease
		}
		return databaseUntil, nil
	}
	calls := 0
	n, err := database.DrainChangeBatch(ctx, s, 2, time.Minute, func() error { return nil }, func(ctx context.Context, event database.DeliveryEvent) database.DeliveryOutcome {
		calls++
		if event.Lease.Sequence != second.Sequence || !event.Lease.LeaseUntil.Equal(databaseUntil) || len(s.renewed) != 2 {
			t.Fatal("unrenewed or replaced claim dispatched")
		}
		deadline, ok := ctx.Deadline()
		if !ok || ctx.Err() != nil || time.Until(deadline) <= 0 || time.Until(deadline) > time.Minute {
			t.Fatal("consumer did not receive a bounded host-local deadline")
		}
		return database.DeliveryOutcome{Status: "delivered"}
	})
	if err != nil || n != 1 || calls != 1 || len(s.outcomes) != 1 {
		t.Fatalf("unexpected dispatch result: %d %d %v", n, calls, err)
	}
}

func TestDrainChangeBatchRenewalFailureStopsDispatch(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	failure := errors.New("renewal unavailable")
	s := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}, renew: func(int64, string, time.Duration) (time.Time, error) {
		return time.Time{}, failure
	}}
	n, err := database.DrainChangeBatch(ctx, s, 1, time.Minute, func() error { return nil }, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		t.Fatal("consumer executed without a renewed lease")
		return database.DeliveryOutcome{}
	})
	if n != 0 || !errors.Is(err, failure) || len(s.outcomes) != 0 {
		t.Fatalf("renewal failure was not propagated: %d %v", n, err)
	}
}

func TestStableChangeIDRejectsInvalidIdentity(t *testing.T) {
	if id, err := database.StableChangeID("", deliveryEvent()); id != "" || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("invalid project identity: %q %v", id, err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*database.ChangeLease)
	}{
		{"sequence", func(e *database.ChangeLease) { e.Sequence = 0 }},
		{"version", func(e *database.ChangeLease) { e.RecordVersion = 0 }},
		{"record ID", func(e *database.ChangeLease) { e.RecordID = "bad" }},
		{"table", func(e *database.ChangeLease) { e.Table = "bad.table" }},
		{"missing time", func(e *database.ChangeLease) { e.OccurredAt = time.Time{} }},
		{"operation", func(e *database.ChangeLease) { e.Operation = "TRUNCATE" }},
		{"unencodable time", func(e *database.ChangeLease) { e.OccurredAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := deliveryEvent()
			tc.mutate(&event)
			if id, err := database.StableChangeID("alpha", event); id != "" || !errors.Is(err, database.ErrQuery) {
				t.Fatalf("invalid stable identity: %q %v", id, err)
			}
		})
	}
}

func TestDrainChangeBatchAdmission(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	store := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}}
	allow := func() error { return nil }
	reject := func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		t.Fatal("invalid batch reached consumer")
		return database.DeliveryOutcome{}
	}
	for _, tc := range []struct {
		limit int
		lease time.Duration
	}{
		{0, time.Minute},
		{101, time.Minute},
		{1, time.Second - time.Nanosecond},
		{1, 5*time.Minute + time.Nanosecond},
	} {
		if n, err := database.DrainChangeBatch(ctx, store, tc.limit, tc.lease, allow, reject); n != 0 || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid batch accepted: %d %v", n, err)
		}
	}
	if n, err := database.DrainChangeBatch(ctx, nil, 1, time.Minute, allow, reject); n != 0 || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing store accepted: %d %v", n, err)
	}
	if n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, allow, nil); n != 0 || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing consumer accepted: %d %v", n, err)
	}
	if n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, nil, reject); n != 0 || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("missing authorization accepted: %d %v", n, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if n, err := database.DrainChangeBatch(cancelled, store, 1, time.Minute, allow, reject); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled claim accepted: %d %v", n, err)
	}
	denied := errors.New("delivery denied")
	if n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, func() error { return denied }, reject); n != 0 || !errors.Is(err, denied) {
		t.Fatalf("denied claim accepted: %d %v", n, err)
	}
	if store.claims != 0 {
		t.Fatalf("invalid requests reached storage: %d", store.claims)
	}
	store.claimErr = errors.New("claim unavailable")
	if n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, allow, reject); n != 0 || !errors.Is(err, store.claimErr) {
		t.Fatalf("claim failure swallowed: %d %v", n, err)
	}
	store.claimErr = nil
	store.events = append(store.events, deliveryEvent())
	if n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, allow, reject); n != 0 || !errors.Is(err, database.ErrQuery) {
		t.Fatalf("oversized returned batch accepted: %d %v", n, err)
	}
	if len(store.renewed) != 0 || len(store.outcomes) != 0 {
		t.Fatal("rejected claim was renewed or acknowledged")
	}
}

func TestDrainChangeBatchRejectsMalformedEvent(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	event := deliveryEvent()
	event.Operation = "unknown"
	store := &deliveryStore{events: []database.ChangeLease{event}}
	n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, func() error { return nil }, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		t.Fatal("malformed event reached consumer")
		return database.DeliveryOutcome{}
	})
	if err != nil || n != 1 || len(store.outcomes) != 1 || store.outcomes[0] != (database.DeliveryOutcome{Status: "dead", Code: "invalid"}) {
		t.Fatalf("invalid event not dead-lettered: %d %v %+v", n, err, store.outcomes)
	}
}

func TestDrainChangeBatchRevocationBeforeDispatch(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	denied := errors.New("delivery revoked")
	for _, tc := range []struct {
		name     string
		rejectAt int
		renewals int
	}{
		{"after claim", 3, 0},
		{"after renewal", 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}}
			checks := 0
			n, err := database.DrainChangeBatch(ctx, store, 1, time.Minute, func() error {
				checks++
				if checks == tc.rejectAt {
					return denied
				}
				return nil
			}, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
				t.Fatal("revoked delivery reached consumer")
				return database.DeliveryOutcome{}
			})
			if n != 0 || !errors.Is(err, denied) || checks != tc.rejectAt || len(store.renewed) != tc.renewals || len(store.outcomes) != 0 {
				t.Fatalf("revocation escaped: %d %v checks=%d renewals=%d", n, err, checks, len(store.renewed))
			}
		})
	}
}

func TestDrainChangeBatchStopsOnAcknowledgementFailure(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	first, second := deliveryEvent(), deliveryEvent()
	second.Sequence = 2
	failure := errors.New("acknowledgement unavailable")
	store := &deliveryStore{events: []database.ChangeLease{first, second}, fail: failure}
	calls := 0
	n, err := database.DrainChangeBatch(ctx, store, 2, time.Minute, func() error { return nil }, func(_ context.Context, event database.DeliveryEvent) database.DeliveryOutcome {
		calls++
		if event.Lease.Sequence != first.Sequence {
			t.Fatal("dispatch continued after acknowledgement failed")
		}
		return database.DeliveryOutcome{Status: "delivered"}
	})
	if n != 0 || !errors.Is(err, failure) || calls != 1 || len(store.renewed) != 1 || len(store.outcomes) != 0 {
		t.Fatalf("acknowledgement failure swallowed: %d %v calls=%d", n, err, calls)
	}
}

func TestDrainChangeBatchDoesNotDispatchAfterRenewalBudget(t *testing.T) {
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	store := &deliveryStore{events: []database.ChangeLease{deliveryEvent()}}
	store.renew = func(_ int64, _ string, lease time.Duration) (time.Time, error) {
		// The host's conservative budget starts before renewal. A slow
		// response must not authorize dispatch using a fresh local budget.
		time.Sleep(lease)
		return time.Now().Add(lease), nil
	}
	n, err := database.DrainChangeBatch(ctx, store, 1, time.Second, func() error { return nil }, func(context.Context, database.DeliveryEvent) database.DeliveryOutcome {
		t.Fatal("expired local budget reached consumer")
		return database.DeliveryOutcome{}
	})
	if n != 0 || err != nil || len(store.renewed) != 1 || len(store.outcomes) != 0 {
		t.Fatalf("expired renewal budget acknowledged: %d %v", n, err)
	}
}
