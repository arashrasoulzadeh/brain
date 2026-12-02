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

func verifyServerCredentialFence(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	t.Run("server_credential_fence", func(t *testing.T) {
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
		allow := func() error { return nil }
		binding, _, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{grant}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		ns, err := database.Names(projectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := database.QuoteIdentifier(ns.Schema)
		if err != nil {
			t.Fatal(err)
		}
		credentials := schema + `."_brain_server_credentials"`
		journal := schema + `."_brain_idempotency"`
		// A second connection cannot acquire the conflicting row lock
		// while the host's admitted work or commit guard is running.
		assertLocked := func() error {
			var id string
			err := admin.QueryRowContext(ctx, "SELECT id FROM "+credentials+" WHERE id=$1 FOR UPDATE NOWAIT", binding.ID).Scan(&id)
			var state interface{ SQLState() string }
			if !errors.As(err, &state) || state.SQLState() != "55P03" {
				t.Errorf("credential row was not locked: %v", err)
				return errors.New("credential fence missing")
			}
			return nil
		}
		denied := errors.New("broker denied commit")
		for _, tc := range []struct {
			name string
			deny bool
		}{
			{"commit", false},
			{"rollback", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				key := "fence-" + tc.name + "-" + binding.ID
				guards, calls := 0, 0
				guard := func() error {
					guards++
					if guards == 2 {
						if err := assertLocked(); err != nil {
							return err
						}
						if tc.deny {
							return denied
						}
					}
					return nil
				}
				err := store.WithinServerCredentialFence(caller, binding, grant, func(ctx context.Context, tx *sql.Tx, got database.Namespace) error {
					calls++
					if got != ns {
						t.Fatal("foreign transaction namespace")
					}
					if err := assertLocked(); err != nil {
						return err
					}
					// A synthetic journal effect proves that the same SQL
					// transaction commits or rolls back with the fence.
					_, err := database.ReplayWrite(ctx, tx, got, database.ServerCredentialPrincipal, "credential.fence.test", "items", key, strings.Repeat("a", 64), func() (json.RawMessage, error) {
						return json.RawMessage(`{"accepted":true}`), nil
					})
					return err
				}, guard)
				var want error
				wantRows := 1
				if tc.deny {
					want, wantRows = denied, 0
				}
				if !errors.Is(err, want) || calls != 1 || guards != 2 {
					t.Fatalf("fence work: calls=%d guards=%d err=%v", calls, guards, err)
				}
				var rows int
				if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+journal+" WHERE actor_id=$1 AND retry_key=$2", database.ServerCredentialPrincipal, key).Scan(&rows); err != nil || rows != wantRows {
					t.Fatalf("unexpected journal effect count %d: %v", rows, err)
				}
			})
		}
		if err := store.RevokeServerCredential(caller, binding.ID, allow); err != nil {
			t.Fatal("revocation after fence release failed", err)
		}
		err = store.WithinServerCredentialFence(caller, binding, grant, func(context.Context, *sql.Tx, database.Namespace) error {
			t.Fatal("revoked credential reached transaction work")
			return nil
		}, allow)
		if !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("revoked credential fence: %v", err)
		}
	})
}
