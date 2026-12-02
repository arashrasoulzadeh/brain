package database_test

import (
	"errors"
	"strings"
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

func TestCommandDecoderRejectsUncoveredBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    string
		payload string
	}{
		{"unknown operation", "records.unknown", `{}`},
		{"oversized command", "records.list", `{"table":"users"}` + strings.Repeat(" ", 256*1024)},
		{"malformed JSON", "records.list", `{"table":`},
		{"null command", "records.list", `null`},
		{"array command", "records.list", `[]`},
		{"empty explicit ordering", "records.list", `{"table":"users","order_by":[]}`},
		{"null explicit ordering", "records.list", `{"table":"users","order_by":null}`},
		{"missing aggregate metrics", "records.aggregate", `{"table":"users"}`},
		{"invalid table identifier", "records.list", `{"table":"users; DROP TABLE users"}`},
		{"missing write fields", "records.insert", `{"table":"users","idempotency_key":"retry"}`},
		{"null write fields", "records.insert", `{"table":"users","fields":null,"idempotency_key":"retry"}`},
		{"zero update version", "records.update", `{"table":"users","id":"00000000-0000-4000-8000-000000000001","version":"0","fields":{"name":"Alice"},"idempotency_key":"retry"}`},
		{"negative delete version", "records.delete", `{"table":"users","id":"00000000-0000-4000-8000-000000000001","version":"-1","idempotency_key":"retry"}`},
		{"overflowing delete version", "records.delete", `{"table":"users","id":"00000000-0000-4000-8000-000000000001","version":"9223372036854775808","idempotency_key":"retry"}`},
		{"negative upsert version", "records.upsert", `{"table":"users","id":"00000000-0000-4000-8000-000000000001","version":"-1","fields":{"name":"Alice"},"idempotency_key":"retry"}`},
		{"empty upsert fields", "records.upsert", `{"table":"users","id":"00000000-0000-4000-8000-000000000001","version":"0","fields":{},"idempotency_key":"retry"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command, err := database.DecodeCommand(tc.kind, []byte(tc.payload))
			if !errors.Is(err, database.ErrQuery) || command.Kind != "" {
				t.Fatalf("invalid command admitted: %#v %v", command, err)
			}
		})
	}
}

func TestCommandDecoderDiscardsAlreadyVerifiedProjectMetadata(t *testing.T) {
	// This is the decoder boundary only. The registry must authenticate both
	// project spellings before calling DecodeCommand.
	for _, payload := range []string{
		`{"table":"users","projectId":"sample"}`,
		`{"table":"users","project_id":"sample"}`,
		`{"table":"users","projectId":"sample","project_id":"sample"}`,
	} {
		command, err := database.DecodeCommand("records.list", []byte(payload))
		if err != nil || command.Kind != "records.list" || command.Table != "users" || command.IsWrite() {
			t.Fatalf("valid scoped command rejected: %#v %v", command, err)
		}
	}
}
