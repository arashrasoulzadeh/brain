package database_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestBulkMutationBuildersRejectInvalidMetadataAndFields(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	table := database.Table{Name: "items", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true, Insertable: true},
		{Name: database.VersionColumn, Type: "bigint", Readable: true},
		{Name: "name", Type: "string", Readable: true, Insertable: true, Updatable: true},
		{Name: "secret", Type: "string", Insertable: true, Updatable: true},
		{Name: "unsupported", Type: "unrecognized", Updatable: true},
	}}
	const id = "00000000-0000-4000-8000-000000000001"
	insert := []database.BulkRow{{ID: id, Fields: map[string]interface{}{"id": id}}}
	update := []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{"name": "ok"}}}
	deleteRows := []database.BulkRow{{ID: id, Version: 1}}
	bad := ns
	bad.Schema = "invalid.schema"
	if got, err := database.BuildBulkInsert(bad, table.Relation(), insert); !errors.Is(err, database.ErrIdentifier) || got.SQL != "" || len(got.Args) != 0 {
		t.Fatalf("invalid insert target: %+v, %v", got, err)
	}
	if got, err := database.BuildBulkUpdate(bad, table, update); !errors.Is(err, database.ErrIdentifier) || got != nil {
		t.Fatalf("invalid update target: %+v, %v", got, err)
	}
	if got, err := database.BuildBulkDelete(bad, table.Relation(), deleteRows); !errors.Is(err, database.ErrIdentifier) || got.SQL != "" || len(got.Args) != 0 {
		t.Fatalf("invalid delete target: %+v, %v", got, err)
	}
	for _, field := range []struct {
		name  string
		value interface{}
	}{
		{database.VersionColumn, int64(1)},
		{"name", math.Inf(1)},
		{"name", map[string]interface{}{"nested": true}},
	} {
		rows := []database.BulkRow{{ID: id, Fields: map[string]interface{}{"id": id, field.name: field.value}}}
		if got, err := database.BuildBulkInsert(ns, table.Relation(), rows); !errors.Is(err, database.ErrQuery) || got.SQL != "" || len(got.Args) != 0 {
			t.Fatalf("invalid insert field %q: %+v, %v", field.name, got, err)
		}
	}
	for _, tc := range []struct {
		name string
		rows []database.BulkRow
	}{
		{"empty batch", nil},
		{"missing version", []database.BulkRow{{ID: id, Fields: map[string]interface{}{"name": "ok"}}}},
		{"empty fields", []database.BulkRow{{ID: id, Version: 1}}},
		{"primary key", []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{"id": id}}}},
		{"version field", []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{database.VersionColumn: int64(2)}}}},
		{"invalid scalar", []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{"name": math.NaN()}}}},
		{"unpublished field", []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{"private": "x"}}}},
		{"unsupported column type", []database.BulkRow{{ID: id, Version: 1, Fields: map[string]interface{}{"unsupported": "x"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := database.BuildBulkUpdate(ns, table, tc.rows); !errors.Is(err, database.ErrQuery) || got != nil {
				t.Fatalf("invalid bulk update: %+v, %v", got, err)
			}
		})
	}
}

func TestBulkUpdateGroupsWriteOnlyFieldsWithoutReadingThem(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	table := database.Table{Name: "items", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true},
		{Name: database.VersionColumn, Type: "bigint", Readable: true},
		{Name: "name", Type: "string", Readable: true, Updatable: true},
		{Name: "secret", Type: "string", Updatable: true},
	}}
	rows := []database.BulkRow{
		{ID: "row-1", Version: 2, Fields: map[string]interface{}{"secret": "hidden"}},
		{ID: "row-2", Version: 3, Fields: map[string]interface{}{"name": "public"}},
		{ID: "row-3", Version: 4, Fields: map[string]interface{}{"secret": nil}},
	}
	got, err := database.BuildBulkUpdate(ns, table, rows)
	if err != nil || len(got) != 2 {
		t.Fatalf("grouped updates: %+v, %v", got, err)
	}
	if !strings.Contains(got[0].SQL, `"name" = input."v_0"`) || !reflect.DeepEqual(got[0].Args, []interface{}{"row-2", int64(3), "public"}) {
		t.Fatalf("unexpected public group: %+v", got[0])
	}
	if !strings.Contains(got[1].SQL, `"secret" = input."v_0"`) || strings.Contains(got[1].SQL, `target."secret"`) || strings.Contains(got[1].SQL, "hidden") || !reflect.DeepEqual(got[1].Args, []interface{}{"row-1", int64(2), "hidden", "row-3", int64(4), nil}) {
		t.Fatalf("unexpected write-only group: %+v", got[1])
	}
	for _, statement := range got {
		if !strings.Contains(statement.SQL, `target."_brain_version" = input."expected"`) || !strings.HasSuffix(statement.SQL, `RETURNING target."id", target."_brain_version"`) {
			t.Fatalf("version fence or return scope lost: %s", statement.SQL)
		}
	}
}
