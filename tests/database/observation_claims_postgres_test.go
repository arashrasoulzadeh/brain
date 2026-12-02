package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

// The earlier handoff fixture leaves exactly two deliveries in otherProject.
func verifyObservationClaims(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	caller := project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal)
	allow := func() error { return nil }
	denied := errors.New("revoked")
	if _, err := store.ClaimObservations(project.WithCaller(ctx, projectID, "operator:integration"), 1, time.Minute, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator claimed observation: %v", err)
	}
	if leases, err := store.ClaimObservations(caller, 1, time.Minute, func() error { return denied }); !errors.Is(err, denied) || len(leases) != 0 {
		t.Fatalf("denied claim escaped: %v %v", len(leases), err)
	}
	type result struct {
		leases []database.ObservationLease
		err    error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			leases, err := store.ClaimObservations(caller, 1, time.Minute, allow)
			results <- result{leases, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || len(a.leases) != 1 || len(b.leases) != 1 {
		t.Fatalf("concurrent claims failed: %v %v", a.err, b.err)
	}
	first, second := a.leases[0], b.leases[0]
	if first.Attempt != 1 || second.Attempt != 1 || first.Key == second.Key || first.Token == second.Token {
		t.Fatal("duplicate claim or consumed attempt")
	}
	if until, err := store.RenewObservation(caller, first.Key, first.Token, 3*time.Minute, func() error { return denied }); !errors.Is(err, denied) || !until.IsZero() {
		t.Fatalf("denied renewal exposed a deadline: %v %v", until, err)
	}
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	queue := schema + `."_brain_observation_queue"`
	var originalDeadline time.Time
	if err := admin.QueryRowContext(ctx, "SELECT lease_until FROM "+queue+" WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3", first.Key.TargetPlugin, first.Key.TargetVersion, first.Key.ID).Scan(&originalDeadline); err != nil || !originalDeadline.Equal(first.LeaseUntil) {
		t.Fatalf("denied renewal changed original lease: %v %v", originalDeadline, err)
	}
	if _, err := store.RenewObservation(caller, first.Key, first.Token, 2*time.Minute, allow); err != nil {
		t.Fatal(err)
	}
	delivered := database.DeliveryOutcome{Status: "delivered"}
	if err := store.FinishObservation(caller, second.Key, second.Token, delivered, true, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("revoked finish: %v", err)
	}
	if err := store.FinishObservation(caller, second.Key, second.Token, delivered, true, allow); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishObservation(caller, second.Key, second.Token, delivered, true, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("duplicate acknowledgement: %v", err)
	}
	expire := func() {
		t.Helper()
		if _, err := admin.ExecContext(ctx, "UPDATE "+queue+" SET lease_until=pg_catalog.clock_timestamp()-interval '1 second' WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3", first.Key.TargetPlugin, first.Key.TargetVersion, first.Key.ID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if _, err := store.RenewObservation(caller, first.Key, first.Token, time.Minute, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("expired renewal: %v", err)
	}
	recovered, err := store.ClaimObservations(caller, 1, time.Minute, allow)
	if err != nil || len(recovered) != 1 || recovered[0].Key != first.Key || recovered[0].Token == first.Token || recovered[0].Attempt != 2 {
		t.Fatalf("crash recovery: %v %v", len(recovered), err)
	}
	if err := store.FinishObservation(caller, first.Key, first.Token, delivered, true, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale worker acknowledged: %v", err)
	}
	retryOutcome := database.DeliveryOutcome{Status: "retry", Code: "unavailable"}
	if err := store.FinishObservation(caller, first.Key, recovered[0].Token, retryOutcome, false, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("denied retry did not roll back: %v", err)
	}
	var stillLeased bool
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state='leased' AND attempts=2 AND lease_token=$4::uuid AND lease_until=$5 AND finished_at IS NULL AND failure_code IS NULL FROM "+queue+" WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3",
		first.Key.TargetPlugin, first.Key.TargetVersion, first.Key.ID, recovered[0].Token, recovered[0].LeaseUntil).Scan(&stillLeased); err != nil || !stillLeased {
		t.Fatalf("denied retry changed lease: %v %v", stillLeased, err)
	}
	if err := store.FinishObservation(caller, first.Key, recovered[0].Token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, false, allow); err != nil {
		t.Fatal(err)
	}
	if leases, err := store.ClaimObservations(caller, 1, time.Minute, allow); err != nil || len(leases) != 0 {
		t.Fatalf("retry ignored backoff: %v %v", len(leases), err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+queue+" SET due_at=pg_catalog.clock_timestamp()-interval '1 second' WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3", first.Key.TargetPlugin, first.Key.TargetVersion, first.Key.ID); err != nil {
		t.Fatal(err)
	}
	final, err := store.ClaimObservations(caller, 1, time.Minute, allow)
	if err != nil || len(final) != 1 || final[0].Attempt != 3 {
		t.Fatalf("final attempt: %v %v", len(final), err)
	}
	expire()
	if leases, err := store.ClaimObservations(caller, 1, time.Minute, allow); err != nil || len(leases) != 0 {
		t.Fatalf("final crash was reclaimed: %v %v", len(leases), err)
	}
	var state, code string
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state,failure_code FROM "+queue+" WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3", first.Key.TargetPlugin, first.Key.TargetVersion, first.Key.ID).Scan(&state, &code); err != nil || state != "dead" || code != "timeout" {
		t.Fatalf("missing dead letter: %s %s %v", state, code, err)
	}
	var receipts int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_observation_receipts"`).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatalf("missing atomic delivery receipt: %d %v", receipts, err)
	}
	t.Run("permanent_failure_rollback", func(t *testing.T) {
		verifyObservationPermanentFailure(t, ctx, admin, store, projectID)
	})
	t.Run("ordered_claim_batch", func(t *testing.T) {
		verifyObservationClaimOrder(t, ctx, admin, store, projectID)
	})
}

func verifyObservationPermanentFailure(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	caller := project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal)
	allow := func() error { return nil }
	denied := errors.New("revoked before permanent failure commit")
	plan := database.ObservationHandoff{
		Publisher: "rooms", ID: strings.Repeat("1", 64), Digest: strings.Repeat("2", 64),
		Deliveries: []database.ObservationQueueItem{
			{TargetPlugin: "analytics", TargetVersion: "1.0.0", Envelope: json.RawMessage(`{"test":"permanent failure"}`)},
		},
	}
	enqueue := func() error {
		return store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.EnqueueObservationHandoff(ctx, tx, ns, plan)
		}, allow)
	}
	if err := enqueue(); err != nil {
		t.Fatal(err)
	}
	leases, err := store.ClaimObservations(caller, 1, time.Minute, allow)
	if err != nil || len(leases) != 1 || leases[0].Key.ID != plan.ID || leases[0].Attempt != 1 {
		t.Fatalf("claim permanent failure fixture: %d %v", len(leases), err)
	}
	lease := leases[0]
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	queue := schema + `."_brain_observation_queue"`
	args := []any{lease.Key.TargetPlugin, lease.Key.TargetVersion, lease.Key.ID}
	predicate := "target_plugin=$1 AND target_version=$2 AND observation_id=$3"
	snapshot := func() string {
		t.Helper()
		var value string
		if err := admin.QueryRowContext(ctx, "SELECT row_to_json(q)::text FROM "+queue+" AS q WHERE "+predicate, args...).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	dead := database.DeliveryOutcome{Status: "dead", Code: "invalid"}
	guardCalls := 0
	if err := store.FinishObservation(caller, lease.Key, lease.Token, dead, false, func() error {
		guardCalls++
		return denied
	}); !errors.Is(err, denied) {
		t.Fatalf("denied permanent failure did not reach commit guard: %v", err)
	}
	if guardCalls != 1 || snapshot() != before {
		t.Fatal("denied permanent failure changed the leased delivery")
	}
	if err := store.FinishObservation(caller, lease.Key, lease.Token, dead, true, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("permanent failure accepted a success receipt: %v", err)
	}
	if snapshot() != before {
		t.Fatal("invalid receipt request changed the leased delivery")
	}

	// A database-side write failure must also leave the original lease
	// untouched, just as a revoked commit does. The disposable fixture
	// installs a constraint that rejects only this delivery's dead state.
	const constraint = "_brain_test_reject_permanent_failure"
	if _, err := admin.ExecContext(ctx, "ALTER TABLE "+queue+" ADD CONSTRAINT "+constraint+
		" CHECK (observation_id <> '"+plan.ID+"' OR delivery_state <> 'dead')"); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishObservation(caller, lease.Key, lease.Token, dead, false, allow); err == nil {
		t.Fatal("database rejected update was acknowledged")
	}
	if snapshot() != before {
		t.Fatal("failed database update changed the leased delivery")
	}
	if _, err := admin.ExecContext(ctx, "ALTER TABLE "+queue+" DROP CONSTRAINT "+constraint); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishObservation(caller, lease.Key, lease.Token, dead, false, allow); err != nil {
		t.Fatal(err)
	}
	var state, code string
	var attempts int
	var cleared, finished bool
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state,failure_code,attempts,lease_token IS NULL AND lease_until IS NULL,finished_at IS NOT NULL FROM "+queue+" WHERE "+predicate, args...).Scan(&state, &code, &attempts, &cleared, &finished); err != nil || state != "dead" || code != "invalid" || attempts != 1 || !cleared || !finished {
		t.Fatalf("permanent failure state: %s %s %d %v %v %v", state, code, attempts, cleared, finished, err)
	}
	if err := enqueue(); err != nil {
		t.Fatalf("replayed handoff: %v", err)
	}
	if leases, err := store.ClaimObservations(caller, 1, time.Minute, allow); err != nil || len(leases) != 0 {
		t.Fatalf("dead delivery replayed: %d %v", len(leases), err)
	}
	if err := store.FinishObservation(caller, lease.Key, lease.Token, database.DeliveryOutcome{Status: "delivered"}, true, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale worker acknowledged dead delivery: %v", err)
	}
	var receipts int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_observation_receipts"`+" WHERE "+predicate, args...).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("permanent failure produced a success receipt: %d %v", receipts, err)
	}
}

