package execution_test

import (
	"encoding/json"
	"testing"

	"brain/internal/execution"
)

func TestFunctionRuntimeStages(t *testing.T) {
	stages := execution.FunctionRuntimeStages(json.RawMessage(`{"result":null,"timings":{"node_entry_ms":42.125,"descriptor_ms":0,"source_ms":-1,"helper_ms":60001,"vm_setup_ms":0.25,"unknown":100}}`))
	if len(stages) != 3 || stages[0].Name != "node initialization" || stages[0].Nanos != 42125000 || stages[1].Name != "descriptor loading" || stages[1].Nanos != 0 || stages[2].Name != "VM setup" || stages[2].Nanos != 250000 {
		t.Fatalf("unexpected stages: %+v", stages)
	}
	for _, raw := range []string{`{"result":null}`, `{"timings":{}}`, `{"timings":{"node_entry_ms":"bad"}}`, `not JSON`} {
		if got := execution.FunctionRuntimeStages(json.RawMessage(raw)); len(got) != 0 {
			t.Fatalf("unexpected observations: %+v", got)
		}
	}
}

func TestFunctionProfileRoundTrip(t *testing.T) {
	raw := json.RawMessage(`{"result":{"profile":"user data"},"timings":{"node_entry_ms":42}}`)
	p := execution.FunctionProfile{SandboxStartupNanos: 50000000, RuntimeReadinessNanos: 49000000}
	encoded := execution.AddFunctionProfile(raw, p)
	got, ok := execution.ReadFunctionProfile(encoded)
	if !ok || got != p {
		t.Fatalf("profile mismatch: %+v", got)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(encoded, &envelope); err != nil || string(envelope.Result) != `{"profile":"user data"}` {
		t.Fatalf("user result changed: %s", encoded)
	}
	if len(execution.FunctionRuntimeStages(encoded)) != 1 {
		t.Fatal("runtime timings lost")
	}
	for _, value := range []int64{-1, 60000000001} {
		p.RuntimeReadinessNanos = value
		if _, ok := execution.ReadFunctionProfile(execution.AddFunctionProfile(raw, p)); ok {
			t.Fatal("invalid duration accepted")
		}
	}
}

func TestLauncherStageRemainder(t *testing.T) {
	p := execution.FunctionProfile{RuntimeReadinessNanos: 100000000, LauncherNanos: 10000000}
	runtime := execution.FunctionRuntimeStages(json.RawMessage(`{"timings":{"node_entry_ms":20,"descriptor_ms":1,"source_ms":2,"helper_ms":3,"vm_setup_ms":50}}`))
	stages := execution.FunctionLauncherStages(p, runtime)
	if len(stages) != 2 || stages[0].Nanos != 10000000 || stages[1].Nanos != 64000000 {
		t.Fatalf("unexpected partition: %+v", stages)
	}
	p.Warm = true
	if got := execution.FunctionLauncherStages(p, runtime); len(got) != 0 {
		t.Fatal("warm execution reported cold startup")
	}
}
