package database_test

import (
	"context"
	"database/sql"
	"testing"

	"brain/internal/database"
	"brain/internal/router"
)

func verifyRouterMigrationIdentity(t *testing.T, ctx context.Context, migration *sql.DB, pid string, call func(string, string, any) (router.Response, error)) {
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
	})
}