func verifyObservationClaimOrder(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	caller := project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal)
	allow := func() error { return nil }
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	queue := schema + `."_brain_observation_queue"`
	olderID, newerID := strings.Repeat("4", 64), strings.Repeat("3", 64)
	// Insert in reverse expected order, then explicitly assign due times
	// independently of insertion order or the host wall clock.
	for _, id := range []string{newerID, olderID} {
		plan := database.ObservationHandoff{
			Publisher: "rooms", ID: id, Digest: strings.Repeat("9", 64),
			Deliveries: []database.ObservationQueueItem{
				{TargetPlugin: "subscriptions", TargetVersion: "2.0.0", Envelope: json.RawMessage(`{}`)},
				{TargetPlugin: "analytics", TargetVersion: "2.0.0", Envelope: json.RawMessage(`{}`)},
				{TargetPlugin: "analytics", TargetVersion: "1.0.0", Envelope: json.RawMessage(`{}`)},
			},
		}
		if err := store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.EnqueueObservationHandoff(ctx, tx, ns, plan)
		}, allow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+queue+` SET due_at=pg_catalog.statement_timestamp()-CASE WHEN observation_id=$1 THEN interval '2 minutes' ELSE interval '1 minute' END WHERE observation_id IN ($1,$2)`, olderID, newerID); err != nil {
		t.Fatal(err)
	}
	expected := []database.ObservationKey{}
	for _, id := range []string{olderID, newerID} {
		expected = append(expected,
			database.ObservationKey{TargetPlugin: "analytics", TargetVersion: "1.0.0", ID: id},
			database.ObservationKey{TargetPlugin: "analytics", TargetVersion: "2.0.0", ID: id},
			database.ObservationKey{TargetPlugin: "subscriptions", TargetVersion: "2.0.0", ID: id},
		)
	}
	for offset := 0; offset < len(expected); offset += 3 {
		leases, err := store.ClaimObservations(caller, 3, time.Minute, allow)
		if err != nil || len(leases) != 3 {
			t.Fatalf("ordered claim batch: %d %v", len(leases), err)
		}
		for i, lease := range leases {
			if lease.Key != expected[offset+i] || lease.Attempt != 1 {
				t.Fatalf("claim order at %d: got %+v want %+v", offset+i, lease.Key, expected[offset+i])
			}
			if err := store.FinishObservation(caller, lease.Key, lease.Token, database.DeliveryOutcome{Status: "delivered"}, false, allow); err != nil {
				t.Fatal(err)
			}
		}
	}
}
