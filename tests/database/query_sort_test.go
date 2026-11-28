package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestCompositeSortUsesNullSafeKeysetAndStableTieBreaker(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name", "score"}, SortColumns: []string{"id", "name", "score"}}
	query := database.Select{
		Columns:   []string{"name"},
		OrderBy:   []database.Sort{{Column: "score", Direction: "desc"}, {Column: "name", Direction: "asc"}},
		SortAfter: []interface{}{int64(10), "alice", "cursor"},
		Limit:     10,
	}
	statement, err := database.BuildSelect(namespace, relation, query)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`SELECT "name", "id", "score" FROM `,
		`"score" < $1 OR "score" IS NULL`,
		`"score" = $1 AND ("name" > $2 OR "name" IS NULL)`,
		`"score" = $1 AND "name" = $2 AND "id" > $3`,
		`ORDER BY "score" DESC NULLS LAST, "name" ASC NULLS LAST, "id" ASC NULLS LAST LIMIT $4`,
	} {
		if !strings.Contains(statement.SQL, fragment) {
			t.Fatalf("missing %q in %s", fragment, statement.SQL)
		}
	}
	if !reflect.DeepEqual(statement.Args, []interface{}{int64(10), "alice", "cursor", 11}) {
		t.Fatalf("unexpected args: %#v", statement.Args)
	}
	query.SortAfter[0] = nil
	statement, err = database.BuildSelect(namespace, relation, query)
	if err != nil || !strings.Contains(statement.SQL, `"score" IS NULL AND ("name" > $1 OR "name" IS NULL)`) || !reflect.DeepEqual(statement.Args, []interface{}{"alice", "cursor", 11}) {
		t.Fatalf("null keyset: %#v %v", statement, err)
	}
}

func TestCompositeSortRejectsUnauthorizedAndMalformedOrders(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name", "secret"}, SortColumns: []string{"id", "name", "hidden"}}
	cases := []database.Select{
		{OrderBy: []database.Sort{{Column: "secret", Direction: "asc"}}},
		{OrderBy: []database.Sort{{Column: "hidden", Direction: "asc"}}},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc; DROP TABLE users"}}},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc"}, {Column: "name", Direction: "desc"}}},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc"}}, Descending: true},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc"}}, After: "legacy"},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc"}}, SortAfter: []interface{}{"x"}},
		{OrderBy: []database.Sort{{Column: "name", Direction: "asc"}}, SortAfter: []interface{}{"x", nil}},
		{SortAfter: []interface{}{"x"}},
	}
	for i, query := range cases {
		query.Columns = []string{"id"}
		query.Limit = 10
		if _, err := database.BuildSelect(namespace, relation, query); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("case %d: unexpected error %v", i, err)
		}
	}
}
