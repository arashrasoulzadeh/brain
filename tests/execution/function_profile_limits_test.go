package execution_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"brain/internal/execution"
)

func TestFunctionProfileOutputBoundaries(t *testing.T) {
	profile := execution.FunctionProfile{SandboxStartupNanos: 10}
	for _, raw := range []string{`not JSON`, `null`, `[]`, `{}`, `{"error":"failed"}`} {
		output := json.RawMessage(raw)
		if got := execution.AddFunctionProfile(output, profile); !bytes.Equal(got, output) {
			t.Fatalf("non-result envelope changed: %q", got)
		}
	}

	// Derive the available result budget from the actual profile overhead,
	// then exercise both sides of the one-MiB response boundary.
	const limit = 1 << 20
	empty := execution.AddFunctionProfile(json.RawMessage(`{"result":""}`), profile)
	for _, size := range []int{limit - len(empty), limit - len(empty) + 1} {
		output := json.RawMessage(`{"result":"` + strings.Repeat("x", size) + `"}`)
		if len(output) > limit {
			t.Fatal("fixture itself exceeds the response limit")
		}
		got := execution.AddFunctionProfile(output, profile)
		if size == limit-len(empty) {
			if len(got) != limit {
				t.Fatalf("exact-boundary response size = %d, want %d", len(got), limit)
			}
			if measured, ok := execution.ReadFunctionProfile(got); !ok || measured != profile {
				t.Fatal("profile missing at exact response boundary")
			}
			var envelope struct {
				Result string `json:"result"`
			}
			if err := json.Unmarshal(got, &envelope); err != nil || envelope.Result != strings.Repeat("x", size) {
				t.Fatal("result changed at exact response boundary")
			}
		} else if !bytes.Equal(got, output) {
			t.Fatal("profile attachment exceeding response limit changed the original output")
		}
	}
}
