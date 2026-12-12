package cortex_test

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"brain/internal/cortex"
	"brain/internal/execution"
)

func TestFunctionStageHistogramsSeparateWarmAndColdObservations(t *testing.T) {
	f := setup(t, 0, 0, 2, 1)
	rt := execution.Runtime{Kind: execution.UserFunctionRuntimeKind, Profile: "isolated"}
	bundle, err := execution.BuildBundle([]execution.BundleFile{{Path: "main.ts", Data: []byte("export {}")}}, 4096)
	if err != nil {
		t.Fatal(err)
	}
	key := execution.ArtifactKey{ProjectID: "alpha", ID: "profiled", Version: "1.0.0"}
	if err := f.catalog.Register(execution.Registration{Key: key, Runtime: rt, Entrypoints: []string{"functions.invoke"}, Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	artifact, _, err := f.catalog.Resolve(key, "functions.invoke")
	if err != nil {
		t.Fatal(err)
	}
	register(t, f, "worker", 1, executorFunc(func(_ context.Context, req execution.Request) (execution.Result, error) {
		out := result(req, "worker")
		if req.ID == "unprofiled" {
			return out, nil
		}
		if req.ID == "failed" {
			return execution.Result{ID: req.ID, WorkerID: "worker", Status: execution.Failed, Error: &execution.Failure{Code: "failed"}}, nil
		}
		p := execution.FunctionProfile{ArtifactFetchNanos: 100000, BundleOpenNanos: 500000, ArtifactValidationNanos: 1000000, SandboxPreparationNanos: 5000000, SandboxStartupNanos: 10000000, SandboxInvocationNanos: 25000000, SandboxStopNanos: 50000000, FilesystemCleanupNanos: 100000000, ProcessSpawnNanos: 500000, RuntimeReadinessNanos: 10000000, LauncherNanos: 2000000, NeuronDurationNanos: 250000000}
		if req.ID == "warm" {
			p.Warm, p.WarmPoolWaitNanos, p.NeuronDurationNanos = true, 500000, 500000000
		}
		if req.ID == "invalid" {
			p.NeuronDurationNanos = -1
		}
		out.Output = execution.AddFunctionProfile(json.RawMessage(`{"result":null,"timings":{"node_entry_ms":1,"descriptor_ms":1,"source_ms":1,"helper_ms":1,"vm_setup_ms":2,"untrusted_label_ms":3}}`), p)
		return out, nil
	}), rt)
	for _, id := range []string{"cold", "warm"} {
		req := f.request(id, "alpha")
		req.Artifact, req.Runtime, req.Auth.Capability = artifact, rt, "functions.invoke"
		if _, err := f.scheduler.Execute(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	before := f.scheduler.Snapshot().FunctionStages
	// All 22 allowed stage names must coexist; no cold startup measurements
	// may be fabricated for the warm invocation or arbitrary timing keys.
	want := map[string][]int64{
		"artifact fetch": {100000, 100000}, "bundle verification": {500000, 500000},
		"runtime artifact validation": {1000000, 1000000}, "sandbox preparation": {5000000, 5000000},
		"sandbox startup": {10000000}, "sandbox invocation": {25000000, 25000000},
		"sandbox termination": {50000000, 50000000}, "filesystem cleanup": {100000000, 100000000},
		"process spawn": {500000}, "runtime readiness": {10000000},
		"launcher preparation": {2000000}, "post-launcher readiness remainder": {4000000},
		"node initialization": {1000000}, "descriptor loading": {1000000},
		"source loading": {1000000}, "SDK helper loading": {1000000}, "VM setup": {2000000, 2000000},
		"warm pool lookup and wait": {500000}, "cold neuron execution": {250000000}, "warm neuron execution": {500000000},
		"cortex queue wait": nil, "cortex assignment": nil,
	}
	bounds := cortex.FunctionStageBucketSeconds()
	for _, h := range before {
		samples, ok := want[h.Name]
		if !ok {
			t.Fatalf("unexpected or duplicate stage: %q", h.Name)
		}
		delete(want, h.Name)
		if samples == nil {
			if h.Count != 2 || h.SumSeconds < 0 {
				t.Fatalf("invalid host timing: %+v", h)
			}
			continue
		}
		var sum float64
		var buckets [len(h.Buckets)]uint64
		for _, ns := range samples {
			seconds := float64(ns) / 1e9
			sum += seconds
			for i, bound := range bounds {
				if seconds <= bound {
					buckets[i]++
				}
			}
		}
		if h.Count != uint64(len(samples)) || math.Abs(h.SumSeconds-sum) > 1e-12 || h.Buckets != buckets {
			t.Fatalf("stage %q: got %+v, want count=%d sum=%g buckets=%v", h.Name, h, len(samples), sum, buckets)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing stage inventory: %v", want)
	}
	for _, id := range []string{"unprofiled", "invalid", "failed"} {
		req := f.request(id, "alpha")
		req.Artifact, req.Runtime, req.Auth.Capability = artifact, rt, "functions.invoke"
		if _, err := f.scheduler.Execute(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.scheduler.Snapshot().FunctionStages; got != before {
		t.Fatal("unprofiled, invalid or failed execution changed histograms")
	}
}
