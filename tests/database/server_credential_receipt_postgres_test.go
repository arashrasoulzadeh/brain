package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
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
		audit := schema + `."_brain_server_credential_audit"`
		var events string
		if err := admin.QueryRowContext(ctx, "SELECT string_agg(action||':'||generation::text,',' ORDER BY sequence) FROM "+audit+" WHERE credential_id=$1", first.ID).Scan(&events); err != nil || events != "issue:1,rotate:2,revoke:2" {
			t.Fatalf("credential lifecycle audit: %q, %v", events, err)
		}
		page, err := database.ReviewServerCredentialAudit(ctx, admin, projectID, first.ID, 0, 2)
		if err != nil || len(page.Events) != 2 || !page.More || page.Events[0].Action != "issue" || page.Events[1].Action != "rotate" {
			t.Fatalf("credential audit first page: %+v, %v", page, err)
		}
		cursor, err := strconv.ParseInt(page.Next, 10, 64)
		if err != nil || cursor <= 0 {
			t.Fatalf("invalid audit cursor: %s, %v", page.Next, err)
		}
		page, err = database.ReviewServerCredentialAudit(ctx, admin, projectID, first.ID, cursor, 2)
		if err != nil || len(page.Events) != 1 || page.More || page.Events[0].Action != "revoke" || page.Events[0].CredentialID != first.ID || page.Events[0].Generation != "2" {
			t.Fatalf("credential audit last page: %+v, %v", page, err)
		}
		foreign, err := database.ReviewServerCredentialAudit(ctx, admin, projectID, strings.Repeat("0", 32), 0, 2)
		if err != nil || len(foreign.Events) != 0 || foreign.More || foreign.Next != "0" {
			t.Fatalf("unknown credential audit: %+v, %v", foreign, err)
		}
		// Inventory may include credentials created by other subtests; walk
		// bounded pages and find the two logical credentials by identifier.
		found := map[string]database.ServerCredentialMetadata{}
		after := ""
		for {
			inventory, err := database.ReviewServerCredentialInventory(ctx, admin, projectID, after, 1)
			if err != nil || len(inventory.Credentials) > 1 {
				t.Fatalf("credential inventory: %+v, %v", inventory, err)
			}
			for _, item := range inventory.Credentials {
				if item.ID <= after {
					t.Fatalf("inventory repeated cursor: %s", item.ID)
				}
				found[item.ID] = item
			}
			if !inventory.More {
				break
			}
			if inventory.Next <= after {
				t.Fatal("inventory did not advance")
			}
			after = inventory.Next
		}
		if found[first.ID].Status != "revoked" || found[first.ID].Generation != "2" || found[second.ID].Status != "active" || found[second.ID].Generation != "1" {
			t.Fatalf("credential inventory lifecycle state: %+v", found)
		}
		// A denied credential mutation must roll back its audit too.
		if _, _, err := store.RotateServerCredential(caller, second, time.Hour, denyCommit()); !errors.Is(err, denied) {
			t.Fatalf("denied rotation: %v", err)
		}
		if err := admin.QueryRowContext(ctx, "SELECT string_agg(action||':'||generation::text,',' ORDER BY sequence) FROM "+audit+" WHERE credential_id=$1", second.ID).Scan(&events); err != nil || events != "issue:1" {
			t.Fatalf("denied rotation left audit: %q, %v", events, err)
		}
		// Emergency revocation must reject a stale generation, retain a
		// live credential on denial, and audit a successful revoke once.
		third := issue()
		replacement, _, err := store.RotateServerCredential(caller, third, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.RevokeOfflineServerCredential(ctx, admin, projectID, third.ID, third.Generation); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("stale emergency revocation: %v", err)
		}
		if err := store.CheckServerCredential(caller, replacement, scope[1], allow); err != nil {
			t.Fatalf("stale confirmation affected replacement: %v", err)
		}
		for range 2 {
			if err := database.RevokeOfflineServerCredential(ctx, admin, projectID, replacement.ID, replacement.Generation); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.CheckServerCredential(caller, replacement, scope[1], allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("emergency revocation did not fence credential: %v", err)
		}
		if err := admin.QueryRowContext(ctx, "SELECT string_agg(action||':'||generation::text,',' ORDER BY sequence) FROM "+audit+" WHERE credential_id=$1", third.ID).Scan(&events); err != nil || events != "issue:1,rotate:2,revoke:2" {
			t.Fatalf("emergency revocation audit: %q, %v", events, err)
		}
		if err := store.RevokeServerCredential(caller, first.ID, allow); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+audit+" WHERE credential_id=$1 AND action='revoke'", first.ID).Scan(&rows); err != nil || rows != 1 {
			t.Fatalf("duplicate revocation audit: %d, %v", rows, err)
		}
		for _, statement := range []string{"SELECT count(*) FROM " + audit, "DELETE FROM " + audit} {
			if err := store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
				_, err := tx.ExecContext(ctx, statement)
				return err
			}, allow); err == nil {
				t.Fatal("runtime gained audit access")
			}
		}
		journal := schema + `."_brain_idempotency"`
		if _, err := admin.ExecContext(ctx, "UPDATE "+journal+" SET created_at=pg_catalog.clock_timestamp()-interval '31 days' WHERE actor_id=$1 AND operation='credential.write.v1' AND resource IN ($2,$3) AND retry_key IN ('retry','new')", database.ServerCredentialPrincipal, first.ID, second.ID); err != nil {
			t.Fatal(err)
		}
		for _, limit := range []int{0, 1001} {
			if count, err := database.ReclaimRevokedServerCredentialReceipts(ctx, admin, projectID, limit); !errors.Is(err, database.ErrQuery) || count != 0 {
				t.Fatalf("invalid cleanup limit: %d, %v", count, err)
			}
		}
		for _, want := range []int64{1, 1, 0} {
			if count, err := database.ReclaimRevokedServerCredentialReceipts(ctx, admin, projectID, 1); err != nil || count != want {
				t.Fatalf("bounded receipt reclamation: %d, %v, want %d", count, err, want)
			}
		}
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+journal+" WHERE actor_id=$1 AND operation='credential.write.v1' AND resource IN ($2,$3)", database.ServerCredentialPrincipal, first.ID, second.ID).Scan(&rows); err != nil || rows != 2 {
			t.Fatalf("recent or live credential receipts removed: %d, %v", rows, err)
		}
		run(second, scope, "retry", digest, allow, nil, 5, 2)
		run(rotated, scope, "new", digest, allow, database.ErrServerCredential, 5, 0)
		if _, _, err := store.RotateServerCredential(caller, rotated, time.Hour, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatal("retired credential resurrected", err)
		}
		if err := store.WithinProject(caller, false, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM "+journal+" WHERE resource=$1", second.ID)
			return err
		}, allow); err == nil {
			t.Fatal("runtime acquired receipt deletion privileges")
		}
	})
}
