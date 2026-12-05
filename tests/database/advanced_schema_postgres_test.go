package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"brain/internal/database"
)

func verifyAdvancedSchema(t *testing.T, ctx context.Context, admin *sql.DB, projectID string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	table := database.TableDefinition{Name: "advanced_items", Columns: []database.ColumnDefinition{
		{Name: "label", Type: "string", Default: json.RawMessage(`"x'; DROP TABLE items; --"`)},
		{Name: "amount", Type: "decimal", Default: json.RawMessage(`"9007199254740993.125"`)},
		{Name: "rank", Type: "integer", Nullable: true},
	}, Checks: []database.CheckDefinition{{Name: "amount_positive", Column: "amount", Operator: "gte", Value: json.RawMessage(`"0"`)}}}
	if err := database.ApplyTableDefinition(ctx, admin, projectID, table); err != nil {
		t.Fatal(err)
	}
	allow := func() error { return nil }
	actor := "operator:integration"
	verifyForeignKeyMigration(t, ctx, admin, projectID, run)
	created, err := run(projectID, actor, "records.insert", `{"table":"advanced_items","fields":{},"idempotency_key":"defaults"}`, allow)
	if err != nil {
		t.Fatal(err)
	}
	id := created["record"].(map[string]interface{})["id"].(string)
	row, err := run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"advanced_items","id":%q}`, id), allow)
	if err != nil {
		t.Fatal(err)
	}
	if record := row["record"].(map[string]interface{}); record["label"] != "x'; DROP TABLE items; --" || record["amount"] != "9007199254740993.125" {
		t.Fatalf("default values lost precision or changed content: %#v", record)
	}
	if _, err := run(projectID, actor, "records.insert", `{"table":"advanced_items","fields":{"amount":"-1"},"idempotency_key":"invalid"}`, allow); err == nil {
		t.Fatal("native check accepted a negative value")
	}
	review, err := database.ReviewSchema(ctx, admin, projectID, table.Name)
	if err != nil {
		t.Fatal(err)
	}
	migration := database.MigrationDefinition{ID: "advanced-required", Version: 1, Table: table.Name, ExpectedFingerprint: review.Fingerprint, Steps: []database.MigrationStep{
		{Kind: "set_default", Name: "rank", Default: json.RawMessage(`7`)},
		{Kind: "set_not_null", Name: "rank"},
	}}
	if _, err := database.ApplyMigration(ctx, admin, projectID, migration, "apply"); err == nil {
		t.Fatal("NOT NULL accepted an existing null")
	}
	current, err := database.ReviewSchema(ctx, admin, projectID, table.Name)
	if err != nil || current.Fingerprint != review.Fingerprint || current.Version != review.Version {
		t.Fatalf("failed migration did not roll back: %#v %v", current, err)
	}
	migration.ID = "advanced-add"
	migration.Steps = []database.MigrationStep{{Kind: "add_column", Column: &database.ColumnDefinition{Name: "state", Type: "string", Default: json.RawMessage(`"new"`)}}, {Kind: "add_check", Check: &database.CheckDefinition{Name: "state_valid", Column: "state", Operator: "eq", Value: json.RawMessage(`"new"`)}}}
	if _, err := database.ApplyMigration(ctx, admin, projectID, migration, "dry-run"); err != nil {
		t.Fatal(err)
	}
	current, err = database.ReviewSchema(ctx, admin, projectID, table.Name)
	if err != nil || current.Fingerprint != review.Fingerprint {
		t.Fatal("dry run persisted advanced DDL")
	}
	if _, err := database.ApplyMigration(ctx, admin, projectID, migration, "apply"); err != nil {
		t.Fatal(err)
	}
	row, err = run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"advanced_items","id":%q}`, id), allow)
	if err != nil || row["record"].(map[string]interface{})["state"] != "new" {
		t.Fatalf("existing row default: %#v %v", row, err)
	}
	description, err := run(projectID, actor, "tables.describe", `{"table":"advanced_items"}`, allow)
	if err != nil || description["schema_version"] != "1" || len(description["indexes"].([]interface{})) < 1 || len(description["constraints"].([]interface{})) < 3 {
		t.Fatalf("native schema description: %#v %v", description, err)
	}
	history, err := run(projectID, actor, "tables.history", `{"table":"advanced_items","limit":1}`, allow)
	if err != nil {
		t.Fatal(err)
	}
	rows := history["rows"].([]interface{})
	if len(rows) != 1 || rows[0].(map[string]interface{})["migration_id"] != "advanced-add" || len(rows[0].(map[string]interface{})) != 5 {
		t.Fatalf("migration audit metadata: %#v", history)
	}
	if _, err := run(projectID, "user:"+projectID+":alice", "tables.history", `{"table":"advanced_items"}`, allow); err == nil {
		t.Fatal("user received operator migration history")
	}
}
