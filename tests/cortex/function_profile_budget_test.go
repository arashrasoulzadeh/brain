package cortex_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"brain/internal/execution"
)

func TestFunctionProfilePreservesCombinedResultBudget(t *testing.T) {
	f := setup(t, 0, 0, 2, 1)
	rt := execution.Runtime{Kind: execution.UserFunctionRuntimeKind, Profile: "isolated"}
	bundle, err := execution.BuildBundle([]execution.BundleFile{{Path: "main.ts", Data: []byte("export {}")}}, 4096)
	if err != nil {
		t.Fatal(err)
	}
	key := execution.ArtifactKey{ProjectID: "alpha", ID: "profile-budget", Version: "1.0.0"}
	if err := f.catalog.Register(execution.Registration{Key: key, Runtime: rt, Entrypoints: []string{"functions.invoke"}, Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	artifact, _, err := f.catalog.Resolve(key, "functions.invoke")
	if err != nil {
		t.Fatal(err)
	}
	original := execution.AddFunctionProfile(json.RawMessage(`{"result":{"value":1}}`), execution.FunctionProfile{SandboxInvocationNanos: 1000000})
	effect := json.RawMessage(`{"operation":"records.insert","payload":{"table":"items","fields":{"name":"an example effect with a substantial payload"}}}`)
	register(t, f, "worker", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		out := result(req, "worker")
		out.Output = bytes.Clone(original)
		if req.ID != "output-only" {
			out.Effects = []json.RawMessage{bytes.Clone(effect)}
		}
		return out, nil
	}), rt)
	for _, tc := range []struct {
		id       string
		limit    int64
		measured bool
	}{
		{"output-only", int64(len(original)), false},
		{"combined-exact", int64(len(original) + len(effect)), false},
		{"room-for-profile", 4096, true},
	} {
		t.Run(tc.id, func(t *testing.T) {
			req := f.request(tc.id, "alpha")
			req.Artifact, req.Runtime, req.Auth.Capability = artifact, rt, "functions.invoke"
			req.Limits.OutputBytes = tc.limit
			got, err := f.scheduler.Execute(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if err := got.Validate(req, "worker"); err != nil {
				t.Fatalf("profiling made the previously valid result exceed its budget: %v (output=%d, limit=%d)", err, len(got.Output), tc.limit)
			}
			if tc.id == "output-only" {
				if len(got.Effects) != 0 {
					t.Fatal("unexpected effects")
				}
			} else if len(got.Effects) != 1 || !bytes.Equal(got.Effects[0], effect) {
				t.Fatal("profiling changed effect intent")
			}
			profile, ok := execution.ReadFunctionProfile(got.Output)
			if !ok || profile.CortexMeasured != tc.measured {
				t.Fatalf("unexpected profile: %+v", profile)
			}
			if !tc.measured && !bytes.Equal(got.Output, original) {
				t.Fatal("budget fallback changed worker output")
			}
			var envelope struct {
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(got.Output, &envelope); err != nil || string(envelope.Result) != `{"value":1}` {
				t.Fatal("profiling changed user result", err)
			}
		})
	}
}
