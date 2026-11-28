package database_test

import (
	"errors"
	"testing"

	"brain/internal/database"
)

func TestCommandRejectsExtraFieldsAndUnsafeWrites(t *testing.T) {
	cases := []struct{ kind, payload string }{
		{"records.list", `{"table":"users","sql":"SELECT * FROM other"}`},
		{"records.list", `{"table":"users","limit":101}`},
		{"records.list", `{"table":"users","filters":[{"column":"name","operator":"eq","value":"x","sql":"x"}]}`},
		{"records.insert", `{"table":"users","fields":{}}`},
		{"records.update", `{"table":"users","id":"invalid","version":"1","fields":{},"idempotency_key":"retry"}`},
		{"records.delete", `{"table":"users","id":"00000000-0000-0000-0000-000000000001","version":1,"idempotency_key":"retry"}`},
	}
	for _, entry := range cases {
		if _, err := database.DecodeCommand(entry.kind, []byte(entry.payload)); !errors.Is(err, database.ErrQuery) && !errors.Is(err, database.ErrIdempotency) {
			t.Fatalf("accepted unsafe command %s: %v", entry.payload, err)
		}
	}
	command, err := database.DecodeCommand("records.insert", []byte(`{"table":"users","fields":{"name":"Alice"},"idempotency_key":"retry"}`))
	if err != nil || !command.IsWrite() || command.Table != "users" {
		t.Fatalf("valid command rejected: %#v %v", command, err)
	}
}

func TestBulkCommandsRejectMixedResourcesAndUnsafeVersions(t *testing.T) {
	cases := []struct{ kind, payload string }{
		{"records.bulk_insert", `{"table":"users","rows":[],"idempotency_key":"bulk"}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"Alice"},"table":"other"}],"idempotency_key":"bulk"}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"Alice"},"project_id":"other"}],"idempotency_key":"bulk"}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"Alice"}}]}`},
		{"records.bulk_update", `{"table":"users","rows":[{"id":"00000000-0000-4000-8000-000000000001","version":1,"fields":{"name":"Alice"}}],"idempotency_key":"bulk"}`},
		{"records.bulk_update", `{"table":"users","rows":[{"id":"00000000-0000-4000-8000-000000000001","version":"1","fields":{}}],"idempotency_key":"bulk"}`},
		{"records.bulk_delete", `{"table":"users","rows":[{"id":"00000000-0000-4000-8000-00000000000a","version":"1"},{"id":"00000000-0000-4000-8000-00000000000A","version":"2"}],"idempotency_key":"bulk"}`},
		{"records.bulk_delete", `{"table":"users","rows":[{"id":"00000000-0000-4000-8000-000000000001","version":"1","fields":{}}],"idempotency_key":"bulk"}`},
	}
	for _, entry := range cases {
		if _, err := database.DecodeCommand(entry.kind, []byte(entry.payload)); !errors.Is(err, database.ErrQuery) && !errors.Is(err, database.ErrIdempotency) {
			t.Fatalf("accepted unsafe command %s: %v", entry.payload, err)
		}
	}
	command, err := database.DecodeCommand("records.bulk_insert", []byte(`{"table":"users","rows":[{"fields":{"name":"Alice"}},{"fields":{"name":"Bob"}}],"idempotency_key":"bulk"}`))
	if err != nil || !command.IsWrite() || len(command.Rows) != 2 {
		t.Fatalf("valid bulk command rejected: %#v %v", command, err)
	}
}
