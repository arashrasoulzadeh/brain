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
	t.Run("corrupt_durable_scope", func(t *testing.T) {
		var original string
		if err := admin.QueryRowContext(ctx, "SELECT scope::text FROM "+table+" WHERE id=$1", first.ID).Scan(&original); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET scope=$2::jsonb WHERE id=$1", first.ID, original); err != nil {
				t.Errorf("restore credential scope: %v", err)
			}
		}()
		// All fixtures satisfy the database's array constraint, but none is
		// an admissible host grant. A valid grant in a corrupt scope must
		// never authorize even its own columns.
		const valid = `{"database":"database","table":"items","operation":"read","read_columns":["id","name"]}`
		for _, corrupt := range []string{
			`[]`,
			`[1]`,
			`[` + valid + `,` + valid + `]`,
			`[{"database":"database","table":"items","operation":"read","read_columns":["name"],"unexpected":true}]`,
			`[{"database":"database","table":"items","operation":"read","READ_COLUMNS":["name"]}]`,
			`[{"database":"database","table":"items","operation":"read","read_columns":["name"],"READ_COLUMNS":["name"]}]`,
			`[` + valid + `,{"database":"database","table":"other","operation":"read","read_columns":[]}]`,
		} {
			if _, err := admin.ExecContext(ctx, "UPDATE "+table+" SET scope=$2::jsonb WHERE id=$1", first.ID, corrupt); err != nil {
				t.Fatal(err)
			}
			if err := store.CheckServerCredential(caller, first, access, allow); !errors.Is(err, database.ErrServerCredential) {
				t.Fatalf("corrupt stored scope admitted: %v", err)
			}
		}
	})
	if err := store.CheckServerCredential(caller, first, access, allow); err != nil {
		t.Fatal("restored scope not usable", err)
	}
	t.Run("storage_privilege_loss", func(t *testing.T) {
		runtime, err := database.QuoteIdentifier(names.Runtime)
		if err != nil {
			t.Fatal(err)
		}
		// Exercise real PostgreSQL permission failures without removing
		// the role or changing the project namespace.
		if _, err := admin.ExecContext(ctx, "REVOKE SELECT, INSERT ON "+table+" FROM "+runtime); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := admin.ExecContext(ctx, "GRANT SELECT, INSERT ON "+table+" TO "+runtime); err != nil {
				t.Errorf("restore credential storage privileges: %v", err)
			}
		}()
		if got, bearer, err := store.IssueServerCredential(caller, scope, time.Hour, allow); got != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, database.ErrUnavailable) {
			t.Fatalf("unavailable storage returned issued credential: %v", err)
		}
		if got, err := store.AuthenticateServerCredential(caller, token, allow); got != (database.ServerCredentialBinding{}) || !errors.Is(err, database.ErrUnavailable) {
			t.Fatalf("unavailable storage returned authenticated credential: %v", err)
		}
		if err := store.CheckServerCredential(caller, first, access, allow); !errors.Is(err, database.ErrUnavailable) {
			t.Fatalf("unavailable storage authorized credential: %v", err)
		}
		if got, bearer, err := store.RotateServerCredential(caller, first, time.Hour, allow); got != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, database.ErrUnavailable) {
			t.Fatalf("unavailable storage returned rotated credential: %v", err)
		}
		if err := store.RevokeServerCredential(caller, first.ID, allow); !errors.Is(err, database.ErrUnavailable) {
			t.Fatalf("unavailable storage reported revocation: %v", err)
		}
	})
	if got, err := store.AuthenticateServerCredential(caller, token, allow); err != nil || got != first {
		t.Fatal("failed credential operations altered the original generation", err)
	}
	// The operator guard must remain valid through the commit, not merely
	// at admission. A rejected rotation must never disclose its new bearer
	// or invalidate the existing generation.
	commitDenied := func() func() error {
		calls := 0
		return func() error {
			calls++
			if calls > 1 {
				return denied
			}
			return nil
		}
	}
	var before int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if binding, bearer, err := store.IssueServerCredential(caller, scope, time.Hour, commitDenied()); binding != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, denied) {
		t.Fatal("rejected issuance returned credentials")
	}
	var after int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&after); err != nil || after != before {
		t.Fatal("rejected issuance persisted a credential", err)
	}
	if binding, bearer, err := store.RotateServerCredential(caller, first, time.Hour, commitDenied()); binding != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, denied) {
		t.Fatal("rejected rotation returned credentials")
	}
	if err := store.RevokeServerCredential(caller, first.ID, commitDenied()); !errors.Is(err, denied) {
		t.Fatal("revocation ignored commit guard", err)
	}
	if binding, err := store.AuthenticateServerCredential(caller, token, allow); err != nil || binding != first {
		t.Fatal("rejected changes altered original credential", err)
	}
	if binding, err := store.AuthenticateServerCredential(caller, token, commitDenied()); binding != (database.ServerCredentialBinding{}) || !errors.Is(err, denied) {
		t.Fatal("rejected authentication returned a binding")
	}
	if err := store.CheckServerCredential(caller, first, access, commitDenied()); !errors.Is(err, denied) {
		t.Fatal("scope check ignored commit guard", err)
	}
	t.Run("credential_change_at_commit", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			change string
			check  bool
		}{
			{"authenticate_revoked", "revoked=true", false},
			{"authenticate_rotated", "generation=generation+1,digest=repeat('0',64)", false},
			{"authenticate_expired", "expires_at=pg_catalog.clock_timestamp()-interval '1 second'", false},
			{"check_revoked", "revoked=true", true},
			{"check_rotated", "generation=generation+1", true},
			{"check_expired", "expires_at=pg_catalog.clock_timestamp()-interval '1 second'", true},
			{"check_scope_changed", "scope='[]'::jsonb", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				binding, bearer, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
				if err != nil {
					t.Fatal(err)
				}
				calls := 0
				guard := func() error {
					calls++
					if calls == 2 {
						// A separate database connection commits a change
						// after the initial credential query has completed.
						_, err := admin.ExecContext(ctx, "UPDATE "+table+" SET "+tc.change+" WHERE id=$1", binding.ID)
						return err
					}
					return nil
				}
				if tc.check {
					err = store.CheckServerCredential(caller, binding, access, guard)
				} else {
					var got database.ServerCredentialBinding
					got, err = store.AuthenticateServerCredential(caller, bearer, guard)
					if got != (database.ServerCredentialBinding{}) {
						t.Fatal("stale credential binding escaped")
					}
				}
				if calls != 2 || !errors.Is(err, database.ErrServerCredential) {
					t.Fatalf("credential change was not fenced: calls=%d err=%v", calls, err)
				}
			})
		}
	})
	if _, err := store.AuthenticateServerCredential(caller, first.ID+"."+strings.Repeat("0", 64), allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("incorrect bearer accepted", err)
	}
	if err := store.RevokeServerCredential(caller, strings.Repeat("0", 32), allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("missing credential revoked", err)
	}
	write := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"name"}}
	writer, _, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{write}, time.Hour, allow)
	if err != nil {
		t.Fatal("write credential issuance failed", err)
	}
	if err := store.CheckServerCredential(caller, writer, write, allow); err != nil {
		t.Fatal("write footprint denied", err)
	}
	write.WriteColumns = []string{"private"}
	if err := store.CheckServerCredential(caller, writer, write, allow); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("ungranted write column accepted", err)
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
	// Even a raw statement under the host's runtime role cannot resurrect a
	// tombstone or bypass the generation transition. Superuser corruption
	// fixtures above remain deliberately outside the runtime trust boundary.
	for _, attempt := range []struct {
		id     string
		change string
	}{
		{second.ID, "revoked=false"},
		{second.ID, "generation=generation+1,digest=repeat('a',64),revoked=false"},
		{writer.ID, "generation=generation+2,digest=repeat('a',64)"},
		{writer.ID, "digest=repeat('b',64)"},
		{writer.ID, "expires_at=pg_catalog.clock_timestamp()+interval '1 year'"},
		{writer.ID, "generation=generation+1,digest=repeat('c',64),revoked=true"},
	} {
		err := store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
			_, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+attempt.change+" WHERE id=$1", attempt.id)
			return err
		}, allow)
		var state interface{ SQLState() string }
		if !errors.As(err, &state) || state.SQLState() != "23514" {
			t.Fatalf("invalid runtime credential transition: %v", err)
		}
	}
	if err := store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" (id,digest,generation,scope,expires_at) VALUES (repeat('f',32),repeat('a',64),2,'[]'::jsonb,pg_catalog.clock_timestamp()+interval '1 hour')")
		return err
	}, allow); err == nil {
		t.Fatal("runtime inserted a noninitial credential generation")
	}
	if err := store.CheckServerCredential(caller, writer, database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"name"}}, allow); err != nil {
		t.Fatalf("invalid transition altered live credential: %v", err)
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
	verifyServerCredentialFence(t, ctx, admin, store, alpha)
}

