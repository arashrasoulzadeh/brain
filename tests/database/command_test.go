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

func TestCommandRejectsAmbiguousJSONKeys(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    string
		payload string
	}{
		{"duplicate table", "records.list", `{"table":"private","table":"users"}`},
		{"escaped duplicate table", "records.list", `{"table":"private","\u0074able":"users"}`},
		{"duplicate retry key", "records.insert", `{"table":"users","fields":{},"idempotency_key":"first","idempotency_key":"second"}`},
		{"duplicate nested record field", "records.insert", `{"table":"users","fields":{"name":"first","name":"second"},"idempotency_key":"retry"}`},
		{"duplicate nested JSON field", "records.insert", `{"table":"users","fields":{"metadata":{"value":1,"value":2}},"idempotency_key":"retry"}`},
		{"duplicate bulk fields", "records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"first"},"fields":{"name":"second"}}],"idempotency_key":"retry"}`},
		{"duplicate child operation", "records.transaction", `{"idempotency_key":"retry","operations":[{"operation":"records.delete","operation":"records.insert","payload":{"table":"users","fields":{}}}]}`},
		{"duplicate child table", "records.transaction", `{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"private","\u0074able":"users","fields":{}}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command, err := database.DecodeCommand(tc.kind, []byte(tc.payload))
			if !errors.Is(err, database.ErrQuery) || command.Kind != "" {
				t.Fatalf("ambiguous command admitted: %#v %v", command, err)
			}
			if tc.kind == "records.transaction" {
				bound, err := database.BindFunctionTransaction("writeNotes", []byte(tc.payload))
				if !errors.Is(err, database.ErrQuery) || bound != nil {
					t.Fatalf("ambiguous staged transaction admitted: %s %v", bound, err)
				}
			}
		})
	}
	// A repeated key in separate objects is not ambiguous. Case-sensitive
	// keys and lossless numeric values in JSON columns are preserved.
	payload := `{"table":"users","rows":[{"fields":{"metadata":{"value":9007199254740993,"Value":null}}},{"fields":{"metadata":{"value":[true,false,{"value":2}]}}}],"idempotency_key":"retry"}`
	command, err := database.DecodeCommand("records.bulk_insert", []byte(payload))
	if err != nil || len(command.Rows) != 2 {
		t.Fatalf("unambiguous nested objects rejected: %#v %v", command, err)
	}
	staged := `{"idempotency_key":"first","\u0069dempotency_key":"second","operations":[{"operation":"records.insert","payload":{"table":"users","fields":{}}}]}`
	if bound, err := database.BindFunctionTransaction("writeNotes", []byte(staged)); !errors.Is(err, database.ErrQuery) || bound != nil {
		t.Fatalf("ambiguous staged retry key admitted: %s %v", bound, err)
	}
}

func TestCommandRejectsInvalidUTF8BeforeCanonicalization(t *testing.T) {
	// encoding/json substitutes U+FFFD for malformed bytes. Reject them
	// instead of silently changing a record value or its retry identity.
	for _, tc := range []struct {
		kind    string
		payload string
	}{
		{"records.insert", `{"table":"users","fields":{"name":"` + "\xff" + `"},"idempotency_key":"retry"}`},
		{"records.insert", `{"table":"users","fields":{"metadata":{"` + "\xc0\xaf" + `":1}},"idempotency_key":"retry"}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"` + "\xed\xa0\x80" + `"}}],"idempotency_key":"retry"}`},
		{"records.transaction", `{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"users","fields":{"name":"` + "\xf0\x9f" + `"}}}]}`},
	} {
		command, err := database.DecodeCommand(tc.kind, []byte(tc.payload))
		if !errors.Is(err, database.ErrQuery) || command.Kind != "" {
			t.Fatalf("malformed UTF-8 admitted: %s %v", tc.kind, err)
		}
		if tc.kind == "records.transaction" {
			if bound, err := database.BindFunctionTransaction("writeNotes", []byte(tc.payload)); bound != nil || !errors.Is(err, database.ErrQuery) {
				t.Fatalf("malformed staged transaction admitted: %s %v", bound, err)
			}
		}
	}
	for _, name := range []string{"سلام", "東京", "café", "�", "🎮"} {
		payload := `{"table":"users","fields":{"name":"` + name + `"},"idempotency_key":"retry"}`
		command, err := database.DecodeCommand("records.insert", []byte(payload))
		if err != nil || command.Fields["name"] != name {
			t.Fatalf("valid UTF-8 changed: %q %v", name, err)
		}
	}
}

func TestCommandRejectsCaseAliasedStructMembers(t *testing.T) {
	for _, tc := range []struct {
		kind    string
		payload string
	}{
		{"records.list", `{"table":"users","filters":[{"column":"name","Column":"rank","operator":"eq","value":"a"}]}`},
		{"records.list", `{"table":"users","filters":[{"AND":[{"column":"name","operator":"eq","Operator":"ne","value":"a"}]}]}`},
		{"records.list", `{"table":"users","order_by":[{"column":"name","direction":"asc","Direction":"desc"}]}`},
		{"records.aggregate", `{"table":"users","metrics":[{"function":"count","Function":"sum"}]}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"fields":{"name":"first"},"Fieldſ":{"name":"second"}}],"idempotency_key":"retry"}`},
		{"records.transaction", `{"idempotency_key":"retry","operations":[{"operation":"records.delete","Operation":"records.insert","payload":{"table":"users","fields":{}}}]}`},
		{"records.transaction", `{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"users","fields":{}},"Payload":{"table":"other_users","fields":{}}}]}`},
	} {
		command, err := database.DecodeCommand(tc.kind, []byte(tc.payload))
		if !errors.Is(err, database.ErrQuery) || command.Kind != "" {
			t.Fatalf("case-aliased struct admitted: %s %v", tc.kind, err)
		}
		if tc.kind == "records.transaction" {
			if bound, err := database.BindFunctionTransaction("writeNotes", []byte(tc.payload)); bound != nil || !errors.Is(err, database.ErrQuery) {
				t.Fatalf("case-aliased staged transaction admitted: %s %v", bound, err)
			}
		}
	}
	// Preserve legacy single-spelling struct fields and arbitrary case-
	// sensitive record JSON keys, even when named like wire properties.
	for _, tc := range []struct {
		kind    string
		payload string
	}{
		{"records.list", `{"table":"users","filters":[{"Column":"name","Operator":"eq","Value":"a"}]}`},
		{"records.bulk_insert", `{"table":"users","rows":[{"Fields":{"metadata":{"fields":1,"Fields":2,"filters":[{"column":1,"Column":2}]}}}],"idempotency_key":"retry"}`},
		{"records.transaction", `{"idempotency_key":"retry","operations":[{"Operation":"records.insert","Payload":{"table":"users","fields":{"metadata":{"Payload":1,"payload":2}}}}]}`},
	} {
		if command, err := database.DecodeCommand(tc.kind, []byte(tc.payload)); err != nil || command.Kind != tc.kind {
			t.Fatalf("unambiguous command rejected: %s %v", tc.kind, err)
		}
	}
}
