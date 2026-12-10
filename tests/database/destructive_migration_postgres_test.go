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

func verifyDestructiveMigrations(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	t.Run("restricted_destructive_and_type_change_migrations", func(t *testing.T) {
		now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
		allow := func() error { return nil }
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:root",
			AuthenticatedAt: now.Add(-2 * time.Minute),
			Confirmed:       true,
			Now:             func() time.Time { return now },
			Backup: database.BackupPrerequisite{
				BackupID:   "backup-destr-001",
				ProjectID:  projectID,
				Digest:     strings.Repeat("c", 64),
				VerifiedAt: now.Add(-5 * time.Minute),
			},
		}

		// Create table with a public exposure, an index, a check, and a numeric string column.
		tbl := database.TableDefinition{
			Name: "mig_items",
			Columns: []database.ColumnDefinition{
				{Name: "code", Type: "string"},
				{Name: "qty", Type: "integer"},
				{Name: "legacy", Type: "string", Nullable: true},
			},
			Indexes: []database.IndexDefinition{
				{Name: "mig_items_legacy_idx", Columns: []string{"legacy"}},
			},
			Checks: []database.CheckDefinition{
				{Name: "mig_items_qty_pos", Column: "qty", Operator: "gte", Value: json.RawMessage(`0`)},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, tbl); err != nil {
			t.Fatalf("create mig_items: %v", err)
		}
		rev, err := database.ReviewSchema(ctx, admin, projectID, tbl.Name)
		if err != nil {
			t.Fatal(err)
		}
		pubPolicy := database.ReadExposure{
			Mode:        "public",
			ReadColumns: []string{"id", "code", "qty", "legacy"},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "mig-items-publish", Version: 1, Table: tbl.Name, ExpectedFingerprint: rev.Fingerprint,
			ReadExposure: &pubPolicy,
		}, "apply"); err != nil {
			t.Fatalf("publish mig_items: %v", err)
		}

		// Insert one row with numeric code="42" so string->integer conversion succeeds.
		insCmd, _ := database.DecodeCommand("records.insert", []byte(`{"table":"mig_items","fields":{"code":"42","qty":7,"legacy":"old"},"idempotency_key":"mig-seed"}`))
		if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			_, err := insCmd.Execute(ctx, tx, ns, "operator:root")
			return err
		}, allow); err != nil {
			t.Fatal(err)
		}

		pubCtx := project.WithCaller(ctx, projectID, "public")
		listCmd, _ := database.DecodeCommand("records.list", []byte(`{"table":"mig_items"}`))
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); err != nil {
			t.Fatalf("public read before suspension failed: %v", err)
		}

		// 1. Destructive migration while exposure is live MUST fail with ErrExposureNotPaused and be audited.
		rev, _ = database.ReviewSchema(ctx, admin, projectID, tbl.Name)
		dropAttempt := database.MigrationDefinition{
			ID: "mig-drop-live", Version: 2, Table: tbl.Name, ExpectedFingerprint: rev.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "drop_column", Name: "legacy"}},
		}
		if _, err := database.ApplyDestructiveMigration(ctx, admin, projectID, dropAttempt, "apply", approval); !errors.Is(err, database.ErrExposureNotPaused) {
			t.Fatalf("expected ErrExposureNotPaused on live table, got %v", err)
		}

		denied := errors.New("fixture operator session revoked")
		deniedApproval := approval
		deniedApproval.AuthorizeCommit = func() error { return denied }
		if _, err := database.SuspendTableExposure(ctx, admin, projectID, tbl.Name, deniedApproval); !errors.Is(err, denied) {
			t.Fatalf("suspension ignored commit authorization: %v", err)
		}
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); err != nil {
			t.Fatalf("denied suspension changed exposure: %v", err)
		}

		// 2. Suspend exposure -> public reads immediately fail closed!
		suspRes, err := database.SuspendTableExposure(ctx, admin, projectID, tbl.Name, approval)
		if err != nil {
			t.Fatalf("suspend exposure failed: %v", err)
		}
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); !errors.Is(err, database.ErrSchemaDrift) {
			t.Fatalf("public read succeeded while suspended: %v", err)
		}

		// 3. Rollback suspension restores public reads cleanly, then re-suspend for DDL.
		if _, err := database.RollbackSuspendedExposure(ctx, admin, projectID, tbl.Name, suspRes.Fingerprint, deniedApproval); !errors.Is(err, denied) {
			t.Fatalf("rollback ignored commit authorization: %v", err)
		}
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); !errors.Is(err, database.ErrSchemaDrift) {
			t.Fatalf("denied rollback restored exposure: %v", err)
		}
		if _, err := database.RollbackSuspendedExposure(ctx, admin, projectID, tbl.Name, suspRes.Fingerprint, approval); err != nil {
			t.Fatalf("rollback suspension failed: %v", err)
		}
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); err != nil {
			t.Fatalf("public read after rollback suspension failed: %v", err)
		}
		suspRes, err = database.SuspendTableExposure(ctx, admin, projectID, tbl.Name, approval)
		if err != nil {
			t.Fatalf("re-suspend failed: %v", err)
		}

		// 4. Dependency validation: dropping "legacy" without dropping mig_items_legacy_idx MUST fail with ErrMigrationBlocked.
		blockedDrop := database.MigrationDefinition{
			ID: "mig-blocked-drop", Version: 2, Table: tbl.Name, ExpectedFingerprint: suspRes.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "drop_column", Name: "legacy"}},
		}
		if _, err := database.ApplyDestructiveMigration(ctx, admin, projectID, blockedDrop, "apply", approval); !errors.Is(err, database.ErrMigrationBlocked) {
			t.Fatalf("expected ErrMigrationBlocked for indexed column drop, got %v", err)
		}

		// 5. Dry-run and then apply: drop index, drop legacy column, alter code string->integer and qty integer->bigint (dropping check first).
		validDestr := database.MigrationDefinition{
			ID: "mig-destructive-apply", Version: 2, Table: tbl.Name, ExpectedFingerprint: suspRes.Fingerprint,
			Steps: []database.MigrationStep{
				{Kind: "drop_index", Name: "mig_items_legacy_idx"},
				{Kind: "drop_column", Name: "legacy"},
				{Kind: "drop_constraint", Name: "mig_items_qty_pos"},
				{Kind: "alter_column_type", Name: "qty", TargetType: "bigint"},
				{Kind: "alter_column_type", Name: "code", TargetType: "integer"},
			},
		}
		dryRes, err := database.ApplyDestructiveMigration(ctx, admin, projectID, validDestr, "dry-run", approval)
		if err != nil || !dryRes.DryRun {
			t.Fatalf("destructive dry-run failed: %#v %v", dryRes, err)
		}
		if _, err := database.ApplyDestructiveMigration(ctx, admin, projectID, validDestr, "apply", deniedApproval); !errors.Is(err, denied) {
			t.Fatalf("DDL ignored commit authorization: %v", err)
		}
		applied, err := database.ApplyDestructiveMigration(ctx, admin, projectID, validDestr, "apply", approval)
		if err != nil || applied.Version != 2 {
			t.Fatalf("destructive apply failed: %#v %v", applied, err)
		}

		// Exposure MUST remain suspended after destructive DDL!
		if _, err := store.ReadPublished(pubCtx, listCmd, allow); !errors.Is(err, database.ErrSchemaDrift) {
			t.Fatalf("table silently republished after destructive DDL: %v", err)
		}

		// 6. Reviewed republishing with updated columns re-enables public reads!
		reviewedPolicy := database.ReadExposure{
			Mode:        "public",
			ReadColumns: []string{"id", "code", "qty"},
		}
		if _, err := database.RepublishSuspendedTable(ctx, admin, projectID, tbl.Name, "mig-republish", 3, applied.Fingerprint, reviewedPolicy, deniedApproval); !errors.Is(err, denied) {
			t.Fatalf("republish ignored commit authorization: %v", err)
		}
		if _, err := database.RepublishSuspendedTable(ctx, admin, projectID, tbl.Name, "mig-republish", 3, applied.Fingerprint, reviewedPolicy, approval); err != nil {
			t.Fatalf("republish suspended table failed: %v", err)
		}
		rawPage, err := store.ReadPublished(pubCtx, listCmd, allow)
		if err != nil {
			t.Fatalf("public read after reviewed republish failed: %v", err)
		}
		var page struct{ Rows []map[string]interface{} }
		if err := json.Unmarshal(rawPage, &page); err != nil || len(page.Rows) != 1 || page.Rows[0]["code"] != float64(42) || page.Rows[0]["qty"] != "7" {
			t.Fatalf("post-migration types/values unexpected: %s", string(rawPage))
		}

		// 7. Durable audit log must contain rejected, suspended, rollback, applied, and republished events!
		auditPage, err := database.ReviewMigrationAudit(ctx, admin, projectID, tbl.Name, 0, 50)
		if err != nil || len(auditPage.Events) < 6 {
			t.Fatalf("expected >= 6 durable migration audit events, got %#v %v", auditPage, err)
		}
		seenActions := map[string]bool{}
		for _, ev := range auditPage.Events {
			seenActions[ev.Action+":"+ev.Outcome] = true
			if ev.OperatorID != "operator:root" {
				t.Fatalf("missing operator attribution in audit event: %#v", ev)
			}
		}
		for _, want := range []string{
			"apply_destructive:rejected",
			"suspend_exposure:applied",
			"rollback_suspension:applied",
			"apply_destructive:applied",
			"republish_exposure:applied",
		} {
			if !seenActions[want] {
				t.Fatalf("missing expected audit transition %q in %#v", want, seenActions)
			}
		}
	})
}
