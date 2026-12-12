package database_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyProjectSessions(t *testing.T, ctx context.Context, admin *sql.DB, first, second *database.Store, snapshot database.ProjectPolicySnapshot) {
	t.Helper()
	t.Run("access_session_authority", func(t *testing.T) {
		allow := func(database.ProjectPolicySnapshot) error { return nil }
		auth := project.WithCaller(ctx, snapshot.ProjectID, database.ProjectSessionPrincipal)
		operator := project.WithCaller(ctx, snapshot.ProjectID, "operator:integration")
		digest := strings.Repeat("a", 64)
		seed := database.ProjectSessionSeed{
			Accounts: []database.ProjectSessionAccount{{Username: "alice"}, {Username: "bob", Suspended: true}},
			Sessions: []database.ProjectAccessSession{
				{Digest: digest, Username: "alice", ExpiresAtMS: time.Now().Add(time.Hour).UnixMilli()},
				{Digest: strings.Repeat("b", 64), Username: "bob", ExpiresAtMS: time.Now().Add(time.Hour).UnixMilli()},
				{Digest: strings.Repeat("c", 64), Username: "alice", ExpiresAtMS: time.Now().Add(-time.Hour).UnixMilli()},
			},
		}
		if _, err := first.AuthenticateProjectSession(auth, snapshot, digest, allow); !errors.Is(err, database.ErrProjectSession) {
			t.Fatalf("unseeded authority admitted: %v", err)
		}
		denied := errors.New("operator authorization ended")
		checks := 0
		if _, err := first.SeedProjectSessionAuthority(operator, snapshot, seed, func(database.ProjectPolicySnapshot) error {
			checks++
			if checks == 2 {
				return denied
			}
			return nil
		}); !errors.Is(err, denied) {
			t.Fatalf("denied session seed admitted: %v", err)
		}
		result, err := first.SeedProjectSessionAuthority(operator, snapshot, seed, allow)
		if err != nil || result.Reused || result.Accounts != 2 || result.Sessions != 3 {
			t.Fatalf("session seed: %+v %v", result, err)
		}
		repeated, err := second.SeedProjectSessionAuthority(operator, snapshot, seed, allow)
		if err != nil || !repeated.Reused || repeated.SHA256 != result.SHA256 {
			t.Fatalf("session seed retry: %+v %v", repeated, err)
		}
		for _, invalid := range []string{strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)} {
			if _, err := second.AuthenticateProjectSession(auth, snapshot, invalid, allow); !errors.Is(err, database.ErrProjectSession) {
				t.Fatalf("suspended, expired or missing session admitted: %v", err)
			}
		}
		binding, err := second.AuthenticateProjectSession(auth, snapshot, digest, allow)
		if err != nil || binding.Username != "alice" || binding.ProjectID != snapshot.ProjectID {
			t.Fatalf("cross-host session authentication: %v", err)
		}
		verifyPersistedSessionBinding(t, ctx, admin, first, second, snapshot, binding, digest, seed.Sessions[0].ExpiresAtMS)
		checks = 0
		if _, err := first.RevokeProjectUserSessions(operator, snapshot, "alice", true, func(database.ProjectPolicySnapshot) error {
			checks++
			if checks == 2 {
				return denied
			}
			return nil
		}); !errors.Is(err, denied) {
			t.Fatalf("denied revocation committed: %v", err)
		}
		page, err := database.ReviewProjectSessionAudit(ctx, admin, snapshot.ProjectID, 0, 10)
		if err != nil || len(page.Events) != 0 {
			t.Fatalf("denied revocation left audit: %+v %v", page, err)
		}
		user := project.WithCaller(ctx, snapshot.ProjectID, binding.ActorID())
		pinned, err := database.WithPinnedProjectSession(user, binding)
		if err != nil {
			t.Fatal(err)
		}
		if err := first.WithinProject(pinned, false, func(context.Context, *sql.Tx, database.Namespace) error {
			t.Fatal("session pin bypassed policy")
			return nil
		}, func() error { return nil }); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("unpinned policy admitted: %v", err)
		}
		pinned, err = database.WithPinnedProjectPolicy(pinned, snapshot, allow)
		if err != nil {
			t.Fatal(err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		effect := make(chan error, 1)
		go func() {
			effect <- first.WithinProject(pinned, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				schema, _ := database.QuoteIdentifier(ns.Schema)
				var count int
				var actor string
				if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.current_setting('brain.actor_id',true)").Scan(&actor); err != nil || actor != binding.ActorID() {
					return errors.New("session authority leaked into application actor")
				}
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_access_sessions"`).Scan(&count); err != nil || count != 0 {
					return errors.New("session records exposed to user")
				}
				close(entered)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}, func() error { return nil })
		}()
		select {
		case <-entered:
		case err := <-effect:
			t.Fatalf("effect failed before session fence: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		revoked := make(chan error, 1)
		go func() {
			_, err := second.RevokeProjectUserSessions(operator, snapshot, "alice", true, allow)
			revoked <- err
		}()
		select {
		case err := <-revoked:
			t.Fatalf("revocation crossed active session effect: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		release <- struct{}{}
		if err := <-effect; err != nil {
			t.Fatal(err)
		}
		if err := <-revoked; err != nil {
			t.Fatal(err)
		}
		if _, err := first.AuthenticateProjectSession(auth, snapshot, digest, allow); !errors.Is(err, database.ErrProjectSession) {
			t.Fatalf("revoked session authenticated: %v", err)
		}
		if err := second.WithinProject(pinned, false, func(context.Context, *sql.Tx, database.Namespace) error {
			t.Fatal("revoked session reached application effect")
			return nil
		}, func() error { return nil }); !errors.Is(err, database.ErrProjectSession) {
			t.Fatalf("stale session pin admitted: %v", err)
		}
		if _, err := first.SeedProjectSessionAuthority(operator, snapshot, seed, allow); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("seed restored revoked session: %v", err)
		}
		page, err = database.ReviewProjectSessionAudit(ctx, admin, snapshot.ProjectID, 0, 10)
		if err != nil || len(page.Events) != 1 || page.More {
			t.Fatalf("missing committed session audit: %+v %v", page, err)
		}
		event := page.Events[0]
		if event.PolicyRevision != snapshot.Revision || event.OperatorID != "operator:integration" ||
			event.Username != "alice" || event.Action != "suspend" || event.Revoked != "2" {
			t.Fatalf("incorrect session audit: %+v", event)
		}
		for _, statement := range []string{"SELECT count(*) FROM ", "DELETE FROM ", "UPDATE "} {
			err := first.WithinProject(auth, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				schema, _ := database.QuoteIdentifier(ns.Schema)
				query := statement + schema + `."_brain_session_audit"`
				if statement == "UPDATE " {
					query += " SET revoked=0"
				}
				_, err := tx.ExecContext(ctx, query)
				return err
			}, func() error { return nil })
			if err == nil {
				t.Fatal("runtime audit read or mutation admitted")
			}
		}
	})
}
