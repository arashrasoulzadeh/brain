package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"brain/internal/cortex"
	"brain/internal/execution"
	"brain/internal/plugin"
	"brain/internal/synapse"
)

func TestCoverageFunctionDatabaseIntentLifecycle(t *testing.T) {
	valid := json.RawMessage(`{"operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"fixture"}}}],"idempotency_key":"fixture-key"}`)
	original := bytes.Clone(valid)
	allow := func() error { return nil }
	var intent functionDatabaseIntent
	ack, err := intent.stage("sample", valid, allow)
	if err != nil || string(ack) != `{"staged":true}` {
		t.Fatalf("stage: %s %v", ack, err)
	}
	valid[0] = '['
	staged, err := intent.finish()
	if err != nil || !bytes.Equal(staged, original) {
		t.Fatalf("finish: %s %v", staged, err)
	}
	staged[0] = '['
	if !bytes.Equal(intent.payload, original) {
		t.Fatal("returned payload aliases staged intent")
	}
	if _, err := intent.stage("sample", original, allow); !errors.Is(err, execution.ErrHostCallDenied) {
		t.Fatalf("closed intent accepted: %v", err)
	}

	for _, tc := range []struct {
		name      string
		payload   json.RawMessage
		authorize func() error
	}{
		{"sample", original, nil},
		{"invalid/name", original, allow},
		{"sample", json.RawMessage(`{"operations":[],"idempotency_key":"fixture-key"}`), allow},
		{"sample", original, func() error { return errors.New("private reason") }},
	} {
		var rejected functionDatabaseIntent
		if _, err := rejected.stage(tc.name, tc.payload, tc.authorize); !errors.Is(err, execution.ErrHostCallDenied) {
			t.Fatalf("invalid intent accepted: %v", err)
		}
		if _, err := rejected.stage("sample", original, allow); !errors.Is(err, execution.ErrHostCallDenied) {
			t.Fatalf("rejected intent recovered: %v", err)
		}
		if result, err := rejected.finish(); result != nil || !errors.Is(err, execution.ErrHostCallDenied) {
			t.Fatalf("rejected intent finished: %s %v", result, err)
		}
	}

	var duplicate functionDatabaseIntent
	if _, err := duplicate.stage("sample", original, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := duplicate.stage("sample", original, allow); !errors.Is(err, execution.ErrHostCallDenied) {
		t.Fatalf("duplicate intent accepted: %v", err)
	}
	if result, err := duplicate.finish(); result != nil || !errors.Is(err, execution.ErrHostCallDenied) {
		t.Fatalf("duplicate did not poison batch: %s %v", result, err)
	}
	var empty functionDatabaseIntent
	if result, err := empty.finish(); result != nil || err != nil {
		t.Fatalf("empty intent: %s %v", result, err)
	}

	var service LifecycleService
	if _, err := service.commitFunctionDatabaseIntent(context.Background(), "coverage", "sample", "", "operator:fixture", original); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("commit without registry: %v", err)
	}
}

func TestCoverageScheduledFunctionErrorRedaction(t *testing.T) {
	cases := []struct {
		err  error
		want error
		text string
	}{
		{context.DeadlineExceeded, ErrFunctionExecutionTimeout, "function execution deadline exceeded"},
		{execution.ErrUnavailable, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{execution.ErrCatalogLimit, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{cortex.ErrProjectQuota, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{cortex.ErrQueueFull, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{cortex.ErrSessionLost, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{synapse.ErrClosed, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{synapse.ErrBackpressure, ErrFunctionExecutionUnavailable, "function execution capacity unavailable"},
		{execution.ErrInvalidResult, ErrFunctionExecutionFailed, "function execution failed: invalid Neuron result"},
		{execution.ErrInvalidRequest, ErrFunctionExecutionFailed, "function execution failed: execution artifact or request rejected"},
		{execution.ErrArtifactNotFound, ErrFunctionExecutionFailed, "function execution failed: execution artifact or request rejected"},
		{execution.ErrArtifactMismatch, ErrFunctionExecutionFailed, "function execution failed: execution artifact or request rejected"},
		{errors.New("arbitrary worker failure"), ErrFunctionExecutionFailed, "function execution failed"},
	}
	for _, tc := range cases {
		got := scheduledFunctionError(fmt.Errorf("private details: %w", tc.err))
		if !errors.Is(got, tc.want) || got.Error() != tc.text {
			t.Fatalf("unexpected public error: %v", got)
		}
	}
}
