package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestServerCredentialSelectFootprint(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	relation := database.Relation{
		Name: "items", PrimaryKey: "id",
		ReadColumns:   []string{"id", "name", "rank"},
		FilterColumns: []string{"status", "region", "name"},
		SortColumns:   []string{"rank"},
	}
	query := database.Select{
		Columns: []string{"name"}, Limit: 5,
		Filters: []database.Predicate{
			{And: []database.Predicate{
				{Column: "status", Operator: "eq", Value: "active"},
				{Or: []database.Predicate{
					{Column: "region", Operator: "eq", Value: "west"},
					{Column: "region", Operator: "eq", Value: "east"},
				}},
			}},
			{Column: "name", Operator: "ne", Value: "hidden"},
		},
		OrderBy:   []database.Sort{{Column: "rank", Direction: "desc"}},
		SortAfter: []interface{}{10, "previous"},
	}
	ordinary, err := database.BuildSelect(ns, relation, query)
	if err != nil {
		t.Fatal(err)
	}
	for _, databaseName := range []string{"database", "tables"} {
		statement, grant, err := database.BuildServerCredentialSelect(ns, databaseName, relation, query)
		if err != nil || !reflect.DeepEqual(statement, ordinary) {
			t.Fatalf("credential SQL differs from ordinary SQL: %v", err)
		}
		want := database.ServerCredentialGrant{Database: databaseName, Table: "items", Operation: "read", ReadColumns: []string{"id", "name", "rank", "region", "status"}}
		if !reflect.DeepEqual(grant, want) {
			t.Fatalf("incomplete credential footprint: %+v", grant)
		}
		if !strings.HasPrefix(statement.SQL, `SELECT "name", "id", "rank" FROM `) {
			t.Fatal("filter-only columns leaked into projection")
		}
	}
	statement, grant, err := database.BuildServerCredentialSelect(ns, "database", relation, database.Select{
		Columns: []string{"name"}, After: "previous", Descending: true, Limit: 1,
	})
	if err != nil || !reflect.DeepEqual(grant.ReadColumns, []string{"id", "name"}) || !strings.Contains(statement.SQL, `ORDER BY "id" DESC`) {
		t.Fatalf("implicit key footprint: %+v %v", grant, err)
	}
}

func TestServerCredentialSelectRejectsInvalidFootprints(t *testing.T) {
	ns, _ := database.Names("alpha")
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}}
	valid := database.Select{Columns: []string{"name"}, Limit: 1}
	reserved := relation
	reserved.Name = "_brain_private"
	invalidFilter := valid
	invalidFilter.Filters = []database.Predicate{{Column: "secret", Operator: "eq", Value: "value"}}
	invalidProjection := valid
	invalidProjection.Columns = []string{"secret"}
	for _, tc := range []struct {
		name, databaseName string
		relation           database.Relation
		query              database.Select
		want               error
	}{
		{"unrecognized database", "other", relation, valid, database.ErrServerCredential},
		{"reserved table", "database", reserved, valid, database.ErrServerCredential},
		{"invalid filter", "database", relation, invalidFilter, database.ErrQuery},
		{"invalid projection", "database", relation, invalidProjection, database.ErrQuery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statement, grant, err := database.BuildServerCredentialSelect(ns, tc.databaseName, tc.relation, tc.query)
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(statement, database.Statement{}) || !reflect.DeepEqual(grant, database.ServerCredentialGrant{}) {
				t.Fatalf("invalid query admitted: %v", err)
			}
		})
	}
}
