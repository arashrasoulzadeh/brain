package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/execution"
)

func TestHostCallCancellationBoundary(t *testing.T) {
	for _, callbackErr := range []error{nil, errors.New("callback failed")} {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		ctx = execution.WithHostCaller(ctx, func(got context.Context, operation string, input json.RawMessage) (json.RawMessage, error) {
			calls++
			if got.Err() != nil || operation != "database.records.get" || string(input) != `{}` {
				t.Fatal("unexpected callback context or input")
			}
			cancel()
			return json.RawMessage(`{"private":"late"}`), callbackErr
		})
		if result, err := execution.CallHost(ctx, "database.records.get", json.RawMessage(`{}`)); !errors.Is(err, context.Canceled) || result != nil {
			t.Errorf("cancelled call exposed response: %s %v", result, err)
		}
		if result, err := execution.CallHost(ctx, "database.records.get", json.RawMessage(`{}`)); !errors.Is(err, context.Canceled) || result != nil || calls != 1 {
			t.Errorf("cancelled call dispatched again: %s %v calls=%d", result, err, calls)
		}
		cancel()
	}
}

func TestHostCallAdmissionBoundary(t *testing.T) {
	input := json.RawMessage(`{}`)
	if result, err := execution.CallHost(context.Background(), "database.records.get", input); !errors.Is(err, execution.ErrHostCallDenied) || result != nil {
		t.Fatal("missing callback admitted")
	}
	calls := 0
	failure := errors.New("callback failure")
	ctx := execution.WithHostCaller(context.Background(), func(_ context.Context, operation string, payload json.RawMessage) (json.RawMessage, error) {
		calls++
		if operation == "failure" {
			return nil, failure
		}
		return payload, nil
	})
	for _, bad := range []struct {
		operation string
		payload   json.RawMessage
	}{
		{"", input},
		{strings.Repeat("x", 129), input},
		{"database.records.get", json.RawMessage(`{`)},
		{"database.records.get", json.RawMessage(`"` + strings.Repeat("x", execution.MaxHostCallBytes-1) + `"`)},
	} {
		if result, err := execution.CallHost(ctx, bad.operation, bad.payload); !errors.Is(err, execution.ErrHostCallDenied) || result != nil || calls != 0 {
			t.Fatal("invalid host call dispatched")
		}
	}
	limit := json.RawMessage(`"` + strings.Repeat("x", execution.MaxHostCallBytes-2) + `"`)
	if result, err := execution.CallHost(ctx, strings.Repeat("x", 128), limit); err != nil || string(result) != string(limit) || calls != 1 {
		t.Fatal("valid boundary call rejected")
	}
	if result, err := execution.CallHost(ctx, "failure", input); !errors.Is(err, failure) || result != nil || calls != 2 {
		t.Fatal("live callback error not propagated")
	}
}
