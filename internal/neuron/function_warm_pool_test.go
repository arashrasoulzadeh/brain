package neuron

import (
	"context"
	"os"
	"testing"
	"time"

	"brain/internal/execution"
	"brain/internal/plugin"
)

func waitWarm(t *testing.T, p *functionWarmPool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		ready := p.entry != nil
		p.mu.Unlock()
		if ready {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("sandbox was not replenished")
}

func TestWarmPoolSingleUseAndIdentity(t *testing.T) {
	p := newFunctionWarmPool(context.Background())
	defer p.close()
	req := execution.Request{ProjectID: "project-a", Artifact: execution.Artifact{ID: "first", Version: "1", Digest: "digest", Entrypoint: "functions.call"}, Auth: execution.Authorization{Resource: "hello"}}
	key := functionWarmKey(req)
	req.Artifact.ID = "second"
	if functionWarmKey(req) != key {
		t.Fatal("transient invocation ID must not affect pool lookup")
	}
	start := func(ctx context.Context) (*functionSandbox, error) {
		dir, err := os.MkdirTemp(t.TempDir(), "warm-")
		if err != nil {
			return nil, err
		}
		worker := plugin.NewTypeScriptWorker("/bin/cat")
		if err = worker.StartContext(ctx); err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		return &functionSandbox{worker: worker, dir: dir}, nil
	}
	p.refill(key, start)
	waitWarm(t, p)
	for _, wrong := range []warmKey{
		{"project-b", "hello", "1", "digest", "functions.call"},
		{"project-a", "other", "1", "digest", "functions.call"},
		{"project-a", "hello", "2", "digest", "functions.call"},
		{"project-a", "hello", "1", "other", "functions.call"},
		{"project-a", "hello", "1", "digest", "functions.invoke"},
	} {
		if got := p.take(wrong); got != nil {
			got.close()
			t.Fatal("wrong identity claimed sandbox")
		}
	}
	got := p.take(key)
	if got == nil {
		t.Fatal("expected warm hit")
	}
	defer got.close()
	if p.take(key) != nil {
		t.Fatal("sandbox reused")
	}
	got.close()
	if _, err := os.Stat(got.dir); !os.IsNotExist(err) {
		t.Fatal("consumed directory retained")
	}
	p.refill(key, start)
	waitWarm(t, p)
	p.mu.Lock()
	replacement := p.entry.sandbox
	p.mu.Unlock()
	if replacement == got {
		t.Fatal("replacement reused old sandbox")
	}
	p.close()
	if _, err := os.Stat(replacement.dir); !os.IsNotExist(err) {
		t.Fatal("shutdown left sandbox directory")
	}
	if p.take(key) != nil {
		t.Fatal("closed pool served a sandbox")
	}
}
