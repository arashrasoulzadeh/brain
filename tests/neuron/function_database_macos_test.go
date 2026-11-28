package neuron_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"brain/internal/execution"
	"brain/internal/neuron"
)

// Actual OS-sandboxed function source, with a fixture host response. Real
// PostgreSQL authorization and gRPC dispatch are tested in their own suites.
func TestMacOSPublishedDatabaseFunctionSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("BRAIN_TEST_MACOS_SANDBOX") != "1" {
		t.Skip("requires native macOS sandbox and Node dependencies")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	r, err := neuron.NewUserFunctionRuntime(root, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const source = `export default async (input, context) => {
  let denied = false;
  try { await context.plugins.call("files.metadata", {key:"private"}); }
  catch { denied = true; }
  const result = await context.plugins.call("database.records.list", {table:"test",limit:100});
  return {rows:result.rows,denied,actor:context.auth.actor.kind};
}`
	files := []execution.BundleFile{{Path: "source.mjs", Data: []byte(source)}}
	bundle, err := execution.BuildBundle(files, execution.MaxBundleBytes)
	if err != nil {
		t.Fatal(err)
	}
	req := execution.Request{
		ID: "published-db-sandbox", TraceID: "published-db-sandbox", ProjectID: "alpha",
		Artifact: execution.Artifact{ID: "published-db-sandbox", ProjectID: "alpha", Version: "1", Digest: execution.ArtifactDigest(bundle), Entrypoint: "functions.call"},
		Runtime:  r.Capability(), Input: json.RawMessage("null"), Deadline: time.Now().Add(15 * time.Second),
		Limits: execution.Limits{CPUTime: neuron.TypeScriptCPU, MemoryBytes: neuron.TypeScriptMemory, InputBytes: 4096, OutputBytes: 4096},
		Auth:   execution.Authorization{ProjectID: "alpha", OriginalCaller: "public", Caller: "public", Capability: "functions.call", Resource: "hello"},
	}
	calls := 0
	ctx = execution.WithHostCaller(ctx, func(_ context.Context, operation string, input json.RawMessage) (json.RawMessage, error) {
		calls++
		if operation != "database.records.list" || string(input) != `{"table":"test","limit":100}` {
			return nil, errors.New("unexpected host call")
		}
		return json.RawMessage(`{"rows":[{"name":"visible"}]}`), nil
	})
	result, err := r.Run(ctx, req, files)
	if err != nil || result.Status != execution.Succeeded || calls != 1 {
		t.Fatalf("published sandbox failed: %+v %v (calls=%d)", result, err, calls)
	}
	var envelope struct {
		Result struct {
			Rows   []map[string]string
			Denied bool
			Actor  string
		}
	}
	if err := json.Unmarshal(result.Output, &envelope); err != nil || len(envelope.Result.Rows) != 1 || envelope.Result.Rows[0]["name"] != "visible" || !envelope.Result.Denied || envelope.Result.Actor != "public" {
		t.Fatalf("wrong published database sandbox result: %s %v", result.Output, err)
	}
}
