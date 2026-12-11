package database_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterMigrationIdentity(t *testing.T, ctx context.Context, migration *sql.DB, store *database.Store, pid string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("router_migration_identity", func(t *testing.T) {
		const table = "router_migration_fixture"
		if err := database.ApplyTableDefinition(ctx, migration, pid, database.TableDefinition{
			Name: table, Columns: []database.ColumnDefinition{{Name: "name", Type: "string"}},
		}); err != nil {
			t.Fatal(err)
		}
		res, err := call(pid, "project.database.migrations.suspend", map[string]any{"table": table})
		if err != nil {
			t.Fatal(err)
		}
		suspended := res.Data.(database.MigrationResult)
		if suspended.Table != table || suspended.Fingerprint == "" {
			t.Fatal("invalid suspension result")
		}
		if _, err := call(pid, "project.database.migrations.rollback", map[string]any{"table": table, "expected_fingerprint": suspended.Fingerprint}); err != nil {
			t.Fatal(err)
		}
		page, err := database.ReviewMigrationAudit(ctx, migration, pid, table, 0, 10)
		if err != nil || len(page.Events) != 2 {
			t.Fatalf("migration audit unavailable: %v", err)
		}
		for _, event := range page.Events {
			if event.OperatorID != "operator:integration" {
				t.Fatalf("wrong migration audit identity: %q", event.OperatorID)
			}
		}
		const audit = "project.database.migrations.audit"
		res, err = call(pid, audit, map[string]any{"table": table})
		if err != nil || len(res.Data.(database.MigrationAuditPage).Events) != 2 {
			t.Fatalf("default migration audit page failed: %v", err)
		}
		res, err = call(pid, audit, map[string]any{"table": table, "limit": 1})
		if err != nil {
			t.Fatal(err)
		}
		first := res.Data.(database.MigrationAuditPage)
		if !first.More || len(first.Events) != 1 || first.Next != first.Events[0].Seq {
			t.Fatal("invalid migration audit cursor")
		}
		res, err = call(pid, audit, map[string]any{"table": table, "limit": 1, "after_seq": first.Next})
		if err != nil {
			t.Fatal(err)
		}
		last := res.Data.(database.MigrationAuditPage)
		if last.More || len(last.Events) != 1 || last.Events[0].Seq <= first.Next {
			t.Fatal("migration audit pagination did not advance")
		}
		for _, limit := range []int{-1, 101} {
			res, err := call(pid, audit, map[string]any{"limit": limit})
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || res.Data != nil {
				t.Fatalf("invalid audit limit accepted: %v", err)
			}
		}
		caller := project.WithCaller(ctx, pid, "operator:integration")
		denied := errors.New("fixture guard denied")
		deny := func() error { return denied }
		hidden, err := store.InspectTableSchemaAndExposure(caller, table, deny)
		if !errors.Is(err, denied) || hidden.Schema != nil || hidden.ReadExposure != nil || hidden.ExposureSuspended {
			t.Fatalf("denied schema inspection exposed metadata: %v", err)
		}
		revision, err := database.ReviewSchema(ctx, migration, pid, table)
		if err != nil {
			t.Fatal(err)
		}
		def := database.MigrationDefinition{
			ID: "router-preview", Version: revision.Version + 1, Table: table, ExpectedFingerprint: revision.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "drop_column", Name: "name"}},
		}
		res, err = call(pid, "project.database.migrations.preview", map[string]any{"definition": def})
		if err != nil || !res.Data.(database.MigrationPreviewResult).Destructive {
			t.Fatalf("migration preview failed: %v", err)
		}
		preview, err := store.PreviewDestructiveMigration(caller, def, deny)
		if !errors.Is(err, denied) || preview.Table != "" || preview.Statements != nil || preview.Dependencies != nil {
			t.Fatalf("denied preview exposed migration metadata: %v", err)
		}
		const apply = "project.database.migrations.apply"
		const republish = "project.database.migrations.republish"
		rejected, err := call(pid, apply, map[string]any{"definition": def})
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Message != database.ErrBackupRequired.Error() || rejected.Data != nil {
			t.Fatalf("migration without verified backup was accepted: %v", err)
		}
		res, err = call(pid, "project.database.migrations.suspend", map[string]any{"table": table})
		if err != nil {
			t.Fatal(err)
		}
		suspended = res.Data.(database.MigrationResult)
		def.ExpectedFingerprint = suspended.Fingerprint
		backup := database.BackupPrerequisite{
			BackupID: "router-migration-backup", Digest: strings.Repeat("c", 64),
			VerifiedAt: time.Now().UTC(),
		}
		in := map[string]any{"definition": def, "backup": backup, "mode": "dry-run"}
		res, err = call(pid, apply, in)
		if err != nil || !res.Data.(database.MigrationResult).DryRun {
			t.Fatalf("migration dry run failed: %v", err)
		}
		afterDryRun, err := database.ReviewSchema(ctx, migration, pid, table)
		if err != nil || afterDryRun.Version != revision.Version || afterDryRun.Fingerprint != suspended.Fingerprint {
			t.Fatalf("dry run changed committed schema: %v", err)
		}
		delete(in, "mode")
		res, err = call(pid, apply, in)
		if err != nil {
			t.Fatalf("router migration apply failed: %v", err)
		}
		applied := res.Data.(database.MigrationResult)
		if applied.Version != def.Version || applied.Fingerprint == suspended.Fingerprint || applied.DryRun {
			t.Fatal("migration result did not describe committed schema")
		}
		res, err = call(pid, apply, in)
		if err != nil || !res.Data.(database.MigrationResult).Replayed || res.Data.(database.MigrationResult).Fingerprint != applied.Fingerprint {
			t.Fatalf("identical migration retry failed: %v", err)
		}
		changed := def
		changed.Steps = []database.MigrationStep{{Kind: "drop_table"}}
		res, err = call(pid, apply, map[string]any{"definition": changed, "backup": backup})
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusConflict || res.Data != nil {
			t.Fatalf("changed migration retry did not conflict: %v", err)
		}
		publishInput := map[string]any{
			"table": table, "migration_id": "router-reviewed-republish",
			"expected_version": applied.Version + 1, "expected_fingerprint": applied.Fingerprint,
			"exposure": database.ReadExposure{Mode: "public", ReadColumns: []string{"id"}},
		}
		res, err = call(pid, republish, publishInput)
		if err != nil || res.Data.(database.MigrationResult).Version != applied.Version+1 {
			t.Fatalf("reviewed republish failed: %v", err)
		}
		res, err = call(pid, "project.database.schema.inspect", map[string]any{"table": table})
		if err != nil || res.Data.(database.TableSchemaAndExposure).ExposureSuspended {
			t.Fatalf("republished exposure remains suspended: %v", err)
		}
		page, err = database.ReviewMigrationAudit(ctx, migration, pid, table, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, event := range page.Events {
			if event.OperatorID != "operator:integration" {
				t.Fatal("migration audit lost operator identity")
			}
			seen[event.Action+":"+event.Outcome] = true
		}
		for _, action := range []string{"apply_destructive:applied", "republish_exposure:applied"} {
			if !seen[action] {
				t.Fatalf("missing durable audit event %s", action)
			}
		}
	})
}
