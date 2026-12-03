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

func verifyCompiledServerCredentialCommand(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	verifyCompiledServerCredentialReceipt(t, ctx, store, projectID)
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
		result, err := store.ReadCompiledServerCredentialCommand(caller, binding, "records.list", payload, allow)
		var page struct {
			Table string            `json:"table"`
			Rows  []json.RawMessage `json:"rows"`
		}
		if err != nil || json.Unmarshal(result, &page) != nil || page.Table != "items" || page.Rows == nil || len(page.Rows) != 0 {
			t.Fatalf("unexpected bounded read: %s, %v", result, err)
		}
		if result, err := store.ReadCompiledServerCredentialCommand(caller, binding, "records.list", []byte(`{"table":"items"}`), allow); !errors.Is(err, database.ErrServerCredential) || result != nil {
			t.Fatalf("ungranted projection returned a result: %v", err)
		}
		deniedRead := errors.New("read commit denied")
		readGuards := 0
		if result, err := store.ReadCompiledServerCredentialCommand(caller, binding, "records.list", payload, func() error {
			readGuards++
			if readGuards == 2 {
				return deniedRead
			}
			return nil
		}); !errors.Is(err, deniedRead) || result != nil || readGuards != 2 {
			t.Fatalf("read result escaped commit authorization: %v", err)
		}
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
		// Ungranted tables must be indistinguishable, regardless of whether
		// they exist or are reserved internal relations.
		for _, table := range []string{"missing_table", "_brain_server_credentials", "_brain_idempotency"} {
			body := []byte(`{"table":"` + table + `","columns":["name"]}`)
			if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.list", body, work, allow); !errors.Is(err, database.ErrServerCredential) || calls != 1 {
				t.Fatalf("ungranted relation leaked catalog status: %v", err)
			}
		}
		if result, err := store.ReplayCompiledServerCredentialWrite(caller, binding, "records.insert", []byte(`{"table":"items","fields":{"unknown":"value"},"idempotency_key":"denied"}`), func(context.Context, *sql.Tx, database.Namespace, database.Statement) (json.RawMessage, error) {
			t.Fatal("ungranted operation reached execution")
			return nil, nil
		}, allow); !errors.Is(err, database.ErrServerCredential) || result != nil {
			t.Fatalf("ungranted mutation leaked catalog validation: %v", err)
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

func verifyCompiledServerCredentialReceipt(t *testing.T, ctx context.Context, store *database.Store, projectID string) {
	t.Helper()
	t.Run("compiled_credential_receipt", func(t *testing.T) {
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		scope := []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "insert", ReadColumns: []string{"id", database.VersionColumn}, WriteColumns: []string{"name"}}}
		binding, _, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		payload := []byte(`{"table":"items","fields":{"name":"first"},"idempotency_key":"compiled-retry"}`)
		if result, err := store.WriteCompiledServerCredentialCommand(caller, binding, "records.insert", payload, allow); err == nil || result != nil {
			t.Fatalf("credential bypassed application row policy: %s, %v", result, err)
		}
		if err := store.WithinCompiledServerCredentialCommand(caller, binding, "records.insert", payload, func(context.Context, *sql.Tx, database.Namespace, database.Statement) error {
			t.Fatal("mutation reached the non-receipt path")
			return nil
		}, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("mutation without receipt admitted: %v", err)
		}
		calls := 0
		// This fixture verifies receipt behavior only. Application rows
		// remain inaccessible to the host credential principal.
		work := func(_ context.Context, _ *sql.Tx, _ database.Namespace, statement database.Statement) (json.RawMessage, error) {
			calls++
			if !strings.HasPrefix(statement.SQL, "INSERT INTO ") || len(statement.Args) != 1 {
				t.Fatal("unexpected compiled mutation")
			}
			return json.RawMessage(`{"accepted":true}`), nil
		}
		run := func(binding database.ServerCredentialBinding, body []byte, guard func() error, want error, wantCalls int) {
			t.Helper()
			result, err := store.ReplayCompiledServerCredentialWrite(caller, binding, "records.insert", body, work, guard)
			if !errors.Is(err, want) || calls != wantCalls || (want != nil && result != nil) || (want == nil && !json.Valid(result)) {
				t.Fatalf("compiled receipt: calls=%d want=%d err=%v want=%v", calls, wantCalls, err, want)
			}
		}
		run(binding, payload, allow, nil, 1)
		run(binding, payload, allow, nil, 1)
		run(binding, []byte(`{"table":"items","fields":{"name":"changed"},"idempotency_key":"compiled-retry"}`), allow, database.ErrIdempotency, 1)
		run(binding, []byte(`{"table":"items","fields":{"rank":3},"idempotency_key":"compiled-retry"}`), allow, database.ErrServerCredential, 1)
		rollback := []byte(`{"table":"items","fields":{"name":"first"},"idempotency_key":"compiled-rollback"}`)
		denied := errors.New("commit denied")
		guards := 0
		run(binding, rollback, func() error {
			guards++
			if guards == 2 {
				return denied
			}
			return nil
		}, denied, 2)
		run(binding, rollback, allow, nil, 3)
		rotated, _, err := store.RotateServerCredential(caller, binding, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		run(binding, payload, allow, database.ErrServerCredential, 3)
		run(rotated, payload, allow, database.ErrIdempotency, 3)
		if err := store.RevokeServerCredential(caller, rotated.ID, allow); err != nil {
			t.Fatal(err)
		}
		run(rotated, rollback, allow, database.ErrServerCredential, 3)
	})
}
