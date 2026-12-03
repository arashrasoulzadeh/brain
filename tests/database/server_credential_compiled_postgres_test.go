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

func verifyCompiledServerCredentialCommand(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	t.Run("compiled_credential_fence", func(t *testing.T) {
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		scope := []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name"}}}
		binding, _, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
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
		payload := []byte(`{"table":"items","columns":["name"]}`)
		calls := 0
		work := func(ctx context.Context, tx *sql.Tx, got database.Namespace, statement database.Statement) error {
			calls++
			if got != ns || !strings.Contains(statement.SQL, `SELECT "name", "id" FROM `+schema+`."items"`) {
				t.Fatal("unexpected compiled statement")
			}
			var id string
			err := admin.QueryRowContext(ctx, "SELECT id FROM "+schema+`."_brain_server_credentials" WHERE id=$1 FOR UPDATE NOWAIT`, binding.ID).Scan(&id)
			var state interface{ SQLState() string }
			if !errors.As(err, &state) || state.SQLState() != "55P03" {
				t.Fatalf("credential not fenced during compiled work: %v", err)
			}
			// Execute only the trusted compiled statement; no application
			// row-access policy is added by the credential compiler.
			_, err = database.ExecuteRows(ctx, tx, statement, 26)
			return err
		}
		if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", payload, work, allow); err != nil || calls != 1 {
			t.Fatalf("compiled command: calls=%d err=%v", calls, err)
		}
		for _, body := range []string{
			`{"table":"items"}`,
			`{"table":"items","columns":["name"],"filters":[{"column":"rank","operator":"eq","value":1}]}`,
			`{"table":"items","columns":["name"],"order_by":[{"column":"rank","direction":"asc"}]}`,
		} {
			if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", []byte(body), work, allow); !errors.Is(err, database.ErrServerCredential) || calls != 1 {
				t.Fatalf("ungranted command executed: %v", err)
			}
		}
		if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", []byte(`{"projectId":"foreign","table":"items","columns":["name"]}`), work, allow); !errors.Is(err, database.ErrScopeRequired) || calls != 1 {
			t.Fatalf("payload identity admitted: %v", err)
		}
		denied := errors.New("broker denied compiled commit")
		guards := 0
		if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", payload, work, func() error {
			guards++
			if guards == 2 {
				return denied
			}
			return nil
		}); !errors.Is(err, denied) || calls != 2 || guards != 2 {
			t.Fatalf("commit authorization not enforced: %v", err)
		}
		if err := store.RevokeServerCredential(caller, binding.ID, allow); err != nil {
			t.Fatal(err)
		}
		if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", payload, work, allow); !errors.Is(err, database.ErrServerCredential) || calls != 2 {
			t.Fatalf("revoked credential executed: %v", err)
		}
	})
}
