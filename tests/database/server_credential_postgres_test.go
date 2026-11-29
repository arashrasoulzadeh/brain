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

func verifyServerCredentials(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha, beta string) {
	t.Helper()
	caller := project.WithCaller(ctx, alpha, database.ServerCredentialPrincipal)
	other := project.WithCaller(ctx, beta, database.ServerCredentialPrincipal)
	allow := func() error { return nil }
	denied := errors.New("revoked operator permission")
	scope := []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name"}}}
	access := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
	if _, _, err := store.IssueServerCredential(project.WithCaller(ctx, alpha, "operator:integration"), scope, time.Hour, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatal("untrusted storage principal accepted")
	}
	if _, _, err := store.IssueServerCredential(caller, scope, time.Hour, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatal("credential issuance ignored guard")
	}
	first, token, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
	if err != nil || token == "" || first.Generation != 1 {
		t.Fatal("credential issuance failed", err)
	}
	names, _ := database.Names(alpha)
	schema, _ := database.QuoteIdentifier(names.Schema)
	table := schema + ".\"_brain_server_credentials\""
	var digest string
	if err := admin.QueryRowContext(ctx, "SELECT digest FROM "+table+" WHERE id=$1", first.ID).Scan(&digest); err != nil || len(digest) != 64 || strings.Contains(token, digest) {
		t.Fatal("unexpected persisted credential")
	}
	if binding, err := store.AuthenticateServerCredential(caller, token, allow); err != nil || binding != first {
		t.Fatal("credential authentication failed", err)
	}
	if _, err := store.AuthenticateServerCredential(other, token, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("cross-project token accepted", err)
	}
	if err := store.CheckServerCredential(caller, first, access, allow); err != nil {
		t.Fatal("allowed scope rejected", err)
	}
	for _, request := range []database.ServerCredentialGrant{
		{Database: "tables", Table: "items", Operation: "read", ReadColumns: []string{"name"}},
		{Database: "database", Table: "other", Operation: "read", ReadColumns: []string{"name"}},
		{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"private"}},
		{Database: "database", Table: "items", Operation: "read"},
		{Database: "database", Table: "items", Operation: "update", WriteColumns: []string{"name"}},
	} {
		if err := store.CheckServerCredential(caller, first, request, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("out-of-scope request accepted", err)
		}
	}
	second, next, err := store.RotateServerCredential(caller, first, time.Hour, allow)
	if err != nil || second.Generation != 2 || next == token {
		t.Fatal("rotation failed", err)
	}
	if _, err := store.AuthenticateServerCredential(caller, token, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("old token accepted", err)
	}
	if err := store.CheckServerCredential(caller, first, access, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("stale binding accepted", err)
	}
	if _, _, err := store.RotateServerCredential(caller, first, time.Hour, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("stale rotation accepted", err)
	}
	if err := store.RevokeServerCredential(caller, second.ID, allow); err != nil {
		t.Fatal("revocation failed", err)
	}
	if _, err := store.AuthenticateServerCredential(caller, next, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("revoked token accepted", err)
	}
	if err := store.CheckServerCredential(caller, second, access, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("revoked binding accepted", err)
	}
	expiring, secret, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET expires_at=pg_catalog.clock_timestamp()-interval '1 second' WHERE id=$1", expiring.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AuthenticateServerCredential(caller, secret, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("expired token accepted", err)
	}
	if err := store.CheckServerCredential(caller, expiring, access, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("expired binding accepted", err)
	}
}
