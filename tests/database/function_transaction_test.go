package database_test

import (
	"encoding/json"
	"testing"

	"brain/internal/database"
)

func TestFunctionTransactionRetryKeyBinding(t *testing.T) {
	payload := []byte(`{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"a"}}}]}`)
	a, err := database.BindFunctionTransaction("writeNotes", payload)
	if err != nil {
		t.Fatal(err)
	}
	b, err := database.BindFunctionTransaction("writeNotes", payload)
	if err != nil || string(a) != string(b) {
		t.Fatalf("retry binding: %s %s %v", a, b, err)
	}
	c, err := database.BindFunctionTransaction("otherFunction", payload)
	if err != nil || string(c) == string(a) {
		t.Fatalf("function namespace collision: %s %v", c, err)
	}
	command, err := database.DecodeCommand("records.transaction", a)
	if err != nil || command.IdempotencyKey == "retry" || len(command.RequiredAuthorizations()) != 1 {
		t.Fatalf("invalid bound transaction: %#v %v", command, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(a, &raw); err != nil || len(raw) != 2 {
		t.Fatalf("unexpected payload: %s", a)
	}
	for _, bad := range []string{`{"idempotency_key":"retry","project_id":"alpha","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{}}}]}`, `{"idempotency_key":"retry","operations":[{"operation":"records.list","payload":{"table":"items"}}]}`, `{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{},"projectId":"beta"}}]}`} {
		if _, err := database.BindFunctionTransaction("writeNotes", []byte(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, err := database.BindFunctionTransaction("../invalid", payload); err == nil {
		t.Fatal("invalid function name accepted")
	}
}
