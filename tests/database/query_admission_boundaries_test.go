package database_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestSelectRejectsInvalidFilterAndCursorAdmission(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "value", "a", "b", "c"}, FilterColumns: []string{"value"}, SortColumns: []string{"id", "value", "a", "b", "c"}}
	leaf := database.Predicate{Column: "value", Operator: "eq", Value: "ok"}
	children := make([]database.Predicate, 31)
	for i := range children {
		children[i] = leaf
	}
	for _, tc := range []struct {
		name  string
		query database.Select
	}{
		{"missing filter column", database.Select{Filters: []database.Predicate{{Operator: "eq", Value: "ok"}}}},
		{"missing filter operator", database.Select{Filters: []database.Predicate{{Column: "value", Value: "ok"}}}},
		{"exhausted nested node budget", database.Select{Filters: []database.Predicate{{And: children}, leaf}}},
		{"null predicate with value", database.Select{Filters: []database.Predicate{{Column: "value", Operator: "is_null", Value: "ok"}}}},
		{"non-scalar comparison", database.Select{Filters: []database.Predicate{{Column: "value", Operator: "eq", Value: math.NaN()}}}},
		{"too many sort terms", database.Select{OrderBy: []database.Sort{{Column: "id", Direction: "asc"}, {Column: "value", Direction: "asc"}, {Column: "a", Direction: "asc"}, {Column: "b", Direction: "asc"}, {Column: "c", Direction: "asc"}}}},
		{"invalid composite cursor", database.Select{OrderBy: []database.Sort{{Column: "value", Direction: "asc"}}, SortAfter: []interface{}{map[string]interface{}{"invalid": true}, "id"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := tc.query
			q.Columns = []string{"id"}
			q.Limit = 10
			stmt, err := database.BuildSelect(ns, relation, q)
			if !errors.Is(err, database.ErrQuery) || stmt.SQL != "" || len(stmt.Args) != 0 {
				t.Fatalf("invalid query produced SQL or arguments: %v", err)
			}
		})
	}
	unreadable := relation
	unreadable.ReadColumns = []string{"value"}
	if stmt, err := database.BuildSelect(ns, unreadable, database.Select{Columns: []string{"value"}, Limit: 10}); !errors.Is(err, database.ErrQuery) || stmt.SQL != "" || len(stmt.Args) != 0 {
		t.Fatalf("unreadable stable key accepted: %v", err)
	}
	// The exact node limit remains valid and every value is bound.
	q := database.Select{Columns: []string{"id"}, Filters: []database.Predicate{{And: children}}, Limit: 10}
	stmt, err := database.BuildSelect(ns, relation, q)
	if err != nil || len(stmt.Args) != 32 || stmt.Args[31] != 11 || !strings.Contains(stmt.SQL, "LIMIT $32") {
		t.Fatalf("exact node limit rejected: %v", err)
	}
	q = database.Select{Columns: []string{"id"}, OrderBy: []database.Sort{{Column: "value", Direction: "asc"}, {Column: "a", Direction: "asc"}, {Column: "b", Direction: "asc"}, {Column: "c", Direction: "asc"}}, SortAfter: []interface{}{nil, nil, nil, nil, "last-id"}, Limit: 10}
	stmt, err = database.BuildSelect(ns, relation, q)
	if err != nil || !reflect.DeepEqual(stmt.Args, []interface{}{"last-id", 11}) || !strings.Contains(stmt.SQL, `"value" IS NULL AND "a" IS NULL AND "b" IS NULL AND "c" IS NULL AND "id" > $1`) {
		t.Fatalf("valid null cursor rejected: %v", err)
	}
	q = database.Select{Columns: []string{"id"}, Filters: []database.Predicate{{Column: "value", Operator: "is_not_null"}}, Limit: 10}
	stmt, err = database.BuildSelect(ns, relation, q)
	if err != nil || !reflect.DeepEqual(stmt.Args, []interface{}{11}) || !strings.Contains(stmt.SQL, `"value" IS NOT NULL`) {
		t.Fatalf("non-null predicate not compiled: %v", err)
	}

}
