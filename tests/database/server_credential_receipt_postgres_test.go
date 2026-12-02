package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyServerCredentialReceipts(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	t.Run("credential_receipt_isolation", func(t *testing.T) {
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		scope := []database.ServerCredentialGrant{
			{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"name", "rank"}},
			{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id"}},
		}
		issue := func() database.ServerCredentialBinding {
			t.Helper()
			b, _, err := store.IssueServerCredential(caller, scope, time.Hour, allow)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		first, second := issue(), issue()
		digest := strings.Repeat("a", 64)
		calls := 0
		work := func(context.Context, *sql.Tx, database.Namespace) (json.RawMessage, error) {
			calls++
			return json.RawMessage(fmt.Sprintf(`{"effect":%d}`, calls)), nil
		}
		run := func(binding database.ServerCredentialBinding, operations []database.ServerCredentialGrant, key, requestDigest string, guard func() error, wantErr error, wantCalls, wantEffect int) {
			t.Helper()
			result, err := store.ReplayServerCredentialWrite(caller, binding, operations, key, requestDigest, work, guard)
			if !errors.Is(err, wantErr) || calls != wantCalls {
				t.Fatalf("receipt %s: calls=%d err=%v, want %d/%v", key, calls, err, wantCalls, wantErr)
			}
			if wantErr != nil {
				if result != nil {
					t.Fatal("denied receipt leaked response")
				}
				return
			}
			var decoded struct {
				Effect int `json:"effect"`
			}
			if err := json.Unmarshal(result, &decoded); err != nil || decoded.Effect != wantEffect {
				t.Fatalf("wrong receipt effect: %d, %v", decoded.Effect, err)
			}
		}
		run(first, scope, "retry", digest, allow, nil, 1, 1)
		reordered := []database.ServerCredentialGrant{scope[1],
			{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"rank"}},
			{Database: "database", Table: "items", Operation: "update", WriteColumns: []string{"name"}},
		}
		run(first, reordered, "retry", digest, allow, nil, 1, 1)
		run(second, scope, "retry", digest, allow, nil, 2, 2)
		run(first, scope, "retry", strings.Repeat("b", 64), allow, database.ErrIdempotency, 2, 0)
		run(first, scope[:1], "retry", digest, allow, database.ErrIdempotency, 2, 0)
		outside := append(append([]database.ServerCredentialGrant{}, scope...), database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"amount"}})
		run(first, outside, "retry", digest, allow, database.ErrServerCredential, 2, 0)
		rotated, _, err := store.RotateServerCredential(caller, first, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		run(first, scope, "retry", digest, allow, database.ErrServerCredential, 2, 0)
		run(rotated, scope, "retry", digest, allow, database.ErrIdempotency, 2, 0)
		run(rotated, scope, "new", digest, allow, nil, 3, 3)
		denied := errors.New("broker denied receipt commit")
		denyCommit := func() func() error {
			guards := 0
			return func() error {
				guards++
				if guards == 2 {
					return denied
				}
				return nil
			}
		}
		run(rotated, scope, "new", digest, denyCommit(), denied, 3, 0)
		run(rotated, scope, "rollback", digest, denyCommit(), denied, 4, 0)
		run(rotated, scope, "rollback", digest, allow, nil, 5, 5)
		run(rotated, scope, "bad key", digest, allow, database.ErrIdempotency, 5, 0)
		run(rotated, scope, "valid", "bad", allow, database.ErrIdempotency, 5, 0)
		run(rotated, scope[1:], "read", digest, allow, database.ErrServerCredential, 5, 0)
		run(rotated, nil, "empty", digest, allow, database.ErrServerCredential, 5, 0)
		if err := store.RevokeServerCredential(caller, rotated.ID, allow); err != nil {
			t.Fatal(err)
		}
		run(rotated, scope, "new", digest, allow, database.ErrServerCredential, 5, 0)
		ns, err := database.Names(projectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := database.QuoteIdentifier(ns.Schema)
		if err != nil {
			t.Fatal(err)
		}
		var rows int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_idempotency" WHERE actor_id=$1 AND operation='credential.write.v1' AND resource IN ($2,$3)`, database.ServerCredentialPrincipal, first.ID, second.ID).Scan(&rows); err != nil || rows != 4 {
			t.Fatalf("unexpected credential receipts: %d, %v", rows, err)
		}
	})
}
