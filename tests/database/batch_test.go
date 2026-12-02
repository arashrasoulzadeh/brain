package database_test

import (
	"context"
	"encoding/json"
	"errors"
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

func TestTransactionCombinedReadAndWriteBudgets(t *testing.T) {
	insert := database.TransactionInput{Operation: "records.insert", Payload: json.RawMessage(`{"table":"items","fields":{"name":"fixture"}}`)}
	list := database.TransactionInput{Operation: "records.list", Payload: json.RawMessage(`{"table":"items","limit":100}`)}
	get := database.TransactionInput{Operation: "records.get", Payload: json.RawMessage(`{"table":"items","id":"00000000-0000-4000-8000-000000000001"}`)}
	rows := make([]database.BulkInput, 100)
	for i := range rows {
		rows[i].Fields = map[string]interface{}{"name": "fixture"}
	}
	bulkPayload, err := json.Marshal(map[string]interface{}{"table": "items", "rows": rows})
	if err != nil {
		t.Fatal(err)
	}
	bulk := database.TransactionInput{Operation: "records.bulk_insert", Payload: bulkPayload}
	for _, tc := range []struct {
		name       string
		operations []database.TransactionInput
		wantError  bool
		wantAuth   []database.Authorization
	}{
		{
			name:       "exact write and read budgets",
			operations: []database.TransactionInput{bulk, list, list},
			wantAuth:    []database.Authorization{{Kind: "records.bulk_insert", Table: "items"}, {Kind: "records.list", Table: "items"}},
		},
		{
			name:       "write budget exceeded across children",
			operations: []database.TransactionInput{bulk, insert},
			wantError:   true,
		},
		{
			name:       "read budget exceeded across children",
			operations: []database.TransactionInput{insert, list, list, get},
			wantError:   true,
		},
		{
			name:       "null child payload",
			operations: []database.TransactionInput{insert, {Operation: "records.insert", Payload: json.RawMessage(`null`)}},
			wantError:   true,
		},
		{
			name:       "non-object child payload",
			operations: []database.TransactionInput{insert, {Operation: "records.list", Payload: json.RawMessage(`[]`)}},
			wantError:   true,
		},
		{
			name:       "invalid decoded child",
			operations: []database.TransactionInput{insert, {Operation: "records.get", Payload: json.RawMessage(`{"table":"items","id":"invalid"}`)}},
			wantError:   true,
		},
		{
			name:       "snake case child project override",
			operations: []database.TransactionInput{insert, {Operation: "records.list", Payload: json.RawMessage(`{"table":"items","project_id":"another"}`)}},
			wantError:   true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := json.Marshal(map[string]interface{}{"idempotency_key": "budget", "operations": tc.operations})
			if err != nil {
				t.Fatal(err)
			}
			bound, err := database.BindFunctionTransaction("sample", payload)
			if tc.wantError {
				if !errors.Is(err, database.ErrQuery) || bound != nil {
					t.Fatalf("unsafe batch admitted: %s %v", bound, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			command, err := database.DecodeCommand("records.transaction", bound)
			if err != nil || !reflect.DeepEqual(command.RequiredAuthorizations(), tc.wantAuth) {
				t.Fatalf("unexpected bound command authorization: %#v %v", command.RequiredAuthorizations(), err)
			}
		})
	}
}

func TestUninitializedTransactionCommandFailsClosed(t *testing.T) {
	// Exported Command values without decoded children must fail before
	// touching a SQL transaction.
	command := database.Command{Kind: "records.transaction"}
	result, err := command.Execute(context.Background(), nil, database.Namespace{}, "operator:root")
	if !errors.Is(err, database.ErrQuery) || result != nil {
		t.Fatalf("uninitialized transaction executed: %s %v", result, err)
	}
}
