package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestAggregateUsesBoundedInputAndAllowlistedColumns(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "amount"}, FilterColumns: []string{"amount"}}
	statement, err := database.BuildAggregate(namespace, relation, database.Aggregate{
		Metrics: []database.Metric{
			{Function: "count"},
			{Function: "sum", Column: "amount"},
			{Function: "avg", Column: "amount"},
		},
		Filters: []database.Predicate{{Column: "amount", Operator: "gt", Value: "10"}},
		MaxRows: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`pg_catalog.count(*) AS "_brain_count"`,
		`pg_catalog.count(*) AS "m_0"`,
		`pg_catalog.sum("amount") AS "m_1"`,
		`pg_catalog.avg("amount") AS "m_2"`,
		`FROM (SELECT "amount" FROM "` + namespace.Schema + `"."items" WHERE "amount" > $1 LIMIT $2) AS bounded`,
	} {
		if !strings.Contains(statement.SQL, fragment) {
			t.Fatalf("missing %q in %s", fragment, statement.SQL)
		}
	}
	if !reflect.DeepEqual(statement.Args, []interface{}{"10", 101}) {
		t.Fatalf("unexpected args: %#v", statement.Args)
	}
}

func TestAggregateRejectsUnsafeMetricsAndLimits(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "amount"}, FilterColumns: []string{"amount"}}
	cases := []database.Aggregate{
		{Metrics: []database.Metric{{Function: "count"}}, MaxRows: 0},
		{Metrics: []database.Metric{{Function: "count"}}, MaxRows: 1000001},
		{Metrics: []database.Metric{{Function: "sum", Column: "secret"}}, MaxRows: 10},
		{Metrics: []database.Metric{{Function: "sum"}}, MaxRows: 10},
		{Metrics: []database.Metric{{Function: "count(*) OR TRUE --"}}, MaxRows: 10},
		{Metrics: []database.Metric{{Function: "count"}}, Filters: []database.Predicate{{Column: "secret", Operator: "eq", Value: "x"}}, MaxRows: 10},
		{Metrics: nil, MaxRows: 10},
		{Metrics: make([]database.Metric, 9), MaxRows: 10},
	}
	for i, query := range cases {
		if _, err := database.BuildAggregate(namespace, relation, query); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("case %d: unexpected error %v", i, err)
		}
	}
}
