package plugin_test

import (
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/plugin"
)

func TestEffectfulPluginCallDualFencingAndDepthLimit(t *testing.T) {
	reg := plugin.NewRegistry(1)

	// Target plugin with a worker-backed (non-declarative) route.
	targetManifest := plugin.Manifest{
		ID:           "ledger",
		Version:      "1.0.0",
		HostAPI:      1,
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"ledger.record"},
		Routes: []plugin.Route{
			{Operation: "ledger.record", Capability: "ledger.record", Function: "record"},
		},
	}
	// Caller with an effectful host.call AND a pure host.call to ledger.record.
	callerManifest := plugin.Manifest{
		ID:           "checkout",
		Version:      "1.0.0",
		HostAPI:      1,
		Declarative:  true,
		Dependencies: []string{"ledger@1.0.0"},
		Capabilities: []string{"call.ledger.ledger.record"},
		Routes: []plugin.Route{
			{
				Operation:  "checkout.commit",
				Function:   "commit",
				Capability: "call.ledger.ledger.record",
				Helper:     "host.call",
				Call:       &plugin.PluginCall{Plugin: "ledger", Version: "1.0.0", Operation: "ledger.record", Effectful: true},
			},
			{
				Operation:  "checkout.pure_attempt",
				Function:   "pureAttempt",
				Capability: "call.ledger.ledger.record",
				Helper:     "host.call",
				Call:       &plugin.PluginCall{Plugin: "ledger", Version: "1.0.0", Operation: "ledger.record", Effectful: false},
			},
		},
	}
	// Chained caller A -> B -> ledger to test maxPluginCallDepth = 2.
	hopManifest := plugin.Manifest{
		ID:           "orchestrator",
		Version:      "1.0.0",
		HostAPI:      1,
		Declarative:  true,
		Dependencies: []string{"checkout@1.0.0"},
		Capabilities: []string{"call.checkout.checkout.commit"},
		Routes: []plugin.Route{
			{
				Operation:  "orchestrator.run",
				Function:   "run",
				Capability: "call.checkout.checkout.commit",
				Helper:     "host.call",
				Call:       &plugin.PluginCall{Plugin: "checkout", Version: "1.0.0", Operation: "checkout.commit", Effectful: true},
			},
		},
	}
	tooDeepManifest := plugin.Manifest{
		ID:           "outer",
		Version:      "1.0.0",
		HostAPI:      1,
		Declarative:  true,
		Dependencies: []string{"orchestrator@1.0.0"},
		Capabilities: []string{"call.orchestrator.orchestrator.run"},
		Routes: []plugin.Route{
			{
				Operation:  "outer.run",
				Function:   "run",
				Capability: "call.orchestrator.orchestrator.run",
				Helper:     "host.call",
				Call:       &plugin.PluginCall{Plugin: "orchestrator", Version: "1.0.0", Operation: "orchestrator.run", Effectful: true},
			},
		},
	}
	for _, m := range []plugin.Manifest{targetManifest, callerManifest, hopManifest, tooDeepManifest} {
		if err := reg.Register(m); err != nil {
			t.Fatalf("register %s: %v", m.ID, err)
		}
		if err := reg.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := reg.Install("proj-a", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, capName := range m.Capabilities {
			if err := reg.Grant("proj-a", m.ID, m.Version, capName); err != nil {
				t.Fatal(err)
			}
		}
		if err := reg.Enable("proj-a", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}

	calls := 0
	if err := reg.BindWorker("proj-a", "ledger", "1.0.0", step6FuncWorker{
		readyFn: func() bool { return true },
		invokeFn: func(req plugin.WorkerRequest) plugin.WorkerResponse {
			calls++
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: json.RawMessage(`{"recorded":true}`)}
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Pure host.call still rejects non-declarative target.
	if _, err := reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "checkout", Version: "1.0.0", Operation: "checkout.pure_attempt", Payload: json.RawMessage(`{}`),
	}); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("expected ErrGrantDenied for pure host.call to worker-backed route, got %v", err)
	}

	// 2. Effectful host.call succeeds when both caller and target are installed and granted.
	resp, err := reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "checkout", Version: "1.0.0", Operation: "checkout.commit", Payload: json.RawMessage(`{}`),
	})
	if err != nil || !resp.Success || calls != 1 {
		t.Fatalf("expected effectful host.call to succeed, got resp=%+v err=%v calls=%d", resp, err, calls)
	}

	// 3. Depth 2 chain (orchestrator -> checkout -> ledger) succeeds.
	resp, err = reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "orchestrator", Version: "1.0.0", Operation: "orchestrator.run", Payload: json.RawMessage(`{}`),
	})
	if err != nil || !resp.Success || calls != 2 {
		t.Fatalf("expected depth-2 effectful chain to succeed, got resp=%+v err=%v calls=%d", resp, err, calls)
	}

	// 4. Depth 3 chain (outer -> orchestrator -> checkout -> ledger) exceeds maxPluginCallDepth and is denied!
	if _, err := reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "outer", Version: "1.0.0", Operation: "outer.run", Payload: json.RawMessage(`{}`),
	}); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("expected ErrGrantDenied for call depth > 2, got %v", err)
	}

	// 5. Disabling the target installation fails closed for effectful calls.
	preview, err := reg.PreviewDisable("proj-a", "ledger", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplyDisablePreview(preview); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "checkout", Version: "1.0.0", Operation: "checkout.commit", Payload: json.RawMessage(`{}`),
	}); err == nil {
		t.Fatal("expected effectful call to fail when target installation is disabled")
	}
}
