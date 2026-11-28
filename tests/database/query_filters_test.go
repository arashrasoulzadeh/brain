package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestSelectMembershipRangeAndLiteralStringFilters(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name", "score"}, FilterColumns: []string{"name", "score"}}
	query := database.Select{
		Columns: []string{"id"},
		Filters: []database.Predicate{
			{Column: "score", Operator: "in", Value: []interface{}{int64(1), int64(2)}},
			{Column: "score", Operator: "not_in", Value: []interface{}{int64(3)}},
			{Column: "score", Operator: "between", Value: []interface{}{int64(0), int64(10)}},
			{Column: "name", Operator: "contains", Value: "%_' OR 1=1 --"},
			{Column: "name", Operator: "starts_with", Value: "a"},
			{Column: "name", Operator: "ends_with", Value: "z"},
		},
		Limit: 10,
	}
	statement, err := database.BuildSelect(namespace, relation, query)
	if err != nil {
		t.Fatal(err)
	}
	expected := `SELECT "id" FROM "` + namespace.Schema + `"."users" WHERE "score" IN ($1, $2) AND "score" NOT IN ($3) AND "score" BETWEEN $4 AND $5 AND pg_catalog.strpos("name", $6) > 0 AND pg_catalog.starts_with("name", $7) AND pg_catalog.right("name", pg_catalog.length($8)) = $8 ORDER BY "id" ASC LIMIT $9`
	args := []interface{}{int64(1), int64(2), int64(3), int64(0), int64(10), "%_' OR 1=1 --", "a", "z", 11}
	if statement.SQL != expected || !reflect.DeepEqual(statement.Args, args) {
		t.Fatalf("unexpected statement: %#v", statement)
	}
}

func TestSelectRejectsInvalidCollectionAndStringFilters(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}}
	oversized := make([]interface{}, 101)
	for i := range oversized {
		oversized[i] = "x"
	}
	cases := []database.Predicate{
		{Column: "name", Operator: "in", Value: []interface{}{}},
		{Column: "name", Operator: "not_in", Value: oversized},
		{Column: "name", Operator: "in", Value: []interface{}{nil}},
		{Column: "name", Operator: "in", Value: "x"},
		{Column: "name", Operator: "between", Value: []interface{}{"x"}},
		{Column: "name", Operator: "between", Value: []interface{}{"x", "y", "z"}},
		{Column: "name", Operator: "between", Value: []interface{}{"x", nil}},
		{Column: "name", Operator: "contains", Value: 12},
		{Column: "name", Operator: "starts_with", Value: strings.Repeat("x", 65537)},
		{Column: "name", Operator: "ends_with", Value: "x\x00"},
		{Column: "secret", Operator: "in", Value: []interface{}{"x"}},
		{Column: "name", Operator: "in) OR TRUE --", Value: []interface{}{"x"}},
	}
	for i, predicate := range cases {
		if _, err := database.BuildSelect(namespace, relation, database.Select{Columns: []string{"id"}, Filters: []database.Predicate{predicate}, Limit: 1}); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("case %d: unexpected error %v", i, err)
		}
	}
}
