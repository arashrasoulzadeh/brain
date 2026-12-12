package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyProjectPolicy(t *testing.T, ctx context.Context, admin *sql.DB, runtimeURL url.URL, config database.PoolConfig, first *database.Store, alpha, beta string) {
	t.Helper()
	t.Run("project_policy_authority", func(t *testing.T) {
		// Independent host pool with a different default isolation level.
		params := runtimeURL.Query()
		params.Set("default_transaction_isolation", "repeatable read")
		runtimeURL.RawQuery = params.Encode()
		pool, err := database.OpenPool(ctx, runtimeURL.String(), config)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		second, err := database.NewStore(pool, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		allow := func() error { return nil }
		policy := project.WithCaller(ctx, alpha, database.ProjectPolicyPrincipal)
		foreign := project.WithCaller(ctx, beta, database.ProjectPolicyPrincipal)
		actor := project.WithCaller(ctx, alpha, "operator:integration")
		granted := json.RawMessage(`{"granted":true}`)
		revoked := json.RawMessage(`{"granted":false}`)
		if _, err := first.LoadProjectPolicy(policy, allow); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("uninitialized policy admitted: %v", err)
		}
		if _, err := first.ReplaceProjectPolicy(actor, "", granted, allow); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("application actor wrote policy: %v", err)
		}
		for _, bad := range []json.RawMessage{json.RawMessage(`[]`), json.RawMessage(`{"granted":true,"granted":false}`)} {
			if _, err := first.ReplaceProjectPolicy(policy, "", bad, allow); !errors.Is(err, database.ErrProjectPolicy) {
				t.Fatalf("invalid policy admitted: %v", err)
			}
		}
		initial, err := first.ReplaceProjectPolicy(policy, "", granted, allow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := second.ReplaceProjectPolicy(policy, "", revoked, allow); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("second initial snapshot overwrote authority: %v", err)
		}
		loaded, err := second.LoadProjectPolicy(policy, allow)
		if err != nil || loaded.ProjectID != alpha || loaded.Revision != initial.Revision {
			t.Fatalf("independent host failed to restore policy: %v", err)
		}
		if _, err := second.LoadProjectPolicy(foreign, allow); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("cross-project policy leaked: %v", err)
		}
		denied := errors.New("policy denied")
		authorize := func(snapshot database.ProjectPolicySnapshot) error {
			var value struct{ Granted bool }
			if snapshot.ProjectID != alpha || json.Unmarshal(snapshot.Document, &value) != nil || !value.Granted {
				return denied
			}
			return nil
		}
		work := func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			schema, _ := database.QuoteIdentifier(ns.Schema)
			var actorID string
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.current_setting('brain.actor_id',true)").Scan(&actorID); err != nil {
				return err
			}
			if actorID != "operator:integration" {
				return errors.New("policy actor leaked into application work")
			}
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_project_policy"`).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return errors.New("application actor saw policy storage")
			}
			return nil
		}
		if err := first.WithinProjectPolicy(project.WithCaller(ctx, beta, "operator:integration"), initial, authorize, work); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("cross-project revision admitted: %v", err)
		}
		t.Run("pin_binding_and_snapshot_isolation", func(t *testing.T) {
			pinned, err := database.WithPinnedProjectPolicy(actor, initial, authorize)
			if err != nil {
				t.Fatal(err)
			}
			for _, rebound := range []context.Context{
				project.WithCaller(pinned, beta, "operator:integration"),
				project.WithCaller(pinned, alpha, "operator:other"),
			} {
				if err := first.WithinProject(rebound, false, func(context.Context, *sql.Tx, database.Namespace) error {
					t.Fatal("rebound policy pin reached application work")
					return nil
				}, allow); !errors.Is(err, database.ErrScopeRequired) {
					t.Fatalf("rebound policy pin admitted: %v", err)
				}
			}
			checks := 0
			err = first.WithinProjectPolicy(actor, initial, func(snapshot database.ProjectPolicySnapshot) error {
				checks++
				if err := authorize(snapshot); err != nil {
					return err
				}
				// Mutating the callback-owned bytes must not affect the
				// next authorization check or the persisted document.
				for i := range snapshot.Document {
					snapshot.Document[i] = ' '
				}
				return nil
			}, work)
			if err != nil || checks != 2 {
				t.Fatalf("policy snapshot isolation: checks=%d err=%v", checks, err)
			}
			persisted, err := second.LoadProjectPolicy(policy, allow)
			if err != nil || persisted.Revision != initial.Revision || authorize(persisted) != nil {
				t.Fatalf("callback mutation changed persisted policy: %v", err)
			}
		})
		// A failing commit guard must roll back a real application effect.
		checks := 0
		err = first.WithinProjectPolicy(actor, initial, func(snapshot database.ProjectPolicySnapshot) error {
			checks++
			if checks == 2 {
				return denied
			}
			return authorize(snapshot)
		}, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			if err := work(ctx, tx, ns); err != nil {
				return err
			}
			command, err := database.DecodeCommand("records.insert", []byte(`{"table":"items","fields":{"name":"denied-policy","amount":"1"},"idempotency_key":"denied-policy"}`))
			if err != nil {
				return err
			}
			_, err = command.Execute(ctx, tx, ns, "operator:integration")
			return err
		})
		if !errors.Is(err, denied) || checks != 2 {
			t.Fatalf("final policy guard did not reject effect: %d %v", checks, err)
		}
		ns, _ := database.Names(alpha)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."items" WHERE name='denied-policy'`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("denied policy effect escaped: %d %v", count, err)
		}
		// A second host's revision change must wait for a live effect.
		entered, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		effect := make(chan error, 1)
		go func() {
			effect <- first.WithinProjectPolicy(actor, initial, authorize, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				if err := work(ctx, tx, ns); err != nil {
					return err
				}
				close(entered)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		}()
		select {
		case <-entered:
		case err := <-effect:
			t.Fatalf("effect failed before fence: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		type replacement struct {
			snapshot database.ProjectPolicySnapshot
			err      error
		}
		changed := make(chan replacement, 1)
		started := make(chan struct{})
		go func() {
			close(started)
			next, err := second.ReplaceProjectPolicy(policy, initial.Revision, revoked, allow)
			changed <- replacement{next, err}
		}()
		<-started
		select {
		case got := <-changed:
			t.Fatalf("revocation crossed active effect: %v", got.err)
		case <-time.After(100 * time.Millisecond):
		}
		// Sending rather than closing permits the deferred cleanup on failure.
		release <- struct{}{}
		if err := <-effect; err != nil {
			t.Fatal(err)
		}
		next := <-changed
		if next.err != nil || next.snapshot.Revision == initial.Revision {
			t.Fatalf("revocation failed: %v", next.err)
		}
		if err := first.WithinProjectPolicy(actor, initial, authorize, work); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("stale policy admitted after revocation: %v", err)
		}
		if err := first.WithinProjectPolicy(actor, next.snapshot, authorize, work); !errors.Is(err, denied) {
			t.Fatalf("revoked snapshot admitted: %v", err)
		}
		if _, err := first.ReplaceProjectPolicy(policy, initial.Revision, granted, allow); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("stale host overwrote revocation: %v", err)
		}
		if err := second.WithinProject(actor, true, work, allow); err != nil {
			t.Fatalf("pooled policy identity leaked: %v", err)
		}
		// Failed commit authorization must roll back both the document
		// replacement and its audit event.
		guardCalls := 0
		_, err = second.ReplaceProjectPolicy(policy, next.snapshot.Revision, granted, func() error {
			guardCalls++
			if guardCalls > 1 {
				return denied
			}
			return nil
		})
		if !errors.Is(err, denied) {
			t.Fatalf("failed policy commit was admitted: %v", err)
		}
		for _, attempt := range []struct {
			statement string
			args      []any
		}{
			{"UPDATE " + schema + `."_brain_project_policy" SET document='{"granted":true}'::jsonb`, nil},
			{"UPDATE " + schema + `."_brain_project_policy" SET revision=$1::uuid,document='{"granted":true}'::jsonb`, []any{initial.Revision}},
			{"DELETE FROM " + schema + `."_brain_project_policy_audit"`, nil},
			{"INSERT INTO " + schema + `."_brain_project_policy_audit" (revision,action) VALUES ($1::uuid,'seed')`, []any{initial.Revision}},
		} {
			err := second.WithinProject(policy, false, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
				_, err := tx.ExecContext(ctx, attempt.statement, attempt.args...)
				return err
			}, allow)
			if err == nil {
				t.Fatal("policy revision or audit tampering admitted")
			}
		}
		persisted, err := first.LoadProjectPolicy(policy, allow)
		if err != nil || persisted.Revision != next.snapshot.Revision {
			t.Fatalf("rejected revision changed authority: %v", err)
		}
		page, err := database.ReviewProjectPolicyAudit(ctx, admin, alpha, 0, 1)
		if err != nil || len(page.Events) != 1 || !page.More || page.Events[0].Revision != initial.Revision || page.Events[0].Action != "seed" {
			t.Fatalf("invalid policy seed audit: %+v %v", page, err)
		}
		cursor, err := strconv.ParseInt(page.Next, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		page, err = database.ReviewProjectPolicyAudit(ctx, admin, alpha, cursor, 10)
		if err != nil || len(page.Events) != 1 || page.More || page.Events[0].Revision != next.snapshot.Revision ||
			page.Events[0].PreviousRevision != initial.Revision || page.Events[0].Action != "replace" {
			t.Fatalf("invalid policy replacement audit: %+v %v", page, err)
		}
		page, err = database.ReviewProjectPolicyAudit(ctx, admin, beta, 0, 10)
		if err != nil || len(page.Events) != 0 {
			t.Fatalf("foreign project audit leaked: %+v %v", page, err)
		}
		verifyProjectSessions(t, ctx, admin, first, second, next.snapshot)
	})
}
