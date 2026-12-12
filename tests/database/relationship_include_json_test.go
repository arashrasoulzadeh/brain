package database_test

import (
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/database"
)

func TestRelationshipIncludeRejectsAmbiguousTypedMembers(t *testing.T) {
	for _, tc := range []struct {
		name, include string
	}{
		{"relationship name", `{"name":"board","Name":"other"}`},
		{"projection", `{"name":"board","columns":["id"],"Columns":["title"]}`},
		{"limit", `{"name":"board","limit":1,"LIMIT":25}`},
		{"Unicode case alias", `{"name":"board","columns":["id"],"columnſ":["title"]}`},
		{"escaped duplicate", `{"name":"board","\u006eame":"other"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, command := range []struct{ kind, prefix string }{
				{"records.list", `{"table":"tasks","include":[`},
				{"records.get", `{"table":"tasks","id":"00000000-0000-4000-8000-000000000001","include":[`},
			} {
				got, err := database.DecodeCommand(command.kind, []byte(command.prefix+tc.include+`]}`))
				if !errors.Is(err, database.ErrQuery) || got.Kind != "" {
					t.Errorf("ambiguous include admitted by %s: %+v, %v", command.kind, got, err)
				}
			}
		})
	}
	// Single legacy spellings remain compatible, and separate include
	// objects may each specify the same typed member names.
	command, err := database.DecodeCommand("records.list", []byte(`{"table":"tasks","include":[{"Name":"board","Columns":["id"],"Limit":1},{"name":"other"}]}`))
	if err != nil || len(command.Include) != 2 || command.Include[0].Name != "board" || len(command.Include[0].Columns) != 1 || command.Include[0].Columns[0] != "id" || command.Include[0].Limit == nil || *command.Include[0].Limit != 1 || command.Include[1].Name != "other" {
		t.Fatalf("valid include rejected: %+v, %v", command, err)
	}
}

func TestRelationshipIncludeGuardPreservesArbitraryRecordJSON(t *testing.T) {
	fields := `{"metadata":{"include":[{"name":"a","Name":"b","columns":1,"Columns":2}]}}`
	payload := `{"table":"tasks","fields":` + fields + `,"idempotency_key":"retry"}`
	command, err := database.DecodeCommand("records.insert", []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(command.Fields)
	want := `{"metadata":{"include":[{"Columns":2,"Name":"b","columns":1,"name":"a"}]}}`
	if err != nil || string(got) != want {
		t.Fatalf("case-sensitive record JSON changed: %s, %v", got, err)
	}
	staged := `{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"tasks","fields":` + fields + `}}]}`
	bound, err := database.BindFunctionTransaction("writeNotes", []byte(staged))
	if err != nil {
		t.Fatal("valid staged transaction rejected", err)
	}
	var transaction struct {
		Operations []struct {
			Payload struct {
				Fields map[string]interface{} `json:"fields"`
			} `json:"payload"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(bound, &transaction); err != nil || len(transaction.Operations) != 1 {
		t.Fatalf("invalid bound transaction: %s, %v", bound, err)
	}
	got, err = json.Marshal(transaction.Operations[0].Payload.Fields)
	if err != nil || string(got) != want {
		t.Fatalf("staging changed case-sensitive record JSON: %s, %v", got, err)
	}
}
