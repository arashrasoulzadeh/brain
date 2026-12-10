package router_test

import (
	"net/http"
	"strings"
	"testing"

	"brain/internal/router"
)

func TestParseJSONObjectRawSizeLimit(t *testing.T) {
	const limit = 1 << 20
	for _, tc := range []struct {
		name      string
		body      string
		wantError bool
	}{
		{"exact_boundary", strings.Repeat(" ", limit-2) + "{}", false},
		{"leading_whitespace", strings.Repeat(" ", limit-1) + "{}", true},
		{"trailing_whitespace", "{}" + strings.Repeat(" ", limit-1), true},
		{"whitespace_only", strings.Repeat("\n", limit+1), true},
		{"oversized_object", `{"v":"` + strings.Repeat("x", limit) + `"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields, err := router.ParseJSONObject([]byte(tc.body))
			if tc.wantError {
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" || typed.Message != "request payload too large" || fields != nil {
					t.Fatalf("oversized raw body was not rejected: %v", err)
				}
				return
			}
			if err != nil || fields == nil || len(fields) != 0 {
				t.Fatalf("valid boundary object rejected: %v", err)
			}
		})
	}
}

func TestParseJSONObjectStrictBoundaries(t *testing.T) {
	for _, body := range []string{
		`null`, `[]`, `1`, `{"a":1,"\u0061":2}`, `{"a":}`, `{"a":1`, `{"a":1} {}`, `{"a":1} trailing`, `{"a":1,}`,
	} {
		fields, err := router.ParseJSONObject([]byte(body))
		if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" || fields != nil {
			t.Fatalf("invalid JSON object accepted %q: %v", body, err)
		}
	}
	fields, err := router.ParseJSONObject([]byte(`{"large":9007199254740993123456789,"decimal":1.23000000000000000001,"nested":{"x":[true,null]}}`))
	if err != nil || string(fields["large"]) != "9007199254740993123456789" || string(fields["decimal"]) != "1.23000000000000000001" || string(fields["nested"]) != `{"x":[true,null]}` {
		t.Fatalf("exact JSON values were lost: %v", err)
	}
	fields, err = router.ParseJSONObject([]byte(" \n\t"))
	if err != nil || fields == nil || len(fields) != 0 {
		t.Fatalf("empty optional input rejected: %v", err)
	}
}
