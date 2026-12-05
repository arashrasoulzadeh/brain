package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyPrincipalMatrixAndPoolIsolation(t *testing.T, ctx context.Context, admin *sql.DB, runtimeURL url.URL, alpha, beta string) {
	t.Helper()
	t.Run("single_connection_pool_isolation_and_server_credential_batches", func(t *testing.T) {
		allow := func() error { return nil }
		// Force ALL queries onto a single physical PostgreSQL backend connection
		// to prove zero GUC, role, or session leakage across projects/principals.
		singleCfg := database.PoolConfig{MaxOpen: 1, MaxIdle: 1, MaxLifetime: time.Minute, IdleTimeout: time.Minute}
		singlePool, err := database.OpenPool(ctx, runtimeURL.String(), singleCfg)
		if err != nil {
			t.Fatal(err)
		}
		defer singlePool.Close()
		singleStore, err := database.NewStore(singlePool, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}

		// Create a private server-writable table in alpha for batch credential tests.
		batchTbl := database.TableDefinition{
			Name:    "sc_batch_items",
			Columns: []database.ColumnDefinition{{Name: "label", Type: "string"}, {Name: "rank", Type: "integer"}},
		}
		if err := database.ApplyTableDefinition(ctx, admin, alpha, batchTbl); err != nil {
			t.Fatal(err)
		}
		rev, _ := database.ReviewSchema(ctx, admin, alpha, batchTbl.Name)
		if _, err := database.ApplyMigration(ctx, admin, alpha, database.MigrationDefinition{
			ID: "sc-batch-expose", Version: 1, Table: batchTbl.Name, ExpectedFingerprint: rev.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private", ServerReads: true, ServerWrites: []string{"insert", "update", "delete"}},
		}, "apply"); err != nil {
			t.Fatal(err)
		}

		// Cycle through every principal type across alpha & beta on the single connection,
		// including a rolled-back transaction that sets server_read_* GUCs.
		principals := []struct {
			proj  string
			actor string
		}{
			{alpha, "operator:pool-test"},
			{beta, "operator:pool-test"},
			{alpha, "user:" + alpha + ":alice"},
			{beta, "user:" + beta + ":bob"},
			{alpha, "public"},
			{beta, database.ServerCredentialPrincipal},
			{alpha, database.ProjectPolicyPrincipal},
			{beta, database.ProjectSessionPrincipal},
			{alpha, database.WatchStorePrincipal},
			{beta, database.DeliveryPrincipal},
			{alpha, database.ObservationQueuePrincipal},
			{beta, database.LegacyImportPrincipal},
		}
		rollbackErr := errors.New("intentional rollback")
		for idx, p := range principals {
			err := singleStore.WithinProject(project.WithCaller(ctx, p.proj, p.actor), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				var actorSetting, projSetting, srTable, srID, swOp, curUser string
				if err := tx.QueryRowContext(ctx, `SELECT
 pg_catalog.current_setting('brain.actor_id', true),
 pg_catalog.current_setting('brain.project_id', true),
 COALESCE(pg_catalog.current_setting('brain.server_read_table', true), ''),
 COALESCE(pg_catalog.current_setting('brain.server_read_id', true), ''),
 COALESCE(pg_catalog.current_setting('brain.server_write_operation', true), ''),
 current_user::text`).Scan(&actorSetting, &projSetting, &srTable, &srID, &swOp, &curUser); err != nil {
					return err
				}
				if actorSetting != p.actor || projSetting != p.proj || curUser != ns.Runtime || srTable != "" || srID != "" || swOp != "" {
					t.Fatalf("pool state leaked at step %d (%s/%s): actor=%q proj=%q role=%q sr=(%q,%q,%q)",
						idx, p.proj, p.actor, actorSetting, projSetting, curUser, srTable, srID, swOp)
				}
				// Dirty transaction-local GUCs and force rollback on even steps.
				if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.server_read_table','dirty',true), pg_catalog.set_config('brain.server_read_id','dirty',true), pg_catalog.set_config('brain.server_write_operation','insert',true)`); err != nil {
					return err
				}
				if idx%2 == 0 {
					return rollbackErr
				}
				return nil
			}, allow)
			if idx%2 == 0 && !errors.Is(err, rollbackErr) {
				t.Fatalf("expected rollbackErr at step %d, got %v", idx, err)
			}
			if idx%2 == 1 && err != nil {
				t.Fatalf("unexpected error at step %d: %v", idx, err)
			}
		}

		// Issue a server credential scoped to sc_batch_items (read + insert + update) and test bulk_insert, upsert, transaction + replay!
		credCtx := project.WithCaller(ctx, alpha, database.ServerCredentialPrincipal)
		binding, _, err := singleStore.IssueServerCredential(credCtx, []database.ServerCredentialGrant{
			{Database: "database", Table: batchTbl.Name, Operation: "read", ReadColumns: []string{"id", "label", "rank", "_brain_version"}},
			{Database: "database", Table: batchTbl.Name, Operation: "insert", ReadColumns: []string{"_brain_version", "id"}, WriteColumns: []string{"label", "rank"}},
			{Database: "database", Table: batchTbl.Name, Operation: "update", ReadColumns: []string{"_brain_version", "id"}, WriteColumns: []string{"label", "rank"}},
		}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}

		// 1. bulk_insert + idempotent replay
		bulkPayload := []byte(`{"table":"sc_batch_items","rows":[{"fields":{"label":"a","rank":1}},{"fields":{"label":"b","rank":2}}],"idempotency_key":"sc-bulk-1"}`)
		firstBulk, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.bulk_insert", bulkPayload, allow)
		if err != nil {
			t.Fatalf("server credential bulk_insert failed: %v", err)
		}
		replayBulk, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.bulk_insert", bulkPayload, allow)
		if err != nil {
			t.Fatalf("server credential bulk_insert replay failed: %v", err)
		}
		var firstObj, replayObj any
		if json.Unmarshal(firstBulk, &firstObj) != nil || json.Unmarshal(replayBulk, &replayObj) != nil || !reflect.DeepEqual(firstObj, replayObj) {
			t.Fatalf("server credential bulk_insert replay mismatch: %s vs %s", firstBulk, replayBulk)
		}

		// 2. transaction (insert + get) atomically under server credential
		var bulkOut struct{ Records []map[string]interface{} }
		_ = json.Unmarshal(firstBulk, &bulkOut)
		firstID := bulkOut.Records[0]["id"].(string)
		txPayload := []byte(fmt.Sprintf(`{"idempotency_key":"sc-tx-1","operations":[
			{"operation":"records.update","payload":{"table":"sc_batch_items","id":%q,"version":"1","fields":{"label":"a-updated","rank":10}}},
			{"operation":"records.get","payload":{"table":"sc_batch_items","id":%q,"columns":["id","label","rank","_brain_version"]}}
		]}`, firstID, firstID))
		txRes, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.transaction", txPayload, allow)
		if err != nil {
			t.Fatalf("server credential transaction failed: %v", err)
		}
		var txOut struct{ Results []json.RawMessage }
		if err := json.Unmarshal(txRes, &txOut); err != nil || len(txOut.Results) != 2 {
			t.Fatalf("unexpected server credential tx response: %s %v", txRes, err)
		}

		// 2b. upsert (create version 0, then update version 1) under server credential
		const upsertID = "11111111-1111-4111-8111-111111111111"
		upsertCreate := []byte(`{"table":"sc_batch_items","id":"` + upsertID + `","version":"0","fields":{"label":"created","rank":5},"idempotency_key":"sc-upsert-1"}`)
		if _, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.upsert", upsertCreate, allow); err != nil {
			t.Fatalf("server credential upsert create failed: %v", err)
		}
		upsertUpdate := []byte(`{"table":"sc_batch_items","id":"` + upsertID + `","version":"1","fields":{"label":"updated","rank":6},"idempotency_key":"sc-upsert-2"}`)
		if _, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.upsert", upsertUpdate, allow); err != nil {
			t.Fatalf("server credential upsert update failed: %v", err)
		}

		// 3. Unauthorized operation in transaction (delete not granted) fails closed atomically!
		deniedTx := []byte(fmt.Sprintf(`{"idempotency_key":"sc-tx-denied","operations":[
			{"operation":"records.delete","payload":{"table":"sc_batch_items","id":%q,"version":"2"}}
		]}`, firstID))
		if _, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.transaction", deniedTx, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("expected ErrServerCredential for ungranted delete in tx, got %v", err)
		}

		// 4. Revoked credential cannot replay batch receipt!
		if err := singleStore.RevokeServerCredential(credCtx, binding.ID, allow); err != nil {
			t.Fatal(err)
		}
		if _, err := singleStore.WriteCompiledServerCredentialBatchCommand(credCtx, binding, "records.bulk_insert", bulkPayload, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("revoked credential replayed batch receipt: %v", err)
		}
	})
}
