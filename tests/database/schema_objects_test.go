package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestNativeSchemaIndexesAndRelationships(t *testing.T) {
	namespace, _ := database.Names("alpha")
	plan, err := database.CreateTablePlan(namespace, database.TableDefinition{
		Name: "orders",
		Columns: []database.ColumnDefinition{
			{Name: "customer_id", Type: "uuid"},
			{Name: "code", Type: "string"},
			{Name: "amount", Type: "decimal"},
		},
		Indexes: []database.IndexDefinition{
			{Name: "orders_customer_amount_idx", Columns: []string{"customer_id", "amount"}},
			{Name: "orders_code_idx", Columns: []string{"code"}, Unique: true},
		},
		UniqueConstraints: []database.UniqueDefinition{
			{Name: "orders_customer_code_key", Columns: []string{"customer_id", "code"}},
		},
		ForeignKeys: []database.ForeignKeyDefinition{
			{Name: "orders_customer_fk", Columns: []string{"customer_id"}, ReferenceTable: "customers", ReferenceColumns: []string{"id"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.Join(plan, "\n")
	for _, fragment := range []string{
		`CONSTRAINT "orders_customer_code_key" UNIQUE ("customer_id","code")`,
		`CONSTRAINT "orders_customer_fk" FOREIGN KEY ("customer_id") REFERENCES "` + namespace.Schema + `"."customers" ("id") ON DELETE NO ACTION ON UPDATE NO ACTION`,
		`CREATE INDEX "orders_customer_amount_idx" ON "` + namespace.Schema + `"."orders" ("customer_id","amount")`,
		`CREATE UNIQUE INDEX "orders_code_idx" ON "` + namespace.Schema + `"."orders" ("code")`,
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing native schema statement %q", fragment)
		}
	}
}

func TestSchemaRejectsUnsafeIndexesAndRelationships(t *testing.T) {
	namespace, _ := database.Names("alpha")
	for _, definition := range []database.TableDefinition{
		{Indexes: []database.IndexDefinition{{Name: "bad; DROP", Columns: []string{"id"}}}},
		{Indexes: []database.IndexDefinition{{Name: "idx", Columns: []string{"missing"}}}},
		{Indexes: []database.IndexDefinition{{Name: "idx", Columns: []string{"id", "id"}}}},
		{Indexes: []database.IndexDefinition{{Name: "_brain_idx", Columns: []string{"id"}}}},
		{UniqueConstraints: []database.UniqueDefinition{{Name: "idx", Columns: []string{"id"}}}, Indexes: []database.IndexDefinition{{Name: "idx", Columns: []string{"id"}}}},
		{ForeignKeys: []database.ForeignKeyDefinition{{Name: "fk", Columns: []string{"id"}, ReferenceTable: "other.items", ReferenceColumns: []string{"id"}}}},
		{ForeignKeys: []database.ForeignKeyDefinition{{Name: "fk", Columns: []string{"id"}, ReferenceTable: "_brain_outbox", ReferenceColumns: []string{"id"}}}},
		{ForeignKeys: []database.ForeignKeyDefinition{{Name: "fk", Columns: []string{"id"}, ReferenceTable: "items", ReferenceColumns: []string{"id", "other"}}}},
		{ForeignKeys: []database.ForeignKeyDefinition{{Name: "fk", Columns: []string{"id"}, ReferenceTable: "items", ReferenceColumns: []string{"id;DROP"}}}},
		{UniqueConstraints: []database.UniqueDefinition{{Name: "uq", Columns: []string{"_brain_version"}}}},
	} {
		definition.Name = "orders"
		if _, err := database.CreateTablePlan(namespace, definition); err == nil {
			t.Fatalf("unsafe definition accepted: %#v", definition)
		}
	}
}
