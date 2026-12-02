package database_test

import (
	"encoding/json"
	"errors"
	"strings"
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

func TestFunctionTransactionBoundPayloadLimit(t *testing.T) {
	const limit = 256 * 1024
	const prefix = `{"idempotency_key":"a","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"`
	const suffix = `"}}}]}`
	payload := func(size int) []byte {
		return []byte(prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix)
	}
	// The namespaced retry key is 73 ASCII bytes, replacing the one-byte
	// original key. Both the original and the bound request must fit.
	const expansion = len("function-") + 64 - 1
	valid := payload(limit - expansion)
	bound, err := database.BindFunctionTransaction("writeNotes", valid)
	if err != nil || len(bound) != limit {
		t.Fatalf("bound transaction at byte limit: %d %v", len(bound), err)
	}
	if _, err := database.DecodeCommand("records.transaction", bound); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{limit - expansion + 1, limit} {
		raw := payload(size)
		if _, err := database.DecodeCommand("records.transaction", raw); err != nil {
			t.Fatalf("unbound transaction of %d bytes should be valid: %v", size, err)
		}
		if result, err := database.BindFunctionTransaction("writeNotes", raw); !errors.Is(err, database.ErrQuery) || result != nil {
			t.Fatalf("expanded transaction of %d bytes admitted: %d %v", size, len(result), err)
		}
	}
	if result, err := database.BindFunctionTransaction("writeNotes", payload(limit+1)); !errors.Is(err, database.ErrQuery) || result != nil {
		t.Fatalf("oversized original transaction admitted: %d %v", len(result), err)
	}
}
