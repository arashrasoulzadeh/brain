package database_test

import (
	"errors"
	"reflect"
	"testing"

	"brain/internal/database"
)

func TestCompileServerCredentialCommand(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	table := database.Table{Name: "items", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true},
		{Name: database.VersionColumn, Type: "bigint", Readable: true},
		{Name: "name", Type: "string", Readable: true, Insertable: true, Updatable: true},
		{Name: "rank", Type: "integer", Readable: true, Insertable: true, Updatable: true},
	}}
	for _, tc := range []struct {
		name, kind, payload string
		read, write         []string
		want                error
	}{
		{"list", "records.list", `{"table":"items","columns":["name"],"filters":[{"column":"rank","operator":"gt","value":1}]}`, []string{"id", "name", "rank"}, nil, nil},
		{"implicit projection", "records.list", `{"table":"items"}`, []string{database.VersionColumn, "id", "name", "rank"}, nil, nil},
		{"get", "records.get", `{"table":"items","id":"00000000-0000-4000-8000-000000000001","columns":["name"]}`, []string{"id", "name"}, nil, nil},
		{"aggregate", "records.aggregate", `{"table":"items","metrics":[{"function":"count"}],"filters":[{"column":"rank","operator":"gt","value":1}]}`, []string{"id", "rank"}, nil, nil},
		{"insert", "records.insert", `{"table":"items","fields":{"name":"ok","rank":2},"idempotency_key":"retry"}`, []string{database.VersionColumn, "id"}, []string{"name", "rank"}, nil},
		{"update", "records.update", `{"table":"items","id":"00000000-0000-4000-8000-000000000001","version":"2","fields":{"rank":3},"idempotency_key":"retry"}`, []string{database.VersionColumn, "id"}, []string{"rank"}, nil},
		{"delete", "records.delete", `{"table":"items","id":"00000000-0000-4000-8000-000000000001","version":"2","idempotency_key":"retry"}`, []string{database.VersionColumn, "id"}, nil, nil},
		{"invalid filter type", "records.list", `{"table":"items","filters":[{"column":"rank","operator":"eq","value":"bad"}]}`, nil, nil, database.ErrQuery},
		{"foreign table", "records.list", `{"table":"other"}`, nil, nil, database.ErrServerCredential},
		{"unsupported upsert", "records.upsert", `{"table":"items","id":"00000000-0000-4000-8000-000000000001","version":"0","fields":{"name":"ok"},"idempotency_key":"retry"}`, nil, nil, database.ErrServerCredential},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command, err := database.DecodeCommand(tc.kind, []byte(tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			statement, grant, err := database.CompileServerCredentialCommand(ns, "database", table, command)
			if !errors.Is(err, tc.want) {
				t.Fatalf("compile: %v", err)
			}
			if tc.want != nil {
				if statement.SQL != "" || grant.Table != "" {
					t.Fatal("denied command returned an executable statement or grant")
				}
				return
			}
			if statement.SQL == "" || grant.Table != table.Name || !reflect.DeepEqual(grant.ReadColumns, tc.read) || !reflect.DeepEqual(grant.WriteColumns, tc.write) {
				t.Fatalf("incorrect statement footprint: %+v", grant)
			}
		})
	}
}
