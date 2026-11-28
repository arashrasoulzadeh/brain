package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func writableUsers() database.WritableRelation {
	return database.WritableRelation{
		Relation:      database.Relation{Name: "users", PrimaryKey: "id", ReadColumns: []string{"id", "name", database.VersionColumn}},
		InsertColumns: []string{"id", "name"},
		UpdateColumns: []string{"name"},
	}
}

func TestUpdateUsesStableKeyAndRecordVersion(t *testing.T) {
	namespace, _ := database.Names("alpha")
	value := "a'; SELECT 1; --"
	statement, err := database.BuildUpdate(namespace, writableUsers(), "row-1", 7, map[string]interface{}{"name": value})
	if err != nil {
		t.Fatal(err)
	}
	expected := `UPDATE "` + namespace.Schema + `"."users" SET "name" = $1, "_brain_version" = "_brain_version" + 1 WHERE "id" = $2 AND "_brain_version" = $3 RETURNING "id", "_brain_version"`
	if statement.SQL != expected || strings.Contains(statement.SQL, value) || !reflect.DeepEqual(statement.Args, []interface{}{value, "row-1", int64(7)}) {
		t.Fatalf("unexpected statement: %#v", statement)
	}
}

func TestMutationsRejectUnapprovedFieldsAndVersions(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := writableUsers()
	for _, fields := range []map[string]interface{}{
		{"id": "other"},
		{database.VersionColumn: 1},
		{"secret": "value"},
		{"name": []string{"unsupported"}},
		{},
	} {
		if _, err := database.BuildUpdate(namespace, relation, "row-1", 7, fields); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("accepted invalid update %#v: %v", fields, err)
		}
	}
	if _, err := database.BuildInsert(namespace, relation, map[string]interface{}{database.VersionColumn: 1}); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("accepted client-supplied version: %v", err)
	}
	if _, err := database.BuildDelete(namespace, relation, "row-1", 0); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("accepted invalid version: %v", err)
	}
}

func TestInsertAndDeleteAreParameterized(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := writableUsers()
	insert, err := database.BuildInsert(namespace, relation, map[string]interface{}{"name": "Alice", "id": "row-1"})
	if err != nil || !strings.Contains(insert.SQL, `("id", "name") VALUES ($1, $2)`) || !reflect.DeepEqual(insert.Args, []interface{}{"row-1", "Alice"}) {
		t.Fatalf("insert = %#v, %v", insert, err)
	}
	deleted, err := database.BuildDelete(namespace, relation, "row-1", 2)
	if err != nil || !strings.Contains(deleted.SQL, `WHERE "id" = $1 AND "_brain_version" = $2`) || !reflect.DeepEqual(deleted.Args, []interface{}{"row-1", int64(2)}) {
		t.Fatalf("delete = %#v, %v", deleted, err)
	}
}
