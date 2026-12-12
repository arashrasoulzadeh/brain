package execution_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	"unicode/utf8"

	"brain/internal/execution"
)

func TestExecutionContractRejectsMalformedUTF8JSON(t *testing.T) {
	now := time.Now()
	req := execution.Request{
		ID: "invocation", TraceID: "trace", ProjectID: "alpha",
		Artifact: execution.Artifact{ID: "plugin", Version: "1", Digest: execution.ArtifactDigest(nil), Entrypoint: "call"},
		Runtime:  execution.Runtime{Kind: "typescript", Profile: "isolated"},
		Input:    json.RawMessage(`null`), Deadline: now.Add(time.Second),
		Limits: execution.Limits{CPUTime: time.Second, MemoryBytes: 1024, InputBytes: 1024, OutputBytes: 1024},
		Auth:   execution.Authorization{ProjectID: "alpha", OriginalCaller: "operator:root", Caller: "operator:root", Capability: "call"},
	}
	worker := "worker"
	result := execution.Result{ID: req.ID, WorkerID: worker, Status: execution.Succeeded, Output: json.RawMessage(`null`)}
	for _, tc := range []struct {
		name string
		data json.RawMessage
	}{
		{"invalid byte in value", json.RawMessage{'"', 0xff, '"'}},
		{"invalid byte in key", json.RawMessage{'{', '"', 0xff, '"', ':', '0', '}'}},
		{"truncated sequence", json.RawMessage{'"', 0xe2, 0x82, '"'}},
		{"overlong sequence", json.RawMessage{'"', 0xc0, 0xaf, '"'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// encoding/json accepts these byte sequences, so syntax alone
			// does not protect the cross-runtime execution boundary.
			if !json.Valid(tc.data) || utf8.Valid(tc.data) {
				t.Fatal("fixture did not isolate malformed UTF-8")
			}
			input := req
			input.Input = tc.data
			if err := input.Validate(now); !errors.Is(err, execution.ErrInvalidRequest) {
				t.Errorf("malformed input admitted: %v", err)
			}
			input = req
			input.Context = tc.data
			if err := input.Validate(now); !errors.Is(err, execution.ErrInvalidRequest) {
				t.Errorf("malformed context admitted: %v", err)
			}
			output := result
			output.Output = tc.data
			if err := output.Validate(req, worker); !errors.Is(err, execution.ErrInvalidResult) {
				t.Errorf("malformed output admitted: %v", err)
			}
			output = result
			output.Effects = []json.RawMessage{json.RawMessage(`{}`), tc.data}
			if err := output.Validate(req, worker); !errors.Is(err, execution.ErrInvalidResult) {
				t.Errorf("malformed effect admitted: %v", err)
			}
		})
	}
	// Valid non-ASCII text, including an intentional replacement character,
	// remains legal; no normalization or ASCII-only policy is introduced.
	valid := json.RawMessage(`{"text":"café 世界 😀 �"}`)
	req.Input, req.Context = valid, valid
	result.Output, result.Effects = valid, []json.RawMessage{valid}
	if err := req.Validate(now); err != nil {
		t.Fatal("valid Unicode request rejected", err)
	}
	if err := result.Validate(req, worker); err != nil {
		t.Fatal("valid Unicode result rejected", err)
	}
	req.Context = nil
	if err := req.Validate(now); err != nil {
		t.Fatal("optional context became required", err)
	}
}
