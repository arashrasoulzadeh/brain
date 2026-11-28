package database_test

import (
	"encoding/json"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestTypedDefaultsAndChecks(t *testing.T) {
	ns, _ := database.Names("alpha")
	def := database.TableDefinition{Name: "items", Columns: []database.ColumnDefinition{
		{Name: "label", Type: "string", Default: json.RawMessage(`"x'; DROP TABLE items; --"`)},
		{Name: "amount", Type: "decimal", Default: json.RawMessage(`"9007199254740993.125"`)},
		{Name: "rank", Type: "integer", Default: json.RawMessage(`7`)},
	}, Checks: []database.CheckDefinition{{Name: "amount_positive", Column: "amount", Operator: "gte", Value: json.RawMessage(`"0"`)}}}
	plan, err := database.CreateTablePlan(ns, def)
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.Join(plan, "\n")
	for _, fragment := range []string{`"label" TEXT NOT NULL DEFAULT`, `"amount" NUMERIC NOT NULL DEFAULT`, `"rank" INTEGER NOT NULL DEFAULT`, `CONSTRAINT "amount_positive" CHECK ("amount" >=`, "pg_catalog.decode("} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing %q: %s", fragment, sql)
		}
	}
	if strings.Contains(sql, "DROP TABLE") {
		t.Fatal("raw default escaped into DDL")
	}
	for _, raw := range []string{`null`, `1`, `"not a decimal"`, `"1" "2"`} {
		bad := def
		bad.Columns = append([]database.ColumnDefinition(nil), def.Columns...)
		bad.Columns[1].Default = json.RawMessage(raw)
		if _, err := database.CreateTablePlan(ns, bad); err == nil {
			t.Fatalf("accepted invalid default %s", raw)
		}
	}
	for _, check := range []database.CheckDefinition{
		{Name: "bad", Column: "missing", Operator: "eq", Value: json.RawMessage(`1`)},
		{Name: "bad", Column: "rank", Operator: "; DROP TABLE", Value: json.RawMessage(`1`)},
		{Name: "bad", Column: "rank", Operator: "gt", Value: json.RawMessage(`null`)},
		{Name: "bad", Column: "_brain_version", Operator: "eq", Value: json.RawMessage(`"1"`)},
	} {
		bad := def
		bad.Checks = []database.CheckDefinition{check}
		if _, err := database.CreateTablePlan(ns, bad); err == nil {
			t.Fatalf("accepted invalid check %#v", check)
		}
	}
}

func TestAdvancedMigrationPlan(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := database.Table{Name: "items", Columns: []database.Column{{Name: "id", Type: "uuid"}, {Name: "rank", Type: "integer", Nullable: true}, {Name: "label", Type: "string"}}}
	def := database.MigrationDefinition{ID: "advanced", Version: 1, Table: "items", ExpectedFingerprint: strings.Repeat("a", 64), Steps: []database.MigrationStep{
		{Kind: "set_default", Name: "rank", Default: json.RawMessage(`7`)},
		{Kind: "set_not_null", Name: "rank"},
		{Kind: "add_check", Check: &database.CheckDefinition{Name: "positive_rank", Column: "rank", Operator: "gte", Value: json.RawMessage(`0`)}},
		{Kind: "drop_not_null", Name: "label"},
		{Kind: "drop_default", Name: "rank"},
	}}
	plan, err := database.BuildMigrationPlan(ns, table, def)
	if err != nil || len(plan) != 5 {
		t.Fatalf("migration: %#v %v", plan, err)
	}
	for i, fragment := range []string{`ALTER COLUMN "rank" SET DEFAULT`, `ALTER COLUMN "rank" SET NOT NULL`, `ADD CONSTRAINT "positive_rank" CHECK`, `ALTER COLUMN "label" DROP NOT NULL`, `ALTER COLUMN "rank" DROP DEFAULT`} {
		if !strings.Contains(plan[i], fragment) {
			t.Fatalf("missing %s: %s", fragment, plan[i])
		}
	}
	for _, step := range []database.MigrationStep{
		{Kind: "set_default", Name: "id", Default: json.RawMessage(`"00000000-0000-4000-8000-000000000001"`)},
		{Kind: "drop_not_null", Name: "_brain_version"},
		{Kind: "set_default", Name: "rank", Default: json.RawMessage(`"7"`)},
		{Kind: "drop_default", Name: "rank", Default: json.RawMessage(`1`)},
		{Kind: "add_index", Index: &database.IndexDefinition{Name: "idx", Columns: []string{"rank"}}, Default: json.RawMessage(`1`)},
	} {
		def.Steps = []database.MigrationStep{step}
		if _, err := database.BuildMigrationPlan(ns, table, def); err == nil {
			t.Fatalf("unsafe migration %#v", step)
		}
	}
}
