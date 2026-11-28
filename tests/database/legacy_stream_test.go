package database_test

import (
	"encoding/json"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestLegacyStreamPreservesRawRows(t *testing.T) {
	source := ` [ { "id": 123456789012345678901, "name": "x" },{"id":"2"} ] `
	var rows []string
	err := database.WalkLegacyRows(strings.NewReader(source), func(index int, raw json.RawMessage) error {
		if index != len(rows) {
			t.Fatalf("index: %d", index)
		}
		rows = append(rows, string(raw))
		return nil
	})
	if err != nil || len(rows) != 2 || rows[0] != `{ "id": 123456789012345678901, "name": "x" }` {
		t.Fatalf("rows=%q err=%v", rows, err)
	}
	for _, bad := range []string{`[null]`, `[1]`, `[{]`, `[{}] []`, `{"id":1}`, `[{"value":"` + strings.Repeat("x", 65537) + `"}]`} {
		if err := database.WalkLegacyRows(strings.NewReader(bad), func(int, json.RawMessage) error { return nil }); err == nil {
			t.Fatalf("accepted malformed/oversize input")
		}
	}
}
