package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/execution"
)

func TestHostCallResponseBoundary(t *testing.T) {
	failure := errors.New("callback failed")
	limit := json.RawMessage(`"` + strings.Repeat("x", execution.MaxHostCallBytes-2) + `"`)
	oversized := json.RawMessage(`"` + strings.Repeat("x", execution.MaxHostCallBytes-1) + `"`)
	for _, tc := range []struct {
		name   string
		output json.RawMessage
		err    error
		want   error
	}{
		{"null", json.RawMessage(`null`), nil, nil},
		{"exact limit", limit, nil, nil},
		{"oversized", oversized, nil, execution.ErrHostCallDenied},
		{"malformed", json.RawMessage(`{`), nil, execution.ErrHostCallDenied},
		{"empty", nil, nil, execution.ErrHostCallDenied},
		{"error with output", json.RawMessage(`{"private":"discard"}`), failure, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := execution.WithHostCaller(context.Background(), func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
				return tc.output, tc.err
			})
			got, err := execution.CallHost(ctx, "database.records.get", json.RawMessage(`{}`))
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected callback error: %v", err)
			}
			if tc.want != nil {
				if got != nil {
					t.Fatal("denied callback exposed output")
				}
			} else if string(got) != string(tc.output) {
				t.Fatal("valid callback response changed")
			}
		})
	}
}
