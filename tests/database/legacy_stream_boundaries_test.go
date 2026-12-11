package database_test

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"brain/internal/database"
)

type legacyStreamFaultReader struct{ err error }

func (r legacyStreamFaultReader) Read([]byte) (int, error) { return 0, r.err }

func TestLegacyStreamRejectsIncompleteSourcesAndPropagatesFailures(t *testing.T) {
	visit := func(int, json.RawMessage) error { return nil }
	if err := database.WalkLegacyRows(nil, visit); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("nil source: %v", err)
	}
	if err := database.WalkLegacyRows(strings.NewReader("[]"), nil); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("nil visitor: %v", err)
	}
	for _, source := range []string{"[", "[{}", "[{} "} {
		if err := database.WalkLegacyRows(strings.NewReader(source), visit); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("incomplete source %q: %v", source, err)
		}
	}
	fault := errors.New("legacy source interrupted")
	calls := 0
	if err := database.WalkLegacyRows(io.MultiReader(strings.NewReader("[{}] \r\n"), legacyStreamFaultReader{fault}), func(int, json.RawMessage) error {
		calls++
		return nil
	}); !errors.Is(err, fault) || calls != 1 {
		t.Fatalf("source failure after closing delimiter: visits=%d err=%v", calls, err)
	}
	calls = 0
	if err := database.WalkLegacyRows(strings.NewReader("[{},{}]"), func(int, json.RawMessage) error {
		calls++
		return fault
	}); !errors.Is(err, fault) || calls != 1 {
		t.Fatalf("visitor failure: visits=%d err=%v", calls, err)
	}
}

func TestLegacyStreamEnforcesExactRowCountLimit(t *testing.T) {
	for _, extra := range []int{0, 1} {
		count := database.MaxLegacyRows + extra
		source := io.MultiReader(strings.NewReader("["), strings.NewReader(strings.Repeat("{},", count-1)), strings.NewReader("{}]"))
		calls := 0
		err := database.WalkLegacyRows(source, func(index int, raw json.RawMessage) error {
			if index != calls || string(raw) != "{}" {
				t.Fatalf("unexpected row %d: %s", index, raw)
			}
			calls++
			return nil
		})
		if calls != database.MaxLegacyRows || (extra == 0 && err != nil) || (extra == 1 && !errors.Is(err, database.ErrQuery)) {
			t.Fatalf("row count %d: visits=%d err=%v", count, calls, err)
		}
	}
}
