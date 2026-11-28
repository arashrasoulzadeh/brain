package database_test

import (
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestManagedSchemaPlanEnforcesNativeConstraintsAndRLS(t *testing.T) {
	namespace, _ := database.Names("alpha")
	plan, err := database.CreateTablePlan(namespace, database.TableDefinition{Name: "orders", Columns: []database.ColumnDefinition{
		{Name: "amount", Type: "decimal"}, {Name: "note", Type: "string", Nullable: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.Join(plan, "\n")
	for _, fragment := range []string{`"id" UUID PRIMARY KEY`, `"amount" NUMERIC NOT NULL`, `"note" TEXT`,
		"FORCE ROW LEVEL SECURITY", "CREATE TRIGGER", "REVOKE ALL", "operator:%", namespace.Runtime} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing schema protection %q", fragment)
		}
	}
}

func TestSchemaRejectsInjectionAndReservedColumns(t *testing.T) {
	namespace, _ := database.Names("alpha")
	for _, column := range []database.ColumnDefinition{
		{Name: "id", Type: "uuid"},
		{Name: "_brain_version", Type: "bigint"},
		{Name: "name", Type: "TEXT); DROP TABLE users"},
		{Name: "name;DROP", Type: "string"},
	} {
		_, err := database.CreateTablePlan(namespace, database.TableDefinition{Name: "orders", Columns: []database.ColumnDefinition{column}})
		if !errors.Is(err, database.ErrQuery) && !errors.Is(err, database.ErrIdentifier) {
			t.Fatalf("accepted unsafe column %#v: %v", column, err)
		}
	}
}
