package database_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyPersistedSessionBinding(t *testing.T, ctx context.Context, admin *sql.DB, first, second *database.Store, snapshot database.ProjectPolicySnapshot, binding database.ProjectSessionBinding, digest string, originalExpiry int64) {
	t.Helper()
	t.Run("persisted_session_binding", func(t *testing.T) {
		allow := func(database.ProjectPolicySnapshot) error { return nil }
		commit := func() error { return nil }
		pin := func(b database.ProjectSessionBinding) context.Context {
			t.Helper()
			caller := project.WithCaller(ctx, b.ProjectID, b.ActorID())
			pinned, err := database.WithPinnedProjectSession(caller, b)
			if err != nil {
				t.Fatal(err)
			}
			pinned, err = database.WithPinnedProjectPolicy(pinned, snapshot, allow)
			if err != nil {
				t.Fatal(err)
			}
			return pinned
		}
		assertRejected := func(pinned context.Context) {
			t.Helper()
			if err := first.WithinProject(pinned, false, func(context.Context, *sql.Tx, database.Namespace) error {
				t.Fatal("mismatched persisted session reached application work")
				return nil
			}, commit); !errors.Is(err, database.ErrProjectSession) {
				t.Fatalf("mismatched persisted session admitted: %v", err)
			}
		}
		// Changing the exported username does not change the private digest.
		// Even a context consistent with the altered fields must be denied
		// against the persisted binding, rather than authorize another user.
		altered := binding
		altered.Username = "bob"
		assertRejected(pin(altered))

		pinned := pin(binding)
		if nested, err := database.WithPinnedProjectSession(pinned, binding); nested != nil || !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("existing session pin replaced: %v", err)
		}
		ns, err := database.Names(snapshot.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := database.QuoteIdentifier(ns.Schema)
		if err != nil {
			t.Fatal(err)
		}
		table := schema + `."_brain_access_sessions"`
		setExpiry := func(expiry int64) {
			t.Helper()
			result, err := admin.ExecContext(ctx, "UPDATE "+table+" SET expires_at_ms=$1 WHERE digest=$2", expiry, digest)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				t.Fatalf("session expiry fixture: %d %v", n, err)
			}
		}
		// Change only the disposable fixture's expiry, keeping it live.
		// An old binding cannot silently adopt the changed expiry; a new
		// authentication must read the authoritative persisted value.
		setExpiry(originalExpiry + 60000)
		defer setExpiry(originalExpiry)
		assertRejected(pinned)
		auth := project.WithCaller(ctx, snapshot.ProjectID, database.ProjectSessionPrincipal)
		fresh, err := second.AuthenticateProjectSession(auth, snapshot, digest, allow)
		if err != nil || fresh == binding || fresh.ActorID() != binding.ActorID() {
			t.Fatalf("fresh session binding unavailable: %v", err)
		}
		called := false
		if err := first.WithinProject(pin(fresh), false, func(context.Context, *sql.Tx, database.Namespace) error {
			called = true
			return nil
		}, commit); err != nil || !called {
			t.Fatalf("fresh session binding rejected: %v", err)
		}
	})
}
