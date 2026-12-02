package database_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyScopedCapture(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID, otherProject string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	t.Run("observation_handoff_storage", func(t *testing.T) {
		verifyObservationHandoffStorage(t, ctx, admin, store, projectID, otherProject)
		if !t.Failed() {
			verifyObservationClaims(t, ctx, admin, store, otherProject)
		}
	})
	allow := func() error { return nil }
	actor := "operator:integration"
	table := database.TableDefinition{Name: "scoped_items", Columns: []database.ColumnDefinition{{Name: "owner", Type: "string"}, {Name: "name", Type: "string"}}}
	if err := database.ApplyTableDefinition(ctx, admin, projectID, table); err != nil {
		t.Fatal(err)
	}
	policy := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", "name"}}
	migrate := func(version int64, id string, policy *database.ReadExposure, steps []database.MigrationStep) {
		t.Helper()
		review, err := database.ReviewSchema(ctx, admin, projectID, table.Name)
		if err != nil {
			t.Fatal(err)
		}
		def := database.MigrationDefinition{ID: id, Version: version, Table: table.Name, ExpectedFingerprint: review.Fingerprint, ReadExposure: policy, Steps: steps}
		if _, err := database.ApplyMigration(ctx, admin, projectID, def, "apply"); err != nil {
			t.Fatal(err)
		}
	}
	migrate(1, "scope-policy", &policy, nil)
	userWatchContext := project.WithCaller(ctx, projectID, "user:"+projectID+":alice")
	unexpectedWatch := func(context.Context, database.WatchScope) error {
		t.Fatal("unavailable watch reached host callback")
		return nil
	}
	if err := store.WithPublishedWatch(userWatchContext, table.Name, allow, unexpectedWatch); err == nil {
		t.Fatal("watch admitted without scoped capture")
	}
	migrate(2, "scope-capture", nil, []database.MigrationStep{{Kind: "enable_scoped_capture"}})
	names, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(names.Schema)
	budget := schema + `."_brain_outbox_budget"`
	if err := store.WithPublishedWatch(userWatchContext, table.Name, allow, unexpectedWatch); err == nil {
		t.Fatal("watch admitted before native delivery activation")
	}
	// Beta has only historical events before this point. Activate delivery
	// exclusively inside the disposable integration project.
	if _, err := admin.ExecContext(ctx, "UPDATE "+budget+" SET enabled=true WHERE singleton"); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "UPDATE "+budget+" SET enabled=false WHERE singleton")
	insert := fmt.Sprintf(`{"table":"scoped_items","fields":{"name":"first","owner":%q},"idempotency_key":"scoped-insert"}`, projectID+":alice")
	created, err := run(projectID, actor, "records.insert", insert, allow)
	if err != nil {
		t.Fatal(err)
	}
	id := created["record"].(map[string]interface{})["id"].(string)
	transfer := fmt.Sprintf(`{"table":"scoped_items","id":%q,"version":"1","fields":{"owner":%q},"idempotency_key":"scoped-transfer"}`, id, projectID+":bob")
	if _, err := run(projectID, actor, "records.update", transfer, allow); err != nil {
		t.Fatal(err)
	}
	remove := fmt.Sprintf(`{"table":"scoped_items","id":%q,"version":"2","idempotency_key":"scoped-delete"}`, id)
	if _, err := run(projectID, actor, "records.delete", remove, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := run(projectID, actor, "records.insert", `{"table":"scoped_items","fields":{"name":"invalid owner","owner":"other:alice"},"idempotency_key":"scoped-invalid"}`, allow); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("rollback")
	if _, err := run(projectID, actor, "records.insert", `{"table":"scoped_items","fields":{"name":"rolled back","owner":"other:alice"},"idempotency_key":"scoped-rollback"}`, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("capture transaction did not roll back: %v", err)
	}
	if _, err := run(projectID, actor, "records.insert", `{"table":"items","fields":{"name":"unscoped","amount":"1"},"idempotency_key":"unscoped-event"}`, allow); err != nil {
		t.Fatal(err)
	}
	delivery := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	// Authorization may outlast the entire claim lease. A failed claim must
	// roll back every row and attempt, not return already-expired authority.
	expired, err := store.ClaimChanges(delivery, 10, time.Second, func() error {
		_, err := admin.ExecContext(ctx, "SELECT pg_catalog.pg_sleep(1.1)")
		return err
	})
	if !errors.Is(err, database.ErrDeliveryLease) || len(expired) != 0 {
		t.Fatalf("expired claim escaped commit fencing: %d %v", len(expired), err)
	}
	leases, err := store.ClaimChanges(delivery, 10, time.Minute, allow)
	if err != nil || len(leases) != 5 {
		t.Fatalf("scoped capture count: %d %v", len(leases), err)
	}
	var moved, legacy database.ChangeLease
	seen := map[string]bool{}
	for _, event := range leases {
		if event.Attempt != 1 {
			t.Fatalf("failed claim consumed an attempt: %#v", event)
		}
		if event.Table == "items" {
			if event.Scoped || event.OldScope != nil || event.NewScope != nil {
				t.Fatal("legacy event received trusted scope")
			}
			legacy = event
			continue
		}
		if !event.Scoped || event.ScopeRevision != 2 || len(event.Fingerprint) != 64 {
			t.Fatalf("missing capture identity: %#v", event)
		}
		if event.RecordID != id {
			if event.Operation != "INSERT" || event.OldScope != nil || event.NewScope == nil || event.NewScope.Mode != "private" {
				t.Fatalf("invalid owner became public: %#v", event)
			}
			seen["private"] = true
			continue
		}
		seen[event.Operation] = true
		switch event.Operation {
		case "INSERT":
			if event.OldScope != nil || event.NewScope == nil || event.NewScope.Owner != projectID+":alice" {
				t.Fatalf("insert scope: %#v", event)
			}
		case "UPDATE":
			if event.OldScope == nil || event.NewScope == nil || event.OldScope.Owner != projectID+":alice" || event.NewScope.Owner != projectID+":bob" {
				t.Fatalf("transfer scope: %#v", event)
			}
			moved = event
		case "DELETE":
			if event.NewScope != nil || event.OldScope == nil || event.OldScope.Owner != projectID+":bob" {
				t.Fatalf("delete scope: %#v", event)
			}
		}
	}
	if len(seen) != 4 || moved.Sequence == 0 || legacy.Sequence == 0 {
		t.Fatalf("missing scoped events: %#v", seen)
	}
	authorize := func(table string) error {
		if table != "scoped_items" {
			return denied
		}
		return nil
	}
	for _, user := range []string{"alice", "bob"} {
		result, err := store.PrepareInvalidation(delivery, moved.Sequence, moved.Token, "user:"+projectID+":"+user, authorize)
		if err != nil || result.Table != table.Name {
			t.Fatalf("ownership invalidation: %#v %v", result, err)
		}
	}
	for _, principal := range []string{"public", "user:" + projectID + ":charlie", "user:" + otherProject + ":alice"} {
		if _, err := store.PrepareInvalidation(delivery, moved.Sequence, moved.Token, principal, authorize); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("unrelated audience admitted: %v", err)
		}
	}
	if _, err := store.PrepareInvalidation(delivery, legacy.Sequence, legacy.Token, "user:"+projectID+":alice", authorize); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("legacy event admitted: %v", err)
	}
	if _, err := store.PrepareInvalidation(delivery, moved.Sequence, "00000000-0000-4000-8000-000000000001", "user:"+projectID+":alice", authorize); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale lease admitted: %v", err)
	}
	if result, err := store.PrepareInvalidation(delivery, moved.Sequence, moved.Token, "user:"+projectID+":alice", func(string) error {
		return denied
	}); !errors.Is(err, denied) || result.Table != "" {
		t.Fatalf("denied audience received an invalidation: %#v %v", result, err)
	}
	calls := 0
	if result, err := store.PrepareInvalidation(delivery, moved.Sequence, moved.Token, "user:"+projectID+":alice", func(string) error {
		calls++
		if calls == 2 {
			return denied
		}
		return nil
	}); !errors.Is(err, denied) || result.Table != "" {
		t.Fatalf("revoked audience received invalidation: %#v %v", result, err)
	}
	for _, principal := range []string{"user:" + projectID + ":alice", "user:" + projectID + ":bob"} {
		watchCalls := 0
		err := store.WithPublishedWatch(project.WithCaller(ctx, projectID, principal), table.Name, allow, func(_ context.Context, scope database.WatchScope) error {
			watchCalls++
			if !database.WatchMatchesChange(projectID, principal, scope, moved) {
				t.Fatalf("watch scope does not match transfer: %#v", scope)
			}
			return nil
		})
		if err != nil || watchCalls != 1 {
			t.Fatalf("watch publication validation: %d %v", watchCalls, err)
		}
	}
	if err := store.WithPublishedWatch(delivery, table.Name, allow, func(context.Context, database.WatchScope) error {
		t.Fatal("delivery principal admitted as user")
		return nil
	}); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("invalid watch principal: %v", err)
	}
	handoffs := 0
	handoff := func(context.Context) error { handoffs++; return nil }
	if err := store.WithLeasedChange(delivery, moved, allow, handoff); err != nil || handoffs != 1 {
		t.Fatalf("verified lease handoff: %d %v", handoffs, err)
	}
	// Reject malformed and replaced claims before reaching the external
	// effect, and independently exercise both authorization checkpoints.
	badSequence, badToken, staleToken := moved, moved, moved
	badSequence.Sequence = 0
	badToken.Token = "invalid"
	staleToken.Token = "00000000-0000-4000-8000-000000000001"
	for _, invalid := range []struct {
		event database.ChangeLease
		want  error
	}{
		{legacy, database.ErrScopeRequired},
		{badSequence, database.ErrQuery},
		{badToken, database.ErrScopeRequired},
		{staleToken, database.ErrDeliveryLease},
	} {
		if err := store.WithLeasedChange(delivery, invalid.event, allow, handoff); !errors.Is(err, invalid.want) || handoffs != 1 {
			t.Fatalf("invalid lease reached handoff: %d %v (want %v)", handoffs, err, invalid.want)
		}
	}
	for _, rejectAt := range []int{1, 2} {
		checks := 0
		err := store.WithLeasedChange(delivery, moved, func() error {
			checks++
			if checks == rejectAt {
				return denied
			}
			return nil
		}, handoff)
		if !errors.Is(err, denied) || checks != rejectAt || handoffs != 1 {
			t.Fatalf("revoked handoff at check %d: checks=%d handoffs=%d err=%v", rejectAt, checks, handoffs, err)
		}
	}
	forged := moved
	forged.Table = "items"
	if err := store.WithLeasedChange(delivery, forged, allow, handoff); !errors.Is(err, database.ErrSchemaDrift) || handoffs != 1 {
		t.Fatalf("forged lease delivered: %d %v", handoffs, err)
	}
	forged = moved
	forged.NewScope = &database.ChangeScope{Mode: "owner", Owner: projectID + ":charlie"}
	if err := store.WithLeasedChange(delivery, forged, allow, handoff); !errors.Is(err, database.ErrSchemaDrift) || handoffs != 1 {
		t.Fatalf("forged recipient scope delivered: %d %v", handoffs, err)
	}
	if err := store.WithLeasedChange(delivery, moved, allow, func(context.Context) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("failed handoff was acknowledged: %v", err)
	}
	moved = verifyLeaseExpiryDuringAuthorization(t, ctx, admin, store, delivery, schema, projectID, moved)
	for index := range leases {
		if leases[index].Sequence == moved.Sequence {
			leases[index] = moved
		}
	}
	migrate(3, "scope-revoked", &database.ReadExposure{Mode: "private"}, nil)
	if err := store.WithPublishedWatch(userWatchContext, table.Name, allow, unexpectedWatch); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("revoked publication admitted a watch: %v", err)
	}
	if err := store.WithLeasedChange(delivery, moved, allow, handoff); !errors.Is(err, database.ErrSchemaDrift) || handoffs != 1 {
		t.Fatalf("stale capture handoff: %d %v", handoffs, err)
	}
	if _, err := store.PrepareInvalidation(delivery, moved.Sequence, moved.Token, "user:"+projectID+":alice", authorize); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("stale publication admitted: %v", err)
	}
	stableID, err := database.StableChangeID(projectID, moved)
	if err != nil {
		t.Fatal(err)
	}
	releases := 0
	release := func(context.Context) error { releases++; return nil }
	if err := store.WithTerminalChange(delivery, moved.Sequence, stableID, allow, release); !errors.Is(err, database.ErrDeliveryLease) || releases != 0 {
		t.Fatalf("active lease authorized receipt cleanup: %d %v", releases, err)
	}
	for _, event := range leases {
		if err := store.FinishChange(delivery, event.Sequence, event.Token, database.DeliveryOutcome{Status: "delivered"}, allow); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.WithTerminalChange(delivery, moved.Sequence, strings.Repeat("a", 64), allow, release); !errors.Is(err, database.ErrSchemaDrift) || releases != 0 {
		t.Fatalf("reused identity authorized receipt cleanup: %d %v", releases, err)
	}
	// A receipt cannot be released for a nonexistent event or when the
	// second authorization check fails after the terminal row is locked.
	if err := store.WithTerminalChange(delivery, 9223372036854775807, stableID, allow, release); !errors.Is(err, database.ErrDeliveryLease) || releases != 0 {
		t.Fatalf("missing terminal row released receipt: %d %v", releases, err)
	}
	checks := 0
	if err := store.WithTerminalChange(delivery, moved.Sequence, stableID, func() error {
		checks++
		if checks == 2 {
			return denied
		}
		return nil
	}, release); !errors.Is(err, denied) || checks != 2 || releases != 0 {
		t.Fatalf("revoked terminal cleanup: checks=%d releases=%d err=%v", checks, releases, err)
	}
	if err := store.WithTerminalChange(delivery, moved.Sequence, stableID, allow, release); err != nil || releases != 1 {
		t.Fatalf("terminal identity could not release receipt: %d %v", releases, err)
	}
	if err := store.WithTerminalChange(delivery, moved.Sequence, stableID, func() error { return denied }, release); !errors.Is(err, denied) || releases != 1 {
		t.Fatalf("revoked cleanup was admitted: %d %v", releases, err)
	}
}

