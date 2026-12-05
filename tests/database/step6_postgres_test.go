package database_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyDeclaredModelMigrationAndObservationReclaim(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha string) {
	t.Helper()
	allow := func() error { return nil }

	t.Run("declared_model_version_migration", func(t *testing.T) {
		policyCtx := project.WithCaller(ctx, alpha, database.ProjectPolicyPrincipal)
		snap, err := store.LoadProjectPolicy(policyCtx, allow)
		if err != nil {
			t.Fatal(err)
		}
		actorCtx := project.WithCaller(ctx, alpha, "operator:model-migrator")
		allowPolicy := func(cur database.ProjectPolicySnapshot) error {
			if cur.Revision != snap.Revision {
				return database.ErrSnapshotConflict
			}
			return nil
		}
		seedDigest := sha256.Sum256([]byte("seed-v1"))
		digestHex := hex.EncodeToString(seedDigest[:])
		_, err = store.SeedProjectModel(actorCtx, snap, "billing", "invoice", 1, digestHex, 2, allowPolicy, func(ctx context.Context, tx *sql.Tx, table string, reused bool) error {
			if reused {
				return nil
			}
			for _, rec := range []struct {
				id     string
				rev    string
				fields string
			}{
				{"inv_1", "00000000000000000000000000000001", `{"amount":100}`},
				{"inv_2", "00000000000000000000000000000002", `{"amount":250}`},
			} {
				if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+" (project_id,plugin_id,model_name,record_id,schema_version,revision,state,fields_json) VALUES ($1,$2,$3,$4,1,$5,'open',$6::jsonb)",
					alpha, "billing", "invoice", rec.id, rec.rev, rec.fields); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("seed v1 model failed: %v", err)
		}

		// 1. Wrong source version is rejected.
		if _, err := store.MigrateProjectModelVersion(actorCtx, snap, "billing", "invoice", 2, 3, func(r database.DeclaredModelRecord) (json.RawMessage, string, error) {
			return r.Fields, r.State, nil
		}, allowPolicy); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("expected ErrSnapshotConflict for wrong fromVersion, got %v", err)
		}

		// 2. Transform failure rolls back every record and keeps schema_version=1.
		boom := errors.New("transform failed on second record")
		if _, err := store.MigrateProjectModelVersion(actorCtx, snap, "billing", "invoice", 1, 2, func(r database.DeclaredModelRecord) (json.RawMessage, string, error) {
			if r.ID == "inv_2" {
				return nil, "", boom
			}
			return json.RawMessage(`{"amount":100,"currency":"USD"}`), "open", nil
		}, allowPolicy); !errors.Is(err, boom) {
			t.Fatalf("expected transform error rollback, got %v", err)
		}
		if err := store.WithinSeededProjectModel(actorCtx, snap, "billing", "invoice", 1, allowPolicy, func(ctx context.Context, tx *sql.Tx, table string) error {
			var fields string
			if err := tx.QueryRowContext(ctx, "SELECT fields_json::text FROM "+table+" WHERE record_id='inv_1'").Scan(&fields); err != nil {
				return err
			}
			if fields != `{"amount": 100}` && fields != `{"amount":100}` {
				t.Fatalf("rolled-back migration leaked partial record update: %s", fields)
			}
			return nil
		}); err != nil {
			t.Fatalf("v1 verification after rollback failed: %v", err)
		}

		// 3. Atomic v1 -> v2 migration succeeds and updates _brain_model_seed & records together.
		res, err := store.MigrateProjectModelVersion(actorCtx, snap, "billing", "invoice", 1, 2, func(r database.DeclaredModelRecord) (json.RawMessage, string, error) {
			var m map[string]any
			if err := json.Unmarshal(r.Fields, &m); err != nil {
				return nil, "", err
			}
			m["currency"] = "USD"
			raw, err := json.Marshal(m)
			return raw, "migrated", err
		}, allowPolicy)
		if err != nil || res.RecordCount != 2 || res.ToVersion != 2 || len(res.Digest) != 64 {
			t.Fatalf("v1->v2 migration failed: res=%+v err=%v", res, err)
		}
		// v1 readers are now rejected; v2 readers see migrated records.
		if err := store.WithinSeededProjectModel(actorCtx, snap, "billing", "invoice", 1, allowPolicy, func(context.Context, *sql.Tx, string) error {
			return nil
		}); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("expected ErrSnapshotConflict for stale v1 reader after migration, got %v", err)
		}
		if err := store.WithinSeededProjectModel(actorCtx, snap, "billing", "invoice", 2, allowPolicy, func(ctx context.Context, tx *sql.Tx, table string) error {
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE schema_version=2 AND state='migrated' AND fields_json->>'currency'='USD'").Scan(&count); err != nil {
				return err
			}
			if count != 2 {
				t.Fatalf("expected 2 migrated v2 records, got %d", count)
			}
			return nil
		}); err != nil {
			t.Fatalf("v2 reader failed: %v", err)
		}
	})

	t.Run("observation_reclaim_and_dead_letter_requeue", func(t *testing.T) {
		obsCtx := project.WithCaller(ctx, alpha, database.ObservationQueuePrincipal)
		obsIDSum := sha256.Sum256([]byte("step6-reclaim-obs"))
		obsID := hex.EncodeToString(obsIDSum[:])
		digSum := sha256.Sum256([]byte(`{"table":"items"}`))
		plan := database.ObservationHandoff{
			Publisher:      "database",
			ID:             obsID,
			Digest:         hex.EncodeToString(digSum[:]),
			SourceSequence: 999,
			Deliveries: []database.ObservationQueueItem{
				{TargetPlugin: "reclaim_obs", TargetVersion: "1.0.0", Envelope: json.RawMessage(`{"plugin_id":"reclaim_obs","version":"1.0.0","operation":"@observe/database/table.changed","payload":{"table":"items"}}`)},
			},
		}
		if err := store.WithinProject(obsCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.EnqueueObservationHandoff(ctx, tx, ns, plan)
		}, allow); err != nil {
			t.Fatalf("enqueue handoff failed: %v", err)
		}

		// Claim and mark dead.
		claims, err := store.ClaimObservations(obsCtx, 10, 30*time.Second, allow)
		if err != nil {
			t.Fatalf("claim failed: %v", err)
		}
		var targetClaim *database.ObservationLease
		for i := range claims {
			if claims[i].Key.ID == obsID && claims[i].Key.TargetPlugin == "reclaim_obs" {
				targetClaim = &claims[i]
				break
			}
		}
		if targetClaim == nil {
			t.Fatalf("did not claim enqueued observation %s", obsID)
		}
		if err := store.FinishObservation(obsCtx, targetClaim.Key, targetClaim.Token, database.DeliveryOutcome{Status: "dead", Code: "consumer_error"}, false, allow); err != nil {
			t.Fatalf("mark dead failed: %v", err)
		}

		// List dead-lettered items and requeue it.
		dead, err := store.ListDeadLetterObservations(obsCtx, 20, allow)
		if err != nil {
			t.Fatalf("list dead-letter failed: %v", err)
		}
		foundDead := false
		for _, item := range dead {
			if item.ObservationID == obsID && item.TargetPlugin == "reclaim_obs" && item.FailureCode == "consumer_error" {
				foundDead = true
			}
		}
		if !foundDead {
			t.Fatalf("expected dead-letter entry for %s, got %+v", obsID, dead)
		}
		if err := store.RequeueDeadLetterObservation(obsCtx, "reclaim_obs", "1.0.0", obsID, allow); err != nil {
			t.Fatalf("requeue dead-letter failed: %v", err)
		}

		// Re-claim and finish as delivered with receipt.
		claims2, err := store.ClaimObservations(obsCtx, 10, 30*time.Second, allow)
		if err != nil {
			t.Fatalf("second claim failed: %v", err)
		}
		var requeuedClaim *database.ObservationLease
		for i := range claims2 {
			if claims2[i].Key.ID == obsID && claims2[i].Key.TargetPlugin == "reclaim_obs" {
				requeuedClaim = &claims2[i]
				break
			}
		}
		if requeuedClaim == nil {
			t.Fatalf("requeued observation %s was not re-claimed", obsID)
		}
		if err := store.FinishObservation(obsCtx, requeuedClaim.Key, requeuedClaim.Token, database.DeliveryOutcome{Status: "delivered"}, true, allow); err != nil {
			t.Fatalf("finish delivered failed: %v", err)
		}

		// Age timestamps in _brain_observation_receipts and _brain_observation_handoffs and reclaim.
		ns, _ := database.Names(alpha)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_observation_receipts" SET delivered_at=pg_catalog.clock_timestamp()-interval '10 days' WHERE observation_id=$1`, obsID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_observation_handoffs" SET created_at=pg_catalog.clock_timestamp()-interval '10 days' WHERE observation_id=$1`, obsID); err != nil {
			t.Fatal(err)
		}
		reclaimed, err := store.ReclaimObservationState(obsCtx, 7, 100, allow)
		if err != nil || reclaimed.ReceiptsDeleted < 1 || reclaimed.HandoffsDeleted < 1 {
			t.Fatalf("expected reclaimed receipt and handoff, got %+v err=%v", reclaimed, err)
		}
	})
}
