package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestMigrationPlanTracksColumnChanges(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := database.Table{Name: "items", Columns: []database.Column{{Name: "id", Type: "uuid"}, {Name: "name", Type: "string"}, {Name: database.VersionColumn, Type: "bigint"}}}
	definition := database.MigrationDefinition{ID: "add-note", Version: 1, Table: "items", ExpectedFingerprint: strings.Repeat("a", 64), Steps: []database.MigrationStep{
		{Kind: "add_column", Column: &database.ColumnDefinition{Name: "note", Type: "string", Nullable: true}},
		{Kind: "rename_column", Name: "note", NewName: "description"},
		{Kind: "add_index", Index: &database.IndexDefinition{Name: "items_desc_idx", Columns: []string{"description"}}},
	}}
	plan, err := database.BuildMigrationPlan(ns, table, definition)
	if err != nil || len(plan) != 3 {
		t.Fatalf("plan: %#v %v", plan, err)
	}
	for i, fragment := range []string{`ADD COLUMN "note" TEXT`, `RENAME COLUMN "note" TO "description"`, `CREATE INDEX "items_desc_idx" ON`} {
		if !strings.Contains(plan[i], fragment) {
			t.Fatalf("missing %q: %s", fragment, plan[i])
		}
	}
	for _, step := range []database.MigrationStep{
		{Kind: "rename_column", Name: "id", NewName: "new_id"},
		{Kind: "add_column", Column: &database.ColumnDefinition{Name: "required", Type: "string"}},
		{Kind: "add_column", Column: &database.ColumnDefinition{Name: "bad", Type: "TEXT; DROP TABLE users", Nullable: true}},
		{Kind: "add_index", Index: &database.IndexDefinition{Name: "idx", Columns: []string{"missing"}}},
		{Kind: "drop_column", Name: "name"},
		{Kind: "rename_column", Name: "name", NewName: "_brain_version"},
	} {
		definition.Steps = []database.MigrationStep{step}
		if _, err := database.BuildMigrationPlan(ns, table, definition); err == nil {
			t.Fatalf("accepted unsafe step %#v", step)
		}
	}
}
