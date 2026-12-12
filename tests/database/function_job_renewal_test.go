package database_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func TestFunctionJobRenewalAdmission(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.FunctionTriggerPrincipal)
	guard := func() error {
		t.Fatal("invalid renewal reached commit guard")
		return nil
	}
	const token = "00000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		name       string
		ctx        context.Context
		job, token string
		ttl        time.Duration
		guard      func() error
	}{
		{"no caller", context.Background(), "job", token, time.Minute, guard},
		{"operator", project.WithCaller(context.Background(), "alpha", "operator:fixture"), "job", token, time.Minute, guard},
		{"missing guard", ctx, "job", token, time.Minute, nil},
		{"missing job", ctx, "", token, time.Minute, guard},
		{"invalid token", ctx, "job", "invalid", time.Minute, guard},
		{"short lease", ctx, "job", token, time.Second - time.Nanosecond, guard},
		{"long lease", ctx, "job", token, 5*time.Minute + time.Nanosecond, guard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if until, err := store.RenewFunctionJob(tc.ctx, tc.job, tc.token, tc.ttl, tc.guard); !until.IsZero() || !errors.Is(err, database.ErrTriggerConfig) {
				t.Fatalf("invalid renewal returned %v, %v", until, err)
			}
		})
	}
}

func verifyFunctionJobRenewal(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha, beta string, job database.FunctionJob) {
	t.Helper()
	caller := project.WithCaller(ctx, alpha, database.FunctionTriggerPrincipal)
	other := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
	allow := func() error { return nil }
	denied := errors.New("renewal authority revoked")
	ns, err := database.Names(alpha)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := database.QuoteIdentifier(ns.Schema)
	if err != nil {
		t.Fatal(err)
	}
	table := schema + `."_brain_function_jobs"`
	snapshot := func() string {
		t.Helper()
		var row string
		if err := admin.QueryRowContext(ctx, "SELECT row_to_json(j)::text FROM "+table+" AS j WHERE job_id=$1", job.JobID).Scan(&row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	before := snapshot()
	if until, err := store.RenewFunctionJob(caller, job.JobID, job.LeaseToken, time.Minute, func() error { return denied }); !until.IsZero() || !errors.Is(err, denied) {
		t.Fatalf("revoked renewal returned %v, %v", until, err)
	}
	if snapshot() != before {
		t.Fatal("revoked renewal changed persisted lease")
	}
	for _, attempt := range []struct {
		ctx   context.Context
		token string
	}{
		{caller, "00000000-0000-4000-8000-000000000001"},
		{other, job.LeaseToken},
	} {
		if until, err := store.RenewFunctionJob(attempt.ctx, job.JobID, attempt.token, time.Minute, allow); !until.IsZero() || !errors.Is(err, database.ErrDeliveryLease) {
			t.Fatalf("wrong token or project renewed lease: %v, %v", until, err)
		}
	}
	if snapshot() != before {
		t.Fatal("invalid renewal changed persisted lease")
	}
	until, err := store.RenewFunctionJob(caller, job.JobID, job.LeaseToken, time.Minute, allow)
	if err != nil || !until.After(job.LeaseUntil) {
		t.Fatalf("valid renewal returned %v, %v", until, err)
	}
	if short, err := store.RenewFunctionJob(caller, job.JobID, job.LeaseToken, time.Second, allow); err != nil || !short.Equal(until) {
		t.Fatalf("short renewal shortened lease: %v, %v", short, err)
	}
	var attempts int
	var token, state string
	var persisted time.Time
	if err := admin.QueryRowContext(ctx, "SELECT attempts,lease_token::text,state,lease_until FROM "+table+" WHERE job_id=$1", job.JobID).Scan(&attempts, &token, &state, &persisted); err != nil || attempts != job.Attempts || token != job.LeaseToken || state != "leased" || !persisted.Equal(until) {
		t.Fatalf("renewal changed claim identity or returned uncommitted deadline: %d %q %q %v %v", attempts, token, state, persisted, err)
	}

	// Shorten only the disposable integration fixture to force expiry
	// while a commit guard runs. A tentative extension cannot resurrect it.
	if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET lease_until=pg_catalog.clock_timestamp()+interval '2 seconds' WHERE job_id=$1", job.JobID); err != nil {
		t.Fatal(err)
	}
	before = snapshot()
	called := false
	if renewed, err := store.RenewFunctionJob(caller, job.JobID, job.LeaseToken, time.Minute, func() error {
		called = true
		time.Sleep(2200 * time.Millisecond)
		return nil
	}); !renewed.IsZero() || !errors.Is(err, database.ErrDeliveryLease) || !called {
		t.Fatalf("expired authorization returned %v, %v (guard called=%v)", renewed, err, called)
	}
	if snapshot() != before {
		t.Fatal("late authorization changed persisted lease")
	}
	if renewed, err := store.RenewFunctionJob(caller, job.JobID, job.LeaseToken, time.Minute, allow); !renewed.IsZero() || !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("expired lease renewed: %v, %v", renewed, err)
	}
	// Completion, retry and dead-letter must also retain the original
	// lease through authorization, and roll back every rejected transition.
	if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET lease_until=pg_catalog.clock_timestamp()+interval '30 seconds' WHERE job_id=$1", job.JobID); err != nil {
		t.Fatal(err)
	}
	before = snapshot()
	for _, outcome := range []database.DeliveryOutcome{
		{Status: "delivered"},
		{Status: "retry", Code: "unavailable"},
		{Status: "dead", Code: "timeout"},
	} {
		if err := store.FinishFunctionJob(caller, job.JobID, job.LeaseToken, outcome, func() error { return denied }); !errors.Is(err, denied) {
			t.Fatalf("revoked completion %s: %v", outcome.Status, err)
		}
		if snapshot() != before {
			t.Fatalf("revoked completion %s changed persisted lease", outcome.Status)
		}
	}
	for _, attempt := range []struct {
		ctx   context.Context
		token string
	}{
		{caller, "00000000-0000-4000-8000-000000000001"},
		{other, job.LeaseToken},
	} {
		if err := store.FinishFunctionJob(attempt.ctx, job.JobID, attempt.token, database.DeliveryOutcome{Status: "delivered"}, allow); !errors.Is(err, database.ErrDeliveryLease) {
			t.Fatalf("wrong token or project completed lease: %v", err)
		}
	}
	if snapshot() != before {
		t.Fatal("invalid completion changed persisted lease")
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET lease_until=pg_catalog.clock_timestamp()+interval '2 seconds' WHERE job_id=$1", job.JobID); err != nil {
		t.Fatal(err)
	}
	before = snapshot()
	called = false
	if err := store.FinishFunctionJob(caller, job.JobID, job.LeaseToken, database.DeliveryOutcome{Status: "delivered"}, func() error {
		called = true
		time.Sleep(2200 * time.Millisecond)
		return nil
	}); !errors.Is(err, database.ErrDeliveryLease) || !called {
		t.Fatalf("expired completion authorization: %v (guard called=%v)", err, called)
	}
	if snapshot() != before {
		t.Fatal("late completion changed persisted lease")
	}
	if err := store.FinishFunctionJob(caller, job.JobID, job.LeaseToken, database.DeliveryOutcome{Status: "delivered"}, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("expired lease completed: %v", err)
	}
	// Restore the original integration fixture for its independent effects test.
	if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET lease_until=pg_catalog.clock_timestamp()+interval '30 seconds' WHERE job_id=$1", job.JobID); err != nil {
		t.Fatal(err)
	}
}
