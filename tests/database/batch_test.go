package database_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"brain/internal/database"
)

func TestTransactionAuthorizationAndBounds(t *testing.T) {
	payload := `{"idempotency_key":"mixed","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"one"}}},{"operation":"records.get","payload":{"table":"items","id":"00000000-0000-4000-8000-000000000001"}},{"operation":"records.upsert","payload":{"table":"other","id":"00000000-0000-4000-8000-000000000002","version":"0","fields":{"name":"two"}}}]}`
	command, err := database.DecodeCommand("records.transaction", []byte(payload))
	if err != nil || !command.IsWrite() {
		t.Fatalf("decode: %v", err)
	}
	want := []database.Authorization{{Kind: "records.insert", Table: "items"}, {Kind: "records.get", Table: "items"}, {Kind: "records.upsert", Table: "other"}, {Kind: "records.insert", Table: "other"}, {Kind: "records.update", Table: "other"}}
	if got := command.RequiredAuthorizations(); !reflect.DeepEqual(got, want) {
		t.Fatalf("authorization: %#v", got)
	}
	for _, bad := range []string{
		`{"idempotency_key":"mixed","operations":[]}`,
		`{"idempotency_key":"mixed","operations":[{"operation":"records.get","payload":{"table":"items","id":"00000000-0000-4000-8000-000000000001"}}]}`,
		`{"idempotency_key":"mixed","operations":[{"operation":"records.transaction","payload":{}}]}`,
		`{"idempotency_key":"mixed","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{},"projectId":"other"}}]}`,
		`{"idempotency_key":"mixed","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{},"idempotency_key":"child"}}]}`,
		`{"idempotency_key":"mixed","operations":[{"operation":"records.insert","payload":{"table":"_brain_idempotency","fields":{}}}]}`,
		`{"idempotency_key":"mixed","table":"items","operations":[]}`,
	} {
		if _, err := database.DecodeCommand("records.transaction", []byte(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	operations := make([]map[string]interface{}, 17)
	for i := range operations {
		operations[i] = map[string]interface{}{"operation": "records.insert", "payload": map[string]interface{}{"table": "items", "fields": map[string]interface{}{}}}
	}
	encoded, _ := json.Marshal(map[string]interface{}{"idempotency_key": "mixed", "operations": operations})
	if _, err := database.DecodeCommand("records.transaction", encoded); err == nil {
		t.Fatal("accepted oversized transaction")
	}
}
