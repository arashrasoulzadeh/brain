package database_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"brain/internal/database"
)

func TestSelectBoundsFinalProjectionAcrossCredentialPaths(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	columns := make([]string, 128)
	for i := range columns {
		columns[i] = fmt.Sprintf("column_%d", i)
	}
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: append(append([]string{}, columns...), "id"), SortColumns: []string{columns[127]}}
	for _, tc := range []struct {
		name  string
		query database.Select
		valid bool
	}{
		{"implicit key at limit", database.Select{Columns: columns[:127], Limit: 1}, true},
		{"implicit key overflow", database.Select{Columns: columns, Limit: 1}, false},
		{"explicit key at limit", database.Select{Columns: append(append([]string{}, columns[:127]...), "id"), Limit: 1}, true},
		{"implicit sort at limit", database.Select{Columns: columns[:126], Limit: 1, OrderBy: []database.Sort{{Column: columns[127], Direction: "asc"}}}, true},
		{"implicit sort overflow", database.Select{Columns: columns[:127], Limit: 1, OrderBy: []database.Sort{{Column: columns[127], Direction: "asc"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ordinary, err := database.BuildSelect(ns, relation, tc.query)
			credential, grant, credentialErr := database.BuildServerCredentialSelect(ns, "database", relation, tc.query)
			if !tc.valid {
				if !errors.Is(err, database.ErrQuery) || !errors.Is(credentialErr, database.ErrQuery) || !reflect.DeepEqual(ordinary, database.Statement{}) || !reflect.DeepEqual(credential, database.Statement{}) || !reflect.DeepEqual(grant, database.ServerCredentialGrant{}) {
					t.Fatalf("overflow admitted: ordinary=%v credential=%v", err, credentialErr)
				}
				return
			}
			if err != nil || credentialErr != nil || !reflect.DeepEqual(ordinary, credential) || len(grant.ReadColumns) != 128 {
				t.Fatalf("valid boundary rejected: ordinary=%v credential=%v columns=%d", err, credentialErr, len(grant.ReadColumns))
			}
		})
	}
}
