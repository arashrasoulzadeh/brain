package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
)

func verifyForeignKeyMigration(t *testing.T, ctx context.Context, admin *sql.DB, projectID string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	t.Run("composite_foreign_key_migration", func(t *testing.T) {
		parent := database.TableDefinition{Name: "relation_parents", Columns: []database.ColumnDefinition{
			{Name: "group_key", Type: "string"}, {Name: "item_key", Type: "integer"},
		}, UniqueConstraints: []database.UniqueDefinition{{Name: "parent_identity", Columns: []string{"group_key", "item_key"}}}}
		child := database.TableDefinition{Name: "relation_children", Columns: []database.ColumnDefinition{
			{Name: "group_key", Type: "string"}, {Name: "item_key", Type: "integer"},
		}}
		for _, definition := range []database.TableDefinition{parent, child} {
			if err := database.ApplyTableDefinition(ctx, admin, projectID, definition); err != nil {
				t.Fatal(err)
			}
		}
		review := func(table string) database.MigrationResult {
			t.Helper()
			result, err := database.ReviewSchema(ctx, admin, projectID, table)
			if err != nil || result.Drifted {
				t.Fatalf("schema review: %+v %v", result, err)
			}
			return result
		}
		parentReview, childReview := review(parent.Name), review(child.Name)
		definition := database.MigrationDefinition{ID: "composite-foreign-key", Version: 1, Table: child.Name, ExpectedFingerprint: childReview.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "add_foreign_key", ReferenceFingerprint: parentReview.Fingerprint, ForeignKey: &database.ForeignKeyDefinition{
				Name: "child_parent_identity", Columns: []string{"group_key", "item_key"}, ReferenceTable: parent.Name, ReferenceColumns: []string{"group_key", "item_key"},
			}}}}
		apply := func(mode string) (database.MigrationResult, error) {
			return database.ApplyMigration(ctx, admin, projectID, definition, mode)
		}
		if preview, err := apply("preview"); err != nil || len(preview.Statements) != 1 || !strings.Contains(preview.Statements[0], "ON DELETE NO ACTION ON UPDATE NO ACTION") {
			t.Fatalf("composite key preview: %+v %v", preview, err)
		}
		definition.Steps[0].ReferenceFingerprint = strings.Repeat("a", 64)
		if _, err := apply("apply"); !errors.Is(err, database.ErrMigrationConflict) {
			t.Fatalf("unreviewed target accepted: %v", err)
		}
		definition.Steps[0].ReferenceFingerprint = parentReview.Fingerprint
		allow := func() error { return nil }
		actor := "operator:integration"
		insert := func(table, key, group string, item int) (map[string]interface{}, error) {
			t.Helper()
			body, _ := json.Marshal(map[string]any{"table": table, "fields": map[string]any{"group_key": group, "item_key": item}, "idempotency_key": key})
			return run(projectID, actor, "records.insert", string(body), allow)
		}
		if _, err := insert(parent.Name, "relation-parent", "a", 1); err != nil {
			t.Fatal(err)
		}
		if _, err := insert(child.Name, "relation-child", "a", 2); err != nil {
			t.Fatal(err)
		}
		if _, err := apply("apply"); err == nil {
			t.Fatal("foreign key accepted an existing orphan")
		}
		if current := review(child.Name); current.Version != childReview.Version || current.Fingerprint != childReview.Fingerprint {
			t.Fatal("failed constraint migration changed schema")
		}
		if _, err := insert(parent.Name, "relation-parent-second", "a", 2); err != nil {
			t.Fatal(err)
		}
		if result, err := apply("dry-run"); err != nil || !result.DryRun {
			t.Fatalf("dry run: %+v %v", result, err)
		}
		if current := review(child.Name); current.Version != childReview.Version || current.Fingerprint != childReview.Fingerprint {
			t.Fatal("dry run persisted relationship")
		}
		// Reviewed target exposure must be suspended before relationship DDL.
		published, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "relation-parent-public", Version: 1, Table: parent.Name,
			ExpectedFingerprint: parentReview.Fingerprint, ReadExposure: &database.ReadExposure{Mode: "public", ReadColumns: []string{"id", "group_key"}}}, "apply")
		if err != nil {
			t.Fatal(err)
		}
		definition.Steps[0].ReferenceFingerprint = published.Fingerprint
		if _, err := apply("apply"); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("published target accepted relationship migration: %v", err)
		}
		private, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "relation-parent-private", Version: 2, Table: parent.Name,
			ExpectedFingerprint: published.Fingerprint, ReadExposure: &database.ReadExposure{Mode: "private"}}, "apply")
		if err != nil {
			t.Fatal(err)
		}
		definition.Steps[0].ReferenceFingerprint = private.Fingerprint
		result, err := apply("apply")
		if err != nil || result.Version != 1 || result.Fingerprint == childReview.Fingerprint {
			t.Fatalf("composite key apply: %+v %v", result, err)
		}
		if replay, err := apply("apply"); err != nil || !replay.Replayed || replay.Fingerprint != result.Fingerprint {
			t.Fatalf("migration replay: %+v %v", replay, err)
		}
		if _, err := insert(child.Name, "relation-orphan", "b", 2); err == nil {
			t.Fatal("native composite constraint admitted orphan")
		}
		if _, err := insert(child.Name, "relation-matched", "a", 1); err != nil {
			t.Fatal(err)
		}
		if current := review(parent.Name); current.Fingerprint != private.Fingerprint {
			t.Fatal("referenced table fingerprint unexpectedly changed")
		}
		// Neither endpoint may enable owner writes until the existing
		// relationship-aware mutation safety requirement is implemented.
	})
}
