package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func TestChangeDeliveryAdmission(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.DeliveryPrincipal)
	operator := project.WithCaller(context.Background(), "alpha", "operator:integration")
	const token = "00000000-0000-4000-8000-000000000001"
	allow := func() error {
		t.Fatal("invalid request reached authorization")
		return nil
	}
	delivered := database.DeliveryOutcome{Status: "delivered"}
	for _, tc := range []struct {
		limit int
		lease time.Duration
	}{
		{0, time.Minute},
		{101, time.Minute},
		{1, time.Second - time.Nanosecond},
		{1, 5*time.Minute + time.Nanosecond},
	} {
		if claims, err := store.ClaimChanges(ctx, tc.limit, tc.lease, allow); claims != nil || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid claim admitted: %v %v", claims, err)
		}
	}
	if claims, err := store.ClaimChanges(ctx, 1, time.Minute, nil); claims != nil || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("unguarded claim admitted: %v %v", claims, err)
	}
	for _, tc := range []struct {
		sequence int64
		token    string
		lease    time.Duration
	}{
		{0, token, time.Minute},
		{1, "invalid", time.Minute},
		{1, token, time.Second - time.Nanosecond},
		{1, token, 5*time.Minute + time.Nanosecond},
	} {
		if until, err := store.RenewChangeLease(ctx, tc.sequence, tc.token, tc.lease, allow); !until.IsZero() || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid renewal admitted: %v %v", until, err)
		}
	}
	if until, err := store.RenewChangeLease(ctx, 1, token, time.Minute, nil); !until.IsZero() || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("unguarded renewal admitted: %v %v", until, err)
	}
	if err := store.FinishChange(operator, 1, token, delivered, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator completed delivery: %v", err)
	}
	if err := store.FinishChange(ctx, 0, token, delivered, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("invalid sequence admitted: %v", err)
	}
	if err := store.FinishChange(ctx, 1, "invalid", delivered, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("invalid token admitted: %v", err)
	}
	if err := store.FinishChange(ctx, 1, token, database.DeliveryOutcome{Status: "dead", Code: "raw driver error"}, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("unbounded failure code admitted: %v", err)
	}
	if err := store.FinishChange(ctx, 1, token, delivered, nil); !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("unguarded completion admitted: %v", err)
	}
	if count, err := store.PurgeDelivered(operator, 7, 1, allow); count != 0 || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator purged delivery: %d %v", count, err)
	}
	for _, tc := range [][2]int{{6, 1}, {366, 1}, {7, 0}, {7, 1001}} {
		if count, err := store.PurgeDelivered(ctx, tc[0], tc[1], allow); count != 0 || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid retention admitted: %d %v", count, err)
		}
	}
	if count, err := store.PurgeDelivered(ctx, 7, 1, nil); count != 0 || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("unguarded retention admitted: %d %v", count, err)
	}
}
