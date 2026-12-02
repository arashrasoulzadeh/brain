package database_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"brain/internal/database"
)

func credentialWritableRelation() database.WritableRelation {
	return database.WritableRelation{
		Relation:      database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", database.VersionColumn, "name", "rank"}},
		InsertColumns: []string{"id", "name", "rank", "_brain_created_at"},
		UpdateColumns: []string{"name", "rank"},
	}
}

func TestServerCredentialMutationFootprint(t *testing.T) {
	ns, _ := database.Names("alpha")
	relation := credentialWritableRelation()
	fields := map[string]interface{}{"rank": 7, "name": "x'; DROP TABLE items; --"}
	for _, op := range []string{"insert", "update", "delete"} {
		t.Run(op, func(t *testing.T) {
			var want database.Statement
			var err error
			var id interface{}
			var version int64
			values := fields
			writes := []string{"name", "rank"}
			switch op {
			case "insert":
				want, err = database.BuildInsert(ns, relation, fields)
			case "update":
				id, version = "row-1", 2
				want, err = database.BuildUpdate(ns, relation, id, version, fields)
			case "delete":
				id, version, values, writes = "row-1", 2, nil, nil
				want, err = database.BuildDelete(ns, relation, id, version)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, db := range []string{"database", "tables"} {
				stmt, grant, err := database.BuildServerCredentialMutation(ns, db, relation, op, id, version, values)
				if err != nil || !reflect.DeepEqual(stmt, want) {
					t.Fatalf("credential statement differs: %v", err)
				}
				wantGrant := database.ServerCredentialGrant{Database: db, Table: "items", Operation: op, ReadColumns: []string{database.VersionColumn, "id"}, WriteColumns: writes}
				if !reflect.DeepEqual(grant, wantGrant) {
					t.Fatalf("unexpected footprint: %+v", grant)
				}
			}
		})
	}
}

func TestServerCredentialMutationRejectsUnsupportedEffects(t *testing.T) {
	ns, _ := database.Names("alpha")
	relation := credentialWritableRelation()
	fields := map[string]interface{}{"name": "value"}
	reserved := relation
	reserved.Name = "_brain_private"
	otherKey := relation
	otherKey.PrimaryKey = "name"
	oversized := make(map[string]interface{}, 129)
	for i := 0; i < 129; i++ {
		oversized[fmt.Sprintf("column_%d", i)] = i
	}
	for _, tc := range []struct {
		name, db, op string
		relation     database.WritableRelation
		id           interface{}
		version      int64
		fields       map[string]interface{}
		want         error
	}{
		{"oversized fields", "database", "insert", relation, nil, 0, oversized, database.ErrServerCredential},
		{"read operation", "database", "read", relation, nil, 0, nil, database.ErrServerCredential},
		{"explicit id", "database", "insert", relation, nil, 0, map[string]interface{}{"id": "foreign"}, database.ErrServerCredential},
		{"internal timestamp", "database", "insert", relation, nil, 0, map[string]interface{}{"_brain_created_at": "x"}, database.ErrServerCredential},
		{"empty insert", "database", "insert", relation, nil, 0, nil, database.ErrServerCredential},
		{"unexpected insert target", "database", "insert", relation, "row-1", 0, fields, database.ErrQuery},
		{"unexpected insert version", "database", "insert", relation, nil, 1, fields, database.ErrQuery},
		{"delete fields", "database", "delete", relation, "row-1", 1, fields, database.ErrQuery},
		{"unknown operation", "database", "bulk_insert", relation, nil, 0, fields, database.ErrServerCredential},
		{"upsert", "database", "upsert", relation, "row-1", 1, fields, database.ErrServerCredential},
		{"unknown database", "other", "insert", relation, nil, 0, fields, database.ErrServerCredential},
		{"reserved table", "database", "insert", reserved, nil, 0, fields, database.ErrServerCredential},
		{"unmanaged primary key", "database", "insert", otherKey, nil, 0, fields, database.ErrServerCredential},
		{"unapproved write", "database", "update", relation, "row-1", 1, map[string]interface{}{"secret": "x"}, database.ErrQuery},
		{"invalid version", "database", "delete", relation, "row-1", 0, nil, database.ErrQuery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmt, grant, err := database.BuildServerCredentialMutation(ns, tc.db, tc.relation, tc.op, tc.id, tc.version, tc.fields)
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(stmt, database.Statement{}) || !reflect.DeepEqual(grant, database.ServerCredentialGrant{}) {
				t.Fatalf("unexpected admission: %v", err)
			}
		})
	}
}
