package database_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyServerCredentialIsolation(t *testing.T, ctx context.Context, admin *sql.DB, runtimeURL url.URL, config database.PoolConfig, projectID string) {
	t.Helper()
	t.Run("server_credential_isolation", func(t *testing.T) {
		params := runtimeURL.Query()
		params.Set("default_transaction_isolation", "repeatable read")
		runtimeURL.RawQuery = params.Encode()
		pool, err := database.OpenPool(ctx, runtimeURL.String(), config)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		var isolation string
		if err := pool.QueryRowContext(ctx, "SHOW default_transaction_isolation").Scan(&isolation); err != nil || isolation != "repeatable read" {
			t.Fatalf("unexpected pool isolation: %q, %v", isolation, err)
		}
		store, err := database.NewStore(pool, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		allow := func() error { return nil }
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
		ns, err := database.Names(projectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := database.QuoteIdentifier(ns.Schema)
		if err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{"authenticate", "check"} {
			t.Run(method, func(t *testing.T) {
				binding, bearer, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{grant}, time.Hour, allow)
				if err != nil {
					t.Fatal(err)
				}
				calls := 0
				guard := func() error {
					calls++
					if calls == 2 {
						_, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_server_credentials" SET revoked=true WHERE id=$1`, binding.ID)
						return err
					}
					return nil
				}
				if method == "authenticate" {
					var got database.ServerCredentialBinding
					got, err = store.AuthenticateServerCredential(caller, bearer, guard)
					if got != (database.ServerCredentialBinding{}) {
						t.Fatal("revoked credential escaped authentication")
					}
				} else {
					err = store.CheckServerCredential(caller, binding, grant, guard)
				}
				if calls != 2 || !errors.Is(err, database.ErrServerCredential) {
					t.Fatalf("stale snapshot admitted: calls=%d err=%v", calls, err)
				}
			})
		}
		err = store.WithinProject(project.WithCaller(ctx, projectID, "operator:integration"), true, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
			return tx.QueryRowContext(ctx, "SHOW transaction_isolation").Scan(&isolation)
		}, allow)
		if err != nil || isolation != "repeatable read" {
			t.Fatalf("ordinary transaction isolation changed: %q, %v", isolation, err)
		}
	})
}
