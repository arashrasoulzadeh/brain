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

func verifyFinalChangeAttempts(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	caller := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	allow := func() error { return nil }
	denied := errors.New("delivery authority revoked")
	ns, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := database.QuoteIdentifier(ns.Schema)
	if err != nil {
		t.Fatal(err)
	}
	outbox := schema + `."_brain_outbox"`
	budget := schema + `."_brain_outbox_budget"`
	outstanding := func() int {
		t.Helper()
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT outstanding FROM "+budget+" WHERE singleton").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	snapshot := func(sequence int64) string {
		t.Helper()
		var row string
		if err := admin.QueryRowContext(ctx, "SELECT row_to_json(event)::text FROM "+outbox+" AS event WHERE sequence=$1", sequence).Scan(&row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	finalClaim := func() database.ChangeLease {
		t.Helper()
		// Advance only the disposable fixture's oldest due event to its last
		// attempt; all actual claim, retry and completion paths use the store.
		var sequence int64
		if err := admin.QueryRowContext(ctx, "UPDATE "+outbox+" SET attempts=7 WHERE sequence=(SELECT sequence FROM "+outbox+" WHERE delivery_state='pending' AND next_attempt_at<=pg_catalog.statement_timestamp() AND attempts=0 ORDER BY sequence LIMIT 1) RETURNING sequence").Scan(&sequence); err != nil {
			t.Fatal(err)
		}
		claims, err := store.ClaimChanges(caller, 1, time.Minute, allow)
		if err != nil || len(claims) != 1 || claims[0].Sequence != sequence || claims[0].Attempt != 8 {
			t.Fatalf("final attempt claim: %d %v", len(claims), err)
		}
		return claims[0]
	}
	assertDead := func(sequence int64, expectedCode string) {
		t.Helper()
		var state, failure string
		var attempt int
		var terminal bool
		if err := admin.QueryRowContext(ctx, "SELECT delivery_state,failure_code,attempts,lease_token IS NULL AND lease_until IS NULL AND finished_at IS NOT NULL FROM "+outbox+" WHERE sequence=$1", sequence).Scan(&state, &failure, &attempt, &terminal); err != nil || state != "dead" || failure != expectedCode || attempt != 8 || !terminal {
			t.Fatalf("final delivery state: %s %s %d %v %v", state, failure, attempt, terminal, err)
		}
	}
	retry := finalClaim()
	before, count := snapshot(retry.Sequence), outstanding()
	outcome := database.DeliveryOutcome{Status: "retry", Code: "unavailable"}
	if err := store.FinishChange(caller, retry.Sequence, retry.Token, outcome, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("denied final retry: %v", err)
	}
	if snapshot(retry.Sequence) != before || outstanding() != count {
		t.Fatal("denied final retry changed the event or released capacity")
	}
	if err := store.FinishChange(caller, retry.Sequence, retry.Token, outcome, allow); err != nil {
		t.Fatal(err)
	}
	assertDead(retry.Sequence, "unavailable")
	if outstanding() != count-1 {
		t.Fatal("final retry failed to release capacity exactly once")
	}

	crashed := finalClaim()
	if _, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET lease_until=pg_catalog.clock_timestamp()-interval '1 second' WHERE sequence=$1", crashed.Sequence); err != nil {
		t.Fatal(err)
	}
	before, count = snapshot(crashed.Sequence), outstanding()
	if claims, err := store.ClaimChanges(caller, 1, time.Minute, func() error { return denied }); !errors.Is(err, denied) || len(claims) != 0 {
		t.Fatalf("revoked reap escaped: %d %v", len(claims), err)
	}
	if snapshot(crashed.Sequence) != before || outstanding() != count {
		t.Fatal("revoked reap changed the expired event or released capacity")
	}
	claims, err := store.ClaimChanges(caller, 1, time.Minute, allow)
	if err != nil {
		t.Fatal(err)
	}
	assertDead(crashed.Sequence, "timeout")
	if outstanding() != count-1 {
		t.Fatal("reap failed to release capacity exactly once")
	}
	for _, claim := range claims {
		if claim.Sequence == crashed.Sequence {
			t.Fatal("expired final attempt was dispatched again")
		}
		// Restore any unrelated claim made by the same transaction so the
		// remainder of the native integration fixture remains independent.
		if claim.Attempt != 1 {
			t.Fatalf("unexpected fixture attempt: %d", claim.Attempt)
		}
		result, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET delivery_state='pending',attempts=0,lease_token=NULL,lease_until=NULL WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased'", claim.Sequence, claim.Token)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			t.Fatalf("restore unrelated claim: %d %v", n, err)
		}
	}
	if err := store.FinishChange(caller, crashed.Sequence, crashed.Token, database.DeliveryOutcome{Status: "delivered"}, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("expired worker acknowledged terminal event: %v", err)
	}
	if outstanding() != count-1 {
		t.Fatal("stale worker changed delivery capacity")
	}
}
