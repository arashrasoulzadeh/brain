package plugin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type step6FuncWorker struct {
	readyFn  func() bool
	invokeFn func(plugin.WorkerRequest) plugin.WorkerResponse
}

func (w step6FuncWorker) Start() error { return nil }
func (w step6FuncWorker) Stop() error  { return nil }
func (w step6FuncWorker) Ready() bool  { return w.readyFn() }
func (w step6FuncWorker) Handle(req plugin.WorkerRequest) plugin.WorkerResponse {
	return w.invokeFn(req)
}

func TestExternalHTTPWorkerHandshakeCredentialAndBounds(t *testing.T) {
	reg := plugin.NewRegistry(1)
	manifest := plugin.Manifest{
		ID:           "ext-echo",
		Version:      "1.0.0",
		HostAPI:      1,
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"ext.run"},
		Routes: []plugin.Route{
			{Operation: "ext.run", Capability: "ext.run", Function: "run"},
		},
	}
	if err := reg.Register(manifest); err != nil {
		t.Fatal(err)
	}
	if err := reg.SetReadiness("ext-echo", "1.0.0", true); err != nil {
		t.Fatal(err)
	}
	if err := reg.Install("proj-a", "ext-echo", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Grant("proj-a", "ext-echo", "1.0.0", "ext.run"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Enable("proj-a", "ext-echo", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	allowActor := true
	broker := &plugin.Broker{
		Registry:    reg,
		ActorAllows: func(actorID, capability, resource string) bool { return allowActor && capability == "ext.run" },
	}

	const secret = "test-external-worker-hmac-secret"
	var sawCredential string
	var oversized bool
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/handshake":
				var h plugin.Handshake
				if err := json.NewDecoder(r.Body).Decode(&h); err != nil {
					t.Fatal(err)
				}
				if !plugin.AuthenticateHandshake(h, secret) {
					return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("{}"))}, nil
				}
				if err := plugin.ValidateHandshakeForProject(h, 1, "svc-ext", "proj-a"); err != nil {
					return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("{}"))}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"accepted":true,"protocol":1}`)),
				}, nil
			case "/invoke":
				sawCredential = r.Header.Get("X-Brain-Invocation-Credential")
				if r.Header.Get("X-Brain-Project") != "proj-a" || sawCredential == "" {
					return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("{}"))}, nil
				}
				if oversized {
					big := bytes.Repeat([]byte("a"), 300*1024)
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(big))}, nil
				}
				resp := plugin.WorkerResponse{Protocol: 1, Success: true, Payload: json.RawMessage(`{"ok":true}`)}
				raw, _ := json.Marshal(resp)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
		}),
	}

	// Reject insecure non-localhost HTTP endpoint.
	if _, err := plugin.NewExternalHTTPWorker(plugin.ExternalHTTPWorkerConfig{
		Endpoint: "http://evil.example.com", ProjectID: "proj-a", Service: "svc-ext",
		PluginID: "ext-echo", Version: "1.0.0", Capability: "ext.run", Protocol: 1, Secret: secret,
	}); err == nil {
		t.Fatal("expected insecure remote HTTP endpoint to be rejected")
	}

	worker, err := plugin.NewExternalHTTPWorker(plugin.ExternalHTTPWorkerConfig{
		Endpoint: "https://worker.internal", ProjectID: "proj-a", Service: "svc-ext",
		PluginID: "ext-echo", Version: "1.0.0", Capability: "ext.run", Protocol: 1,
		Secret: secret, Client: client, Broker: broker, CallTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worker.Ready() {
		t.Fatal("external worker must not be ready before handshake")
	}
	if err := worker.PerformHandshake(context.Background()); err != nil {
		t.Fatalf("handshake failed: %v", err)
	}
	if !worker.Ready() {
		t.Fatal("expected worker ready after authenticated handshake")
	}

	// Register worker with Registry and invoke as an authorized operator.
	if err := reg.BindWorker("proj-a", "ext-echo", "1.0.0", worker); err != nil {
		t.Fatal(err)
	}
	resp, err := reg.InvokeAsOperator(plugin.WorkerRequest{
		Protocol:  1,
		ProjectID: "proj-a",
		PluginID:  "ext-echo",
		Version:   "1.0.0",
		Operation: "ext.run",
		Payload:   json.RawMessage(`{}`),
	}, "operator:alice")
	if err != nil || !resp.Success || sawCredential == "" {
		t.Fatalf("expected successful credential-bound external invocation, got resp=%+v err=%v cred=%q", resp, err, sawCredential)
	}

	// Wrong project is rejected directly by worker scope check.
	crossResp := worker.Handle(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-b", PluginID: "ext-echo", Version: "1.0.0", Operation: "ext.run",
	})
	if crossResp.Success || crossResp.ErrorCode != "scope_denied" {
		t.Fatalf("expected cross-project denial, got %+v", crossResp)
	}

	// Oversized response is rejected before decoding.
	oversized = true
	overResp, _ := reg.InvokeAsOperator(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "ext-echo", Version: "1.0.0", Operation: "ext.run", Payload: json.RawMessage(`{}`),
	}, "operator:alice")
	if overResp.Success || overResp.ErrorCode != "response_too_large" {
		t.Fatalf("expected response_too_large, got %+v", overResp)
	}
	oversized = false

	// Revoking actor permission denies credential issuance before calling transport.
	allowActor = false
	deniedResp, _ := reg.InvokeAsOperator(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "ext-echo", Version: "1.0.0", Operation: "ext.run", Payload: json.RawMessage(`{}`),
	}, "operator:alice")
	if deniedResp.Success || deniedResp.ErrorCode != "credential_denied" {
		t.Fatalf("expected credential_denied when actor revoked, got %+v", deniedResp)
	}
}

func TestRoomsToAnalyticsAndSubscriptionsIsolationSchemaAndRecursion(t *testing.T) {
	reg := plugin.NewRegistry(1)
	roomsManifest := plugin.Manifest{
		ID:           "rooms",
		Version:      "1.0.0",
		HostAPI:      1,
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"rooms.write"},
		Routes:       []plugin.Route{{Operation: "rooms.join", Capability: "rooms.write", Function: "join"}},
		Events: []plugin.EventSpec{
			{Name: "room.joined", Fields: map[string]string{"room_id": "string", "user_id": "string"}},
		},
	}
	analyticsManifest := plugin.Manifest{
		ID:           "analytics",
		Version:      "1.0.0",
		HostAPI:      1,
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"observe.rooms.room.joined"},
		Routes:       []plugin.Route{{Operation: "analytics.noop", Capability: "observe.rooms.room.joined", Function: "noop"}},
		Observers: []plugin.ObserverSpec{
			{Plugin: "rooms", Event: "room.joined", Function: "observeRoom", Capability: "observe.rooms.room.joined"},
		},
	}
	subsManifest := plugin.Manifest{
		ID:           "subscriptions",
		Version:      "1.0.0",
		HostAPI:      1,
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"observe.rooms.room.joined"},
		Routes:       []plugin.Route{{Operation: "subscriptions.noop", Capability: "observe.rooms.room.joined", Function: "noop"}},
		Observers: []plugin.ObserverSpec{
			{Plugin: "rooms", Event: "room.joined", Function: "observeRoom", Capability: "observe.rooms.room.joined"},
		},
	}
	for _, m := range []plugin.Manifest{roomsManifest, analyticsManifest, subsManifest} {
		if err := reg.Register(m); err != nil {
			t.Fatalf("register %s: %v", m.ID, err)
		}
		if err := reg.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, proj := range []string{"proj-a", "proj-b"} {
		for _, m := range []plugin.Manifest{roomsManifest, analyticsManifest, subsManifest} {
			if err := reg.Install(proj, m.ID, m.Version); err != nil {
				t.Fatal(err)
			}
			for _, capName := range m.Capabilities {
				if err := reg.Grant(proj, m.ID, m.Version, capName); err != nil {
					t.Fatal(err)
				}
			}
			if err := reg.Enable(proj, m.ID, m.Version); err != nil {
				t.Fatal(err)
			}
		}
	}

	analyticsSeen := map[string]int{}
	subsSeen := map[string]int{}
	emitInvalid := false
	recursiveObserver := false

	for _, proj := range []string{"proj-a", "proj-b"} {
		p := proj
		_ = reg.BindWorker(p, "rooms", "1.0.0", step6FuncWorker{
			readyFn: func() bool { return true },
			invokeFn: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				payload := json.RawMessage(`{"room_id":"r1","user_id":"u1"}`)
				if emitInvalid {
					payload = json.RawMessage(`{"room_id":123}`) // wrong type + missing field
				}
				return plugin.WorkerResponse{
					Protocol:     req.Protocol,
					Success:      true,
					Payload:      json.RawMessage(`{"joined":true}`),
					Observations: []plugin.ObservationIntent{{Event: "room.joined", Payload: payload}},
				}
			},
		})
		_ = reg.BindWorker(p, "analytics", "1.0.0", step6FuncWorker{
			readyFn: func() bool { return true },
			invokeFn: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				analyticsSeen[req.ProjectID]++
				resp := plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: json.RawMessage(`{"recorded":true}`)}
				if recursiveObserver {
					resp.Observations = []plugin.ObservationIntent{{Event: "room.joined", Payload: json.RawMessage(`{"room_id":"r1","user_id":"u1"}`)}}
				}
				return resp
			},
		})
		_ = reg.BindWorker(p, "subscriptions", "1.0.0", step6FuncWorker{
			readyFn: func() bool { return true },
			invokeFn: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				subsSeen[req.ProjectID]++
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: json.RawMessage(`{"pushed":true}`)}
			},
		})
	}

	// 1. Valid rooms event in proj-a reaches analytics & subscriptions ONLY in proj-a (never proj-b).
	resp, err := reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "rooms", Version: "1.0.0", Operation: "rooms.join", Payload: json.RawMessage(`{}`),
	})
	if err != nil || !resp.Success {
		t.Fatalf("rooms.join failed: resp=%+v err=%v", resp, err)
	}
	if analyticsSeen["proj-a"] != 1 || subsSeen["proj-a"] != 1 || analyticsSeen["proj-b"] != 0 || subsSeen["proj-b"] != 0 {
		t.Fatalf("project isolation violated: analytics=%v subs=%v", analyticsSeen, subsSeen)
	}

	// 2. Invalid event schema payload is rejected and never delivered to observers.
	emitInvalid = true
	_, _ = reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "rooms", Version: "1.0.0", Operation: "rooms.join", Payload: json.RawMessage(`{}`),
	})
	if analyticsSeen["proj-a"] != 1 || subsSeen["proj-a"] != 1 {
		t.Fatalf("invalid schema event should not have been delivered: analytics=%v subs=%v", analyticsSeen, subsSeen)
	}

	// 3. Observer attempting recursive observation emission is blocked (no infinite fanout).
	emitInvalid = false
	recursiveObserver = true
	_, _ = reg.Invoke(plugin.WorkerRequest{
		Protocol: 1, ProjectID: "proj-a", PluginID: "rooms", Version: "1.0.0", Operation: "rooms.join", Payload: json.RawMessage(`{}`),
	})
	if analyticsSeen["proj-a"] != 2 || subsSeen["proj-a"] != 2 {
		t.Fatalf("recursive observation was not prevented: analytics=%v subs=%v", analyticsSeen, subsSeen)
	}
}
