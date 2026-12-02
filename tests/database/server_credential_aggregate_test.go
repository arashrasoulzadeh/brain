package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestServerCredentialAggregateFootprint(t *testing.T) {
	ns, _ := database.Names("alpha")
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "amount"}, FilterColumns: []string{"region", "status"}}
	query := database.Aggregate{Metrics: []database.Metric{{Function: "sum", Column: "amount"}, {Function: "avg", Column: "amount"}}, Filters: []database.Predicate{{And: []database.Predicate{{Column: "region", Operator: "eq", Value: "west"}, {Or: []database.Predicate{{Column: "status", Operator: "eq", Value: "open"}, {Column: "status", Operator: "is_null"}}}}}}, MaxRows: 10}
	stmt, grant, err := database.BuildServerCredentialAggregate(ns, "database", relation, query)
	if err != nil || !reflect.DeepEqual(grant, database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"amount", "id", "region", "status"}}) {
		t.Fatalf("aggregate footprint = %+v, %v", grant, err)
	}
	if !strings.Contains(stmt.SQL, `FROM (SELECT "amount", "id" FROM `) || !reflect.DeepEqual(stmt.Args, []interface{}{"west", "open", 11}) {
		t.Fatalf("unexpected SQL or args: %+v", stmt)
	}
	ordinary, err := database.BuildAggregate(ns, relation, query)
	if err != nil || ordinary.SQL != strings.Replace(stmt.SQL, `SELECT "amount", "id" FROM`, `SELECT "amount" FROM`, 1) || !reflect.DeepEqual(ordinary.Args, stmt.Args) {
		t.Fatalf("ordinary aggregate changed: %+v, %v", ordinary, err)
	}
	for _, metrics := range [][]database.Metric{{{Function: "count"}}, {{Function: "count", Column: "id"}}} {
		count, grant, err := database.BuildServerCredentialAggregate(ns, "tables", relation, database.Aggregate{Metrics: metrics, MaxRows: 1})
		if err != nil || !strings.Contains(count.SQL, `FROM (SELECT "id" FROM `) || !reflect.DeepEqual(grant.ReadColumns, []string{"id"}) {
			t.Fatalf("row count lacked key permission: %+v, %v", grant, err)
		}
	}
}

func TestServerCredentialAggregateRejectsUnapprovedFootprints(t *testing.T) {
	ns, _ := database.Names("alpha")
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "amount"}}
	noKey := relation
	noKey.ReadColumns = []string{"amount"}
	otherKey := relation
	otherKey.PrimaryKey = "amount"
	reserved := relation
	reserved.Name = "_brain_private"
	count := database.Aggregate{Metrics: []database.Metric{{Function: "count"}}, MaxRows: 10}
	for _, tc := range []struct {
		name, db string
		relation database.Relation
		query    database.Aggregate
		want     error
	}{
		{"missing key read", "database", noKey, count, database.ErrQuery},
		{"unmanaged key", "database", otherKey, count, database.ErrServerCredential},
		{"reserved table", "database", reserved, count, database.ErrServerCredential},
		{"invalid database", "other", relation, count, database.ErrServerCredential},
		{"unknown metric", "database", relation, database.Aggregate{Metrics: []database.Metric{{Function: "sum", Column: "private"}}, MaxRows: 10}, database.ErrQuery},
		{"unknown filter", "database", relation, database.Aggregate{Metrics: count.Metrics, Filters: []database.Predicate{{Column: "private", Operator: "eq", Value: "x"}}, MaxRows: 10}, database.ErrQuery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmt, grant, err := database.BuildServerCredentialAggregate(ns, tc.db, tc.relation, tc.query)
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(stmt, database.Statement{}) || !reflect.DeepEqual(grant, database.ServerCredentialGrant{}) {
				t.Fatalf("invalid aggregate returned statement or grant: %v", err)
			}
		})
	}
}
