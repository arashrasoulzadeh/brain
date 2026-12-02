package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/execution"
)

func TestHostCallRejectsInvalidUTF8(t *testing.T) {
	// Go's JSON syntax validator accepts malformed UTF-8 inside strings.
	// Node can replace those bytes during decoding, changing resource keys.
	invalid := []json.RawMessage{
		{'"', 0xff, '"'},
		{'"', 0xc0, 0xaf, '"'},
		{'"', 0xe2, 0x82, '"'},
		{'{', '"', 0x80, '"', ':', '1', '}'},
	}
	for _, payload := range invalid {
		if !json.Valid(payload) {
			t.Fatal("fixture does not exercise the JSON/UTF-8 boundary")
		}
		if execution.ValidHostCallPayload(payload) || execution.ValidHostCall("database.records.get", payload) {
			t.Errorf("invalid UTF-8 passed validation: %x", payload)
		}
		calls := 0
		ctx := execution.WithHostCaller(context.Background(), func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			calls++
			return payload, nil
		})
		if output, err := execution.CallHost(ctx, "database.records.get", payload); output != nil || !errors.Is(err, execution.ErrHostCallDenied) || calls != 0 {
			t.Errorf("invalid request dispatched: output=%x err=%v calls=%d", output, err, calls)
		}
		calls = 0
		if output, err := execution.CallHost(ctx, "database.records.get", json.RawMessage(`{}`)); output != nil || !errors.Is(err, execution.ErrHostCallDenied) || calls != 1 {
			t.Errorf("invalid response escaped: output=%x err=%v calls=%d", output, err, calls)
		}
	}
}

func TestHostCallPreservesValidUnicode(t *testing.T) {
	for _, payload := range []json.RawMessage{
		json.RawMessage(`{"نام":"تهران","city":"東京","emoji":"🌍"}`),
		json.RawMessage(`{"replacement":"�","escaped":"\ufffd"}`),
		json.RawMessage(`null`),
	} {
		ctx := execution.WithHostCaller(context.Background(), func(_ context.Context, _ string, input json.RawMessage) (json.RawMessage, error) {
			return input, nil
		})
		output, err := execution.CallHost(ctx, "database.records.get", payload)
		if err != nil || string(output) != string(payload) {
			t.Fatalf("valid Unicode changed: %q %v", output, err)
		}
	}
}
