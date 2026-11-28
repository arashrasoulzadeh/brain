package database_test

import (
	"errors"
	"reflect"
	"testing"

	"brain/internal/database"
)

func TestSelectNestedFilterGroupsPreservePrecedence(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name", "score"}, FilterColumns: []string{"name", "score"}}
	query := database.Select{
		Columns: []string{"id"},
		Filters: []database.Predicate{
			{Or: []database.Predicate{
				{Column: "name", Operator: "eq", Value: "alice"},
				{And: []database.Predicate{
					{Column: "name", Operator: "eq", Value: "bob"},
					{Column: "score", Operator: "gte", Value: int64(10)},
				}},
			}},
			{Column: "score", Operator: "lt", Value: int64(50)},
		},
		After: "cursor",
		Limit: 10,
	}
	statement, err := database.BuildSelect(namespace, relation, query)
	if err != nil {
		t.Fatal(err)
	}
	expected := `SELECT "id" FROM "` + namespace.Schema + `"."users" WHERE ("name" = $1 OR ("name" = $2 AND "score" >= $3)) AND "score" < $4 AND "id" > $5 ORDER BY "id" ASC LIMIT $6`
	if statement.SQL != expected || !reflect.DeepEqual(statement.Args, []interface{}{"alice", "bob", int64(10), int64(50), "cursor", 11}) {
		t.Fatalf("unexpected statement: %#v", statement)
	}
}

func TestSelectRejectsInvalidOrUnboundedGroups(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}}
	leaf := database.Predicate{Column: "name", Operator: "eq", Value: "alice"}
	deep := leaf
	for i := 0; i < 6; i++ {
		deep = database.Predicate{Or: []database.Predicate{deep}}
	}
	wide := make([]database.Predicate, 32)
	for i := range wide {
		wide[i] = leaf
	}
	cases := []database.Predicate{
		{Or: []database.Predicate{}},
		{And: []database.Predicate{}},
		{And: []database.Predicate{leaf}, Or: []database.Predicate{leaf}},
		{Column: "name", Operator: "eq", Value: "alice", Or: []database.Predicate{leaf}},
		{Value: true, And: []database.Predicate{leaf}},
		{Or: []database.Predicate{{Column: "secret", Operator: "eq", Value: "x"}, leaf}},
		{Or: []database.Predicate{{Column: "name", Operator: "eq OR 1=1", Value: "x"}, leaf}},
		{And: wide},
		deep,
	}
	for i, predicate := range cases {
		if _, err := database.BuildSelect(namespace, relation, database.Select{Columns: []string{"id"}, Filters: []database.Predicate{predicate}, Limit: 1}); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("case %d: unexpected error %v", i, err)
		}
	}
}
