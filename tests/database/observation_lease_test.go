package database_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func TestObservationLeaseAdmissionRejectsInvalidInputsBeforeStorage(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ObservationQueuePrincipal)
	operator := project.WithCaller(context.Background(), "alpha", "operator:integration")
	guard := func() error {
		t.Fatal("invalid request reached commit authorization")
		return nil
	}
	key := database.ObservationKey{TargetPlugin: "analytics", TargetVersion: "1.0.0", ID: strings.Repeat("a", 64)}
	const token = "00000000-0000-4000-8000-000000000001"
	delivered := database.DeliveryOutcome{Status: "delivered"}
	for _, tc := range []struct {
		name  string
		limit int
		lease time.Duration
	}{
		{"zero limit", 0, time.Minute},
		{"excess limit", 33, time.Minute},
		{"short lease", 1, time.Second - time.Nanosecond},
		{"long lease", 1, 5*time.Minute + time.Nanosecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if result, err := store.ClaimObservations(ctx, tc.limit, tc.lease, guard); result != nil || !errors.Is(err, database.ErrQuery) {
				t.Fatalf("invalid claim accepted: %v %v", result, err)
			}
		})
	}
	if result, err := store.ClaimObservations(ctx, 1, time.Minute, nil); result != nil || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing authorization accepted: %v %v", result, err)
	}
	if result, err := store.ClaimObservations(operator, 1, time.Minute, guard); result != nil || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator claim accepted: %v %v", result, err)
	}
	for _, invalid := range []database.ObservationKey{
		{TargetPlugin: "bad plugin", TargetVersion: "1.0.0", ID: key.ID},
		{TargetPlugin: key.TargetPlugin, TargetVersion: "", ID: key.ID},
		{TargetPlugin: key.TargetPlugin, TargetVersion: strings.Repeat("x", 129), ID: key.ID},
		{TargetPlugin: key.TargetPlugin, TargetVersion: "1\x00.0", ID: key.ID},
		{TargetPlugin: key.TargetPlugin, TargetVersion: "\xff", ID: key.ID},
		{TargetPlugin: key.TargetPlugin, TargetVersion: key.TargetVersion, ID: "bad"},
	} {
		if until, err := store.RenewObservation(ctx, invalid, token, time.Minute, guard); !until.IsZero() || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid lease key admitted: %+v %v %v", invalid, until, err)
		}
		if err := store.FinishObservation(ctx, invalid, token, delivered, true, guard); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid completion key admitted: %+v %v", invalid, err)
		}
	}
	for _, lease := range []time.Duration{time.Second - time.Nanosecond, 5*time.Minute + time.Nanosecond} {
		if until, err := store.RenewObservation(ctx, key, token, lease, guard); !until.IsZero() || !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid renewal interval accepted: %v %v", until, err)
		}
	}
	if until, err := store.RenewObservation(operator, key, token, time.Minute, guard); !until.IsZero() || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator renewal accepted: %v %v", until, err)
	}
	if until, err := store.RenewObservation(ctx, key, token, time.Minute, nil); !until.IsZero() || !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing renewal authorization accepted: %v %v", until, err)
	}
	if err := store.FinishObservation(ctx, key, "invalid", delivered, false, guard); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("invalid completion token accepted: %v", err)
	}
	for _, outcome := range []database.DeliveryOutcome{
		{Status: "delivered", Code: "unexpected"},
		{Status: "retry", Code: "private details"},
		{Status: "unknown"},
	} {
		if err := store.FinishObservation(ctx, key, token, outcome, false, guard); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid outcome accepted: %+v %v", outcome, err)
		}
	}
	if err := store.FinishObservation(ctx, key, token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, true, guard); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("retry requested success receipt: %v", err)
	}
	if err := store.FinishObservation(ctx, key, token, delivered, true, nil); !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing finish authorization accepted: %v", err)
	}
}
