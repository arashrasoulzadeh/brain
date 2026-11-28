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
