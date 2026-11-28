package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestSelectUsesBoundParametersAndStableKey(t *testing.T) {
	namespace, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}}
	value := "'; DROP TABLE users; --"
	statement, err := database.BuildSelect(namespace, relation, database.Select{
		Columns: []string{"name"},
		Filters: []database.Predicate{{Column: "name", Operator: "eq", Value: value}},
		After:   "previous",
		Limit:   10,
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := `SELECT "name", "id" FROM "` + namespace.Schema + `"."users" WHERE "name" = $1 AND "id" > $2 ORDER BY "id" ASC LIMIT $3`
	if statement.SQL != expected || strings.Contains(statement.SQL, value) || !reflect.DeepEqual(statement.Args, []interface{}{value, "previous", 11}) {
		t.Fatalf("unexpected statement: %#v", statement)
	}
}

func TestSelectRejectsUnauthorizedAndUnboundedQueries(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}}
	cases := []database.Select{
		{Columns: []string{"id"}, Limit: 101},
		{Columns: []string{"secret"}, Limit: 1},
		{Columns: []string{"id", "id"}, Limit: 1},
		{Columns: []string{"id"}, Limit: 1, Filters: []database.Predicate{{Column: "secret", Operator: "eq", Value: "x"}}},
		{Columns: []string{"id"}, Limit: 1, Filters: []database.Predicate{{Column: "name", Operator: "eq OR 1=1", Value: "x"}}},
		{Columns: []string{"id"}, Limit: 1, Filters: []database.Predicate{{Column: "name", Operator: "eq", Value: nil}}},
		{Columns: []string{"id"}, Limit: 1, After: []string{"invalid"}},
	}
	for i, query := range cases {
		if _, err := database.BuildSelect(namespace, relation, query); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("case %d: unexpected error %v", i, err)
		}
	}
	relation.Name = "users; DROP TABLE users"
	if _, err := database.BuildSelect(namespace, relation, database.Select{Columns: []string{"id"}, Limit: 1}); !errors.Is(err, database.ErrIdentifier) {
		t.Fatalf("unsafe table accepted: %v", err)
	}
}
