package neuron

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"brain/internal/execution"
	"brain/internal/plugin"
)

// The development pool is deliberately artifact-bound: no generic process
// receives a tenant descriptor or source after its OS sandbox is installed.
// Only one idle or starting process is retained per Neuron.
const warmSandboxTTL = 30 * time.Second

// Function artifacts are registered transiently using the invocation ID.
// The stable identity is the authorized project/resource and verified bytes,
// not that one-use catalog ID.
type warmKey struct {
	project, resource, version, digest, operation string
}

func functionWarmKey(req execution.Request) warmKey {
	return warmKey{req.ProjectID, req.Auth.Resource, req.Artifact.Version, req.Artifact.Digest, req.Artifact.Entrypoint}
}

type functionSandbox struct {
	worker *plugin.TypeScriptWorker
	dir    string
}

func (s *functionSandbox) close() {
	_ = s.worker.Stop()
	_ = os.RemoveAll(s.dir)
}

type warmEntry struct {
	key     warmKey
	sandbox *functionSandbox
	expires time.Time
	timer   *time.Timer
}

type functionWarmPool struct {
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	entry      *warmEntry
	filling    bool
	fillingKey warmKey
	fillDone   chan struct{}
	closed     bool
	wg         sync.WaitGroup
}

func newFunctionWarmPool(parent context.Context) *functionWarmPool {
	ctx, cancel := context.WithCancel(parent)
	p := &functionWarmPool{ctx: ctx, cancel: cancel}
	go func() { <-ctx.Done(); p.close() }()
	return p
}

func (p *functionWarmPool) take(key warmKey) *functionSandbox {
	p.mu.Lock()
	e := p.entry
	if p.closed || p.ctx.Err() != nil || e == nil || e.key != key {
		p.mu.Unlock()
		return nil
	}
	p.entry = nil
	e.timer.Stop()
	p.mu.Unlock()
	if time.Now().Before(e.expires) && e.sandbox.worker.Ready() {
		return e.sandbox
	}
	e.sandbox.close()
	return nil
}

// A matching in-flight refill can be cheaper than starting a duplicate cold
// process. Never wait for another tenant/artifact or beyond the request deadline.
func (p *functionWarmPool) takeOrWait(ctx context.Context, key warmKey) *functionSandbox {
	if s := p.take(key); s != nil {
		return s
	}
	p.mu.Lock()
	var done chan struct{}
	if !p.closed && p.filling && p.fillingKey == key {
		done = p.fillDone
	}
	p.mu.Unlock()
	if done == nil {
		return p.take(key)
	}
	timer := time.NewTimer(75 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
		return nil
	}
	return p.take(key)
}

func (p *functionWarmPool) refill(key warmKey, start func(context.Context) (*functionSandbox, error)) {
	p.mu.Lock()
	if p.closed || p.ctx.Err() != nil || p.filling || (p.entry != nil && p.entry.key == key) {
		p.mu.Unlock()
		return
	}
	old := p.entry
	p.entry = nil
	if old != nil {
		old.timer.Stop()
	}
	p.filling = true
	p.fillingKey = key
	p.fillDone = make(chan struct{})
	p.wg.Add(1)
	p.mu.Unlock()
	go func() {
		defer p.wg.Done()
		if old != nil {
			old.sandbox.close()
		}
		ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
		defer cancel()
		var s *functionSandbox
		release, err := acquireWarmStart(ctx)
		if err == nil {
			s, err = start(ctx)
			release()
		}
		p.mu.Lock()
		p.filling = false
		close(p.fillDone)
		p.fillDone = nil
		if err != nil || s == nil || p.closed || p.ctx.Err() != nil {
			p.mu.Unlock()
			if s != nil {
				s.close()
			}
			return
		}
		e := &warmEntry{key: key, sandbox: s, expires: time.Now().Add(warmSandboxTTL)}
		p.entry = e
		e.timer = time.AfterFunc(warmSandboxTTL, func() {
			p.mu.Lock()
			if p.entry != e {
				p.mu.Unlock()
				return
			}
			p.entry = nil
			p.mu.Unlock()
			e.sandbox.close()
		})
		p.mu.Unlock()
	}()
}

func (p *functionWarmPool) close() {
	p.cancel()
	p.mu.Lock()
	p.closed = true
	e := p.entry
	p.entry = nil
	if e != nil {
		e.timer.Stop()
	}
	p.mu.Unlock()
	if e != nil {
		e.sandbox.close()
	}
	p.wg.Wait()
}

// EnableWarmPool must be called before advertising the runtime. Drafts remain
// cold unless the operator explicitly opts in to short-lived draft retention.
func (r *UserFunctionRuntime) EnableWarmPool(ctx context.Context) {
	r.enableWarmPool(ctx, false)
}

// EnableWarmPoolIncludingDrafts is for explicitly configured local development.
func (r *UserFunctionRuntime) EnableWarmPoolIncludingDrafts(ctx context.Context) {
	r.enableWarmPool(ctx, true)
}

func (r *UserFunctionRuntime) enableWarmPool(ctx context.Context, drafts bool) {
	if r.warmPool == nil && r.capability.Profile == MacOSProfile {
		r.warmDrafts = drafts
		r.warmPool = newFunctionWarmPool(ctx)
	}
}

func (r *UserFunctionRuntime) CloseWarmPool() {
	if r.warmPool != nil {
		r.warmPool.close()
		r.warmPool = nil
		r.warmDrafts = false
	}
}

func (r *UserFunctionRuntime) prepareFunctionSandbox(req execution.Request, source []byte) (*functionSandbox, error) {
	dir, err := os.MkdirTemp("", "brain-function-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(canonical, "source")
	if err = os.Mkdir(root, 0o700); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(root, "source.mjs"), source, 0o600); err != nil {
		return nil, err
	}
	operation := req.Artifact.Entrypoint
	manifest := plugin.Manifest{ID: "functions", Version: req.Artifact.Version, HostAPI: 1, Entry: "source.mjs", SourceFiles: []string{"source.mjs"}, Capabilities: []string{operation}, Routes: []plugin.Route{{Operation: operation, Function: "handler", Capability: operation}}}
	policy := plugin.IsolationPolicy{FilesystemReadOnly: true, CPUMillis: int(TypeScriptCPU.Milliseconds()), MemoryBytes: TypeScriptMemory, ProcessLimit: 512, WallTime: 2 * time.Second}
	// Both function entrypoints may wait for bounded nested host calls.
	// The VM still enforces the short no-host-call execution deadline.
	policy.WallTime = 12 * time.Second
	script := filepath.Join(r.root, "scripts", "function-worker.mjs")
	descriptor := filepath.Join(canonical, "execution.json")
	var worker *plugin.TypeScriptWorker
	if r.capability.Profile == MacOSProfile {
		worker, err = plugin.NewManifestMacOSTypeScriptWorker(filepath.Join(r.root, "scripts", "run-macos-typescript-worker.sh"), script, descriptor, root, req.ProjectID, manifest, policy)
	} else {
		worker, err = plugin.NewManifestBubblewrapTypeScriptWorker(filepath.Join(r.root, "scripts", "run-sandboxed-typescript-worker.sh"), script, descriptor, root, req.ProjectID, manifest, policy)
	}
	if err != nil {
		return nil, err
	}
	keep = true
	return &functionSandbox{worker: worker, dir: dir}, nil
}
