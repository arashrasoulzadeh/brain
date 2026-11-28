package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func exposureTable() database.Table {
	return database.Table{Name: "items", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true},
		{Name: "name", Type: "string", Readable: true},
		{Name: "owner", Type: "string", Readable: true},
		{Name: "secret", Type: "string", Readable: true},
		{Name: "details", Type: "json", Readable: true},
	}}
}

func TestPublishedReadRestrictsProjectionFilterAndSort(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := exposureTable()
	policy := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"id"}, SortColumns: []string{"name"}}
	relation, err := database.PublishedRelation(table, policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.BuildSelect(ns, relation, database.Select{Columns: []string{"name"}, Limit: 10, OrderBy: []database.Sort{{Column: "name", Direction: "asc"}}}); err != nil {
		t.Fatal(err)
	}
	for _, query := range []database.Select{
		{Columns: []string{"secret"}, Limit: 10},
		{Columns: []string{"name"}, Limit: 10, Filters: []database.Predicate{{Column: "secret", Operator: "eq", Value: "x"}}},
		{Columns: []string{"name"}, Limit: 10, Filters: []database.Predicate{{Column: "name", Operator: "eq", Value: "x"}}},
		{Columns: []string{"name"}, Limit: 10, OrderBy: []database.Sort{{Column: "secret", Direction: "asc"}}},
	} {
		if _, err := database.BuildSelect(ns, relation, query); err == nil {
			t.Fatalf("exposed a forbidden column: %#v", query)
		}
	}
	for _, invalid := range []database.ReadExposure{
		{Mode: "public", ReadColumns: []string{"name"}},
		{Mode: "public", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"secret"}},
		{Mode: "public", ReadColumns: []string{"id", "details"}, SortColumns: []string{"details"}},
		{Mode: "owner", OwnerColumn: "id", ReadColumns: []string{"id"}},
		{Mode: "owner", OwnerColumn: "owner; DROP TABLE items", ReadColumns: []string{"id"}},
		{Mode: "private", ReadColumns: []string{"id"}},
	} {
		if _, err := database.PublishedRelation(table, invalid); err == nil {
			t.Fatalf("accepted invalid publication: %#v", invalid)
		}
	}
}

func TestReadExposurePoliciesAreSelectOnly(t *testing.T) {
	ns, _ := database.Names("alpha")
	for _, mode := range []string{"private", "public", "authenticated", "owner"} {
		policy := database.ReadExposure{Mode: mode}
		if mode != "private" {
			policy.ReadColumns = []string{"id", "name"}
		}
		if mode == "owner" {
			policy.OwnerColumn = "owner"
		}
		plan, err := database.ReadExposurePlan(ns, exposureTable(), policy)
		if err != nil {
			t.Fatal(err)
		}
		sql := strings.Join(plan, "\n")
		if !strings.Contains(sql, "DROP POLICY IF EXISTS _brain_published_read") {
			t.Fatal(sql)
		}
		if mode == "private" {
			if strings.Contains(sql, "CREATE POLICY _brain_published_read") {
				t.Fatal(sql)
			}
		} else if !strings.Contains(sql, "CREATE POLICY _brain_published_read") || !strings.Contains(sql, "FOR SELECT TO") {
			t.Fatal(sql)
		}
		if mode == "owner" && !strings.Contains(sql, `"owner" COLLATE pg_catalog."C"`) {
			t.Fatal(sql)
		}
	}
}
