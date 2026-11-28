package database_test

import (
	"testing"

	"brain/internal/database"
)

func TestMigrationHistoryCommandIsReadOnlyAndBounded(t *testing.T) {
	for _, payload := range []string{`{"table":"items"}`, `{"table":"items","after":"9007199254740993","limit":100}`} {
		c, err := database.DecodeCommand("tables.history", []byte(payload))
		if err != nil || c.IsWrite() || c.Table != "items" || len(c.RequiredAuthorizations()) != 0 {
			t.Fatalf("history command: %#v %v", c, err)
		}
	}
	for _, payload := range []string{`{"table":"items","after":"-1"}`, `{"table":"items","after":"+1"}`, `{"table":"items","after":"01"}`, `{"table":"items","after":"9223372036854775808"}`, `{"table":"items","after":1}`, `{"table":"items","limit":101}`, `{"table":"_brain_schema_history"}`, `{"table":"items","sql":"select 1"}`} {
		if _, err := database.DecodeCommand("tables.history", []byte(payload)); err == nil {
			t.Fatalf("unsafe history command: %s", payload)
		}
	}
}