func verifyLeaseExpiryDuringAuthorization(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, delivery context.Context, schema, projectID string, event database.ChangeLease) database.ChangeLease {
	t.Helper()
	outbox := schema + `."_brain_outbox"`
	allow := func() error { return nil }
	shortLease := func() time.Time {
		t.Helper()
		var deadline time.Time
		if err := admin.QueryRowContext(ctx, "UPDATE "+outbox+" SET lease_until=pg_catalog.clock_timestamp()+interval '2 seconds' WHERE sequence=$1 RETURNING lease_until", event.Sequence).Scan(&deadline); err != nil {
			t.Fatal(err)
		}
		return deadline
	}
	expire := func(deadline time.Time) error {
		// Use PostgreSQL's clock rather than assuming host clocks agree.
		_, err := admin.ExecContext(ctx, "SELECT pg_catalog.pg_sleep_until($1::timestamptz)", deadline.Add(10*time.Millisecond))
		return err
	}
	reclaim := func() {
		t.Helper()
		next, err := store.ClaimChanges(delivery, 1, time.Minute, allow)
		if err != nil || len(next) != 1 || next[0].Sequence != event.Sequence || next[0].Token == event.Token || next[0].Attempt != event.Attempt+1 {
			t.Fatalf("expired lease did not recover with a new fence: %v", err)
		}
		event = next[0]
	}
	deadline := shortLease()
	event.LeaseUntil = deadline
	calls, handoffs := 0, 0
	err := store.WithLeasedChange(delivery, event, func() error {
		calls++
		if calls == 2 {
			return expire(deadline)
		}
		return nil
	}, func(context.Context) error {
		handoffs++
		return nil
	})
	if !errors.Is(err, database.ErrDeliveryLease) || calls != 2 || handoffs != 0 {
		t.Fatalf("lease expired during authorization but handoff was admitted: checks=%d handoffs=%d err=%v", calls, handoffs, err)
	}
	reclaim()
	deadline = shortLease()
	calls = 0
	result, err := store.PrepareInvalidation(delivery, event.Sequence, event.Token, "user:"+projectID+":alice", func(string) error {
		calls++
		if calls == 2 {
			return expire(deadline)
		}
		return nil
	})
	if !errors.Is(err, database.ErrDeliveryLease) || calls != 2 || result.Table != "" {
		t.Fatalf("lease expired during commit authorization but invalidation was admitted: checks=%d result=%#v err=%v", calls, result, err)
	}
	reclaim()
	deadline = shortLease()
	calls = 0
	err = store.FinishChange(delivery, event.Sequence, event.Token, database.DeliveryOutcome{Status: "delivered"}, func() error {
		calls++
		return expire(deadline)
	})
	if !errors.Is(err, database.ErrDeliveryLease) || calls != 1 {
		t.Fatalf("lease expired during finish authorization but acknowledgment was admitted: checks=%d err=%v", calls, err)
	}
	reclaim()
	return event
}
