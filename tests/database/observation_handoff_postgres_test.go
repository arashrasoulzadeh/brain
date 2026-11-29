package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

// Reuse the native PostgreSQL fixture and its restricted runtime login.
func verifyObservationHandoffStorage(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID, otherProject string) {
	t.Helper()
	allow := func() error { return nil }
	id, digest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	plan := database.ObservationHandoff{
		Publisher: "rooms", ID: id, Digest: digest,
		Deliveries: []database.ObservationQueueItem{
			{TargetPlugin: "analytics", TargetVersion: "1.0.0", Envelope: json.RawMessage(`{"test":"first"}`)},
			{TargetPlugin: "subscriptions", TargetVersion: "1.0.0", Envelope: json.RawMessage(`{"test":"second"}`)},
		},
	}
	enqueue := func(projectID, actor string, plan database.ObservationHandoff, guard func() error) error {
		return store.WithinProject(project.WithCaller(ctx, projectID, actor), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.EnqueueObservationHandoff(ctx, tx, ns, plan)
		}, guard)
	}
	checkCounts := func(projectID string, handoffs, deliveries int) {
		t.Helper()
		names, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(names.Schema)
		for table, want := range map[string]int{"_brain_observation_handoffs": handoffs, "_brain_observation_queue": deliveries} {
			relation, _ := database.QuoteIdentifier(table)
			var count int
			if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+"."+relation).Scan(&count); err != nil || count != want {
				t.Fatalf("%s: count %d want %d: %v", table, count, want, err)
			}
		}
	}
	if err := enqueue(projectID, "operator:integration", plan, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator admitted to host queue: %v", err)
	}
	denied := errors.New("revoked before commit")
	if err := enqueue(projectID, database.ObservationQueuePrincipal, plan, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("revoked handoff did not roll back: %v", err)
	}
	checkCounts(projectID, 0, 0)
	if err := enqueue(projectID, database.ObservationQueuePrincipal, plan, allow); err != nil {
		t.Fatal(err)
	}
	replay := plan
	replay.Deliveries = nil
	if err := enqueue(projectID, database.ObservationQueuePrincipal, replay, allow); err != nil {
		t.Fatalf("receipt did not preserve original fanout: %v", err)
	}
	conflict := replay
	conflict.Digest = strings.Repeat("c", 64)
	if err := enqueue(projectID, database.ObservationQueuePrincipal, conflict, allow); !errors.Is(err, database.ErrIdempotency) {
		t.Fatalf("conflicting receipt accepted: %v", err)
	}
	conflict = replay
	conflict.SourceSequence = 1
	if err := enqueue(projectID, database.ObservationQueuePrincipal, conflict, allow); !errors.Is(err, database.ErrIdempotency) {
		t.Fatalf("conflicting source sequence accepted: %v", err)
	}
	checkCounts(projectID, 1, 2)
	empty := replay
	empty.ID = strings.Repeat("d", 64)
	if err := enqueue(projectID, database.ObservationQueuePrincipal, empty, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("new handoff without recipients accepted: %v", err)
	}
	duplicate := plan
	duplicate.Publisher = "other"
	if err := enqueue(projectID, database.ObservationQueuePrincipal, duplicate, allow); err == nil {
		t.Fatal("duplicate queue identity accepted")
	}
	checkCounts(projectID, 1, 2)
	checkCounts(otherProject, 0, 0)
	if err := enqueue(otherProject, database.ObservationQueuePrincipal, plan, allow); err != nil {
		t.Fatalf("independent project handoff: %v", err)
	}
	checkCounts(otherProject, 1, 2)
	checkCounts(projectID, 1, 2)

	// Two concurrent transactions replaying the same event must commit
	// exactly one receipt and one original fanout.
	concurrent := plan
	concurrent.ID = strings.Repeat("e", 64)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			results <- enqueue(projectID, database.ObservationQueuePrincipal, concurrent, allow)
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatalf("concurrent handoff failed: %v", err)
		}
	}
	checkCounts(projectID, 2, 4)

	// Fill the remaining project capacity without thousands of transactions.
	// A rejected new event must not leave a receipt behind.
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	queue := schema + `."_brain_observation_queue"`
	if _, err := admin.ExecContext(ctx, "INSERT INTO "+queue+` (publisher,observation_id,target_plugin,target_version,delivery_json)
SELECT 'rooms',$1,'fixture-'||n::text,'1.0.0','{}' FROM pg_catalog.generate_series(1,996) AS g(n)`, id); err != nil {
		t.Fatal(err)
	}
	full := plan
	full.ID = strings.Repeat("f", 64)
	if err := enqueue(projectID, database.ObservationQueuePrincipal, full, allow); !errors.Is(err, database.ErrObservationQueueCapacity) {
		t.Fatalf("full queue accepted fanout: %v", err)
	}
	if err := enqueue(projectID, database.ObservationQueuePrincipal, replay, allow); err != nil {
		t.Fatalf("full queue rejected existing receipt: %v", err)
	}
	checkCounts(projectID, 2, 1000)
	checkCounts(otherProject, 1, 2)
	var writerAccess bool
	if err := admin.QueryRowContext(ctx, "SELECT pg_catalog.has_table_privilege($1,$2,'SELECT,INSERT,UPDATE,DELETE')", names.Writer, queue).Scan(&writerAccess); err != nil || writerAccess {
		t.Fatalf("direct writer queue privilege: %v %v", writerAccess, err)
	}

	// A direct operator SQL read under the runtime role must see no queue
	// rows, even without the host helper's admission check.
	if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:integration"), true, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_observation_queue"`).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("operator read hidden queue rows")
		}
		return nil
	}, allow); err != nil {
		t.Fatal(err)
	}
}
