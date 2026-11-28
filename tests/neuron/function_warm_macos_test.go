package neuron_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"brain/internal/execution"
	"brain/internal/neuron"
)

// Opt-in real Seatbelt smoke test. The default suite also exercises the
// platform-independent pool state machine without launching untrusted code.
func TestMacOSWarmFunctionSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("BRAIN_TEST_MACOS_WARM") != "1" {
		t.Skip("set BRAIN_TEST_MACOS_WARM=1 on a configured macOS checkout")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	r, err := neuron.NewUserFunctionRuntime(root, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := r.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	r.EnableWarmPool(ctx)
	defer r.CloseWarmPool()
	source := "export default (input, context) => ({input, project:context.project.id, count:(globalThis.counter=(globalThis.counter||0)+1), processVisible:typeof process !== 'undefined'})"
	n := 0
	call := func(project, code string) execution.FunctionProfile {
		t.Helper()
		n++
		files := []execution.BundleFile{{Path: "source.mjs", Data: []byte(code)}}
		bundle, err := execution.BuildBundle(files, execution.MaxBundleBytes)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("warm-test-%d", n)
		req := execution.Request{ID: id, TraceID: id, ProjectID: project, Artifact: execution.Artifact{ID: id, ProjectID: project, Version: "1", Digest: execution.ArtifactDigest(bundle), Entrypoint: "functions.call"}, Runtime: r.Capability(), Input: json.RawMessage(fmt.Sprint(n)), Deadline: time.Now().Add(5 * time.Second), Limits: execution.Limits{CPUTime: neuron.TypeScriptCPU, MemoryBytes: neuron.TypeScriptMemory, InputBytes: 4096, OutputBytes: 4096}, Auth: execution.Authorization{ProjectID: project, OriginalCaller: "public", Caller: "public", Capability: "functions.call", Resource: "hello"}}
		result, err := r.Run(ctx, req, files)
		if err != nil || result.Status != execution.Succeeded {
			t.Fatalf("execution: %+v %v", result, err)
		}
		var envelope struct {
			Result struct {
				Input          int
				Project        string
				Count          int
				ProcessVisible bool
			}
		}
		if err = json.Unmarshal(result.Output, &envelope); err != nil || envelope.Result.Input != n || envelope.Result.Project != project || envelope.Result.Count != 1 || envelope.Result.ProcessVisible {
			t.Fatalf("unexpected result: %s (%v)", result.Output, err)
		}
		p, ok := execution.ReadFunctionProfile(result.Output)
		if !ok {
			t.Fatal("missing profile")
		}
		return p
	}
	if p := call("alpha", source); p.Warm {
		t.Fatal("first invocation was warm")
	}
	hit := false
	for i := 0; i < 5; i++ {
		time.Sleep(500 * time.Millisecond)
		if p := call("alpha", source); p.Warm {
			if p.SandboxStartupNanos != 0 {
				t.Fatal("warm invocation included cold startup")
			}
			hit = true
			break
		}
	}
	if !hit {
		t.Fatal("no warm hit after replenishment")
	}
	if p := call("beta", source); p.Warm {
		t.Fatal("cross-project warm hit")
	}
	if p := call("beta", source+"\n// changed"); p.Warm {
		t.Fatal("changed-source warm hit")
	}
}
