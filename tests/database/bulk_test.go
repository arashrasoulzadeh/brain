package database_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestBulkInsertUsesOneStatementAndDefaults(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := writableUsers()
	rows := []database.BulkRow{
		{ID: "row-1", Fields: map[string]interface{}{"id": "row-1", "name": "a'; SELECT 1; --"}},
		{ID: "row-2", Fields: map[string]interface{}{"id": "row-2"}},
	}
	statement, err := database.BuildBulkInsert(namespace, relation, rows)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statement.SQL, `("id", "name") VALUES ($1, $2), ($3, DEFAULT)`) ||
		strings.Contains(statement.SQL, "SELECT 1;") ||
		!reflect.DeepEqual(statement.Args, []interface{}{"row-1", "a'; SELECT 1; --", "row-2"}) {
		t.Fatalf("unexpected insert: %#v", statement)
	}
}

func TestBulkUpdateAndDeleteUseVersionedNativeStatements(t *testing.T) {
	namespace, _ := database.Names("alpha")
	table := database.Table{Name: "users", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true, Insertable: true},
		{Name: database.VersionColumn, Type: "bigint", Readable: true},
		{Name: "name", Type: "string", Readable: true, Updatable: true},
	}}
	rows := []database.BulkRow{
		{ID: "row-1", Version: 2, Fields: map[string]interface{}{"name": "Alice"}},
		{ID: "row-2", Version: 3, Fields: map[string]interface{}{"name": "Bob"}},
	}
	statements, err := database.BuildBulkUpdate(namespace, table, rows)
	if err != nil || len(statements) != 1 {
		t.Fatalf("bulk update: %#v %v", statements, err)
	}
	statement := statements[0]
	if !strings.Contains(statement.SQL, `FROM (VALUES ($1::UUID, $2::BIGINT, $3::TEXT), ($4::UUID, $5::BIGINT, $6::TEXT))`) ||
		!strings.Contains(statement.SQL, `target."_brain_version" = input."expected"`) ||
		!reflect.DeepEqual(statement.Args, []interface{}{"row-1", int64(2), "Alice", "row-2", int64(3), "Bob"}) {
		t.Fatalf("unexpected update: %#v", statement)
	}
	rows[0].Fields, rows[1].Fields = nil, nil
	deleted, err := database.BuildBulkDelete(namespace, table.Relation(), rows)
	if err != nil || !strings.Contains(deleted.SQL, `USING (VALUES ($1::UUID, $2::BIGINT), ($3::UUID, $4::BIGINT))`) ||
		!strings.Contains(deleted.SQL, `target."_brain_version" = input."expected"`) ||
		!reflect.DeepEqual(deleted.Args, []interface{}{"row-1", int64(2), "row-2", int64(3)}) {
		t.Fatalf("unexpected delete: %#v %v", deleted, err)
	}
}

func TestBulkMutationsRejectUnboundedDuplicateAndUnsafeRows(t *testing.T) {
	namespace, _ := database.Names("alpha")
	relation := writableUsers()
	for _, rows := range [][]database.BulkRow{
		nil,
		make([]database.BulkRow, 101),
		{{ID: "same", Version: 1}, {ID: "same", Version: 2}},
		{{ID: "row-1", Version: 0}},
		{{ID: "row-1", Version: 1, Fields: map[string]interface{}{"name": "unexpected"}}},
	} {
		if _, err := database.BuildBulkDelete(namespace, relation, rows); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("accepted unsafe delete: %#v %v", rows, err)
		}
	}
	for _, rows := range [][]database.BulkRow{
		{{ID: "row-1", Fields: map[string]interface{}{"id": "different"}}},
		{{ID: "row-1", Fields: map[string]interface{}{"id": "row-1", "secret": "x"}}},
		{{ID: "row-1", Version: 1, Fields: map[string]interface{}{"id": "row-1"}}},
	} {
		if _, err := database.BuildBulkInsert(namespace, relation, rows); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("accepted unsafe insert: %#v %v", rows, err)
		}
	}
}
