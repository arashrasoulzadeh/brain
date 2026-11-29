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
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	queue := schema + `."_brain_observation_queue"`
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
}
