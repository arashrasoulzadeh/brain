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

// Run before the concurrent-claim fixture, which already requires at least
// two due, unattempted events. Restore only the exact claims made here so the
// remaining recovery and retention tests exercise the original fixture.
func verifyOrderedChangeClaim(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	caller := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	allow := func() error { return nil }
	ns, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := database.QuoteIdentifier(ns.Schema)
	if err != nil {
		t.Fatal(err)
	}
	outbox := schema + `."_brain_outbox"`
	rows, err := admin.QueryContext(ctx, "SELECT sequence FROM "+outbox+" WHERE delivery_state='pending' AND attempts=0 AND next_attempt_at<=pg_catalog.statement_timestamp() ORDER BY sequence LIMIT 2")
	if err != nil {
		t.Fatal(err)
	}
	var expected []int64
	for rows.Next() {
		var sequence int64
		if err := rows.Scan(&sequence); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		expected = append(expected, sequence)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(expected) != 2 {
		t.Fatalf("ordered claim fixture requires two due events: %v", expected)
	}
	denied := errors.New("ordered claim revoked before commit")
	if claims, err := store.ClaimChanges(caller, 2, time.Minute, func() error { return denied }); !errors.Is(err, denied) || len(claims) != 0 {
		t.Fatalf("denied batch claim escaped: %d %v", len(claims), err)
	}
	claims, err := store.ClaimChanges(caller, 2, time.Minute, allow)
	if err != nil || len(claims) != len(expected) {
		t.Fatalf("ordered claim: %d %v", len(claims), err)
	}
	for i, claim := range claims {
		if claim.Sequence != expected[i] || claim.Attempt != 1 || claim.Token != claims[0].Token || !claim.LeaseUntil.Equal(claims[0].LeaseUntil) {
			t.Fatalf("claim %d: sequence=%d attempt=%d; want sequence=%d and original shared lease", i, claim.Sequence, claim.Attempt, expected[i])
		}
	}
	// Fixture-only reset, fenced by both row identities and the exact lease.
	result, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET delivery_state='pending',attempts=0,lease_token=NULL,lease_until=NULL WHERE sequence IN ($1,$2) AND delivery_state='leased' AND attempts=1 AND lease_token=$3::uuid", expected[0], expected[1], claims[0].Token)
	if err != nil {
		t.Fatal(err)
	}
	if count, err := result.RowsAffected(); err != nil || count != 2 {
		t.Fatalf("restore ordered claim fixture: %d %v", count, err)
	}
}