func TestServerCredentialRejectsInvalidAdmission(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
	guard := func() error {
		t.Fatal("invalid credential request reached authorization")
		return nil
	}
	read := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
	for _, scope := range [][]database.ServerCredentialGrant{
		nil,
		make([]database.ServerCredentialGrant, 129),
		{read, read},
		{{Database: "unknown", Table: "items", Operation: "read", ReadColumns: []string{"name"}}},
		{{Database: "database", Table: "_brain_private", Operation: "read", ReadColumns: []string{"name"}}},
		{{Database: "database", Table: "items", Operation: "unknown"}},
		{{Database: "database", Table: "items", Operation: "insert"}},
		{{Database: "database", Table: "items", Operation: "delete", WriteColumns: []string{"name"}}},
		{{Database: "database", Table: "items", Operation: "read", ReadColumns: make([]string, 129)}},
		{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name", "name"}}},
		{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"bad.column"}}},
		{{Database: "database", Table: "items", Operation: "update", WriteColumns: []string{"id"}}},
		{{Database: "database", Table: "items", Operation: "update", WriteColumns: []string{"_brain_version"}}},
	} {
		if binding, bearer, err := store.IssueServerCredential(ctx, scope, time.Hour, guard); binding != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("invalid scope admitted", err)
		}
	}
	for _, ttl := range []time.Duration{0, time.Second + time.Nanosecond, 91 * 24 * time.Hour} {
		if binding, bearer, err := store.IssueServerCredential(ctx, []database.ServerCredentialGrant{read}, ttl, guard); binding != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("invalid TTL admitted", err)
		}
	}
	id := strings.Repeat("a", 32)
	for _, token := range []string{"bad", id + ".short", strings.ToUpper(id) + "." + strings.Repeat("a", 64), id + "." + strings.Repeat("z", 64)} {
		if binding, err := store.AuthenticateServerCredential(ctx, token, guard); binding != (database.ServerCredentialBinding{}) || !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("malformed bearer admitted", err)
		}
	}
	for _, binding := range []database.ServerCredentialBinding{
		{ProjectID: "beta", ID: id, Generation: 1},
		{ProjectID: "alpha", ID: id, Generation: 0},
		{ProjectID: "alpha", ID: "bad", Generation: 1},
	} {
		if err := store.CheckServerCredential(ctx, binding, read, guard); !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("invalid binding admitted", err)
		}
		if result, bearer, err := store.RotateServerCredential(ctx, binding, time.Hour, guard); result != (database.ServerCredentialBinding{}) || bearer != "" || !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("invalid rotation admitted", err)
		}
	}
	if err := store.RevokeServerCredential(ctx, "bad", guard); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal("invalid revocation admitted", err)
	}
}
