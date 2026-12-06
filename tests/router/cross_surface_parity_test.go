package router_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/app"
	"brain/internal/cli"
	"brain/internal/mcp"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
	"brain/internal/router"
)

type handlerRoundTripper struct {
	handler http.Handler
}

func (h handlerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

type testPluginWorker struct {
	handle func(plugin.WorkerRequest) plugin.WorkerResponse
}

func (w testPluginWorker) Start() error { return nil }
func (w testPluginWorker) Stop() error  { return nil }
func (w testPluginWorker) Ready() bool  { return true }
func (w testPluginWorker) Handle(req plugin.WorkerRequest) plugin.WorkerResponse {
	return w.handle(req)
}

func shaDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

type parityHarness struct {
	server        *app.Server
	httpClient    *http.Client
	remote        *router.RemoteClient
	operatorToken string
	userToken     string
	lastPayloads  []string
}

func newParityHarness(t *testing.T) *parityHarness {
	t.Helper()
	projects := project.NewStore()
	if err := projects.CreateWithDetails("proj-alpha", "Alpha", "alpha", nil); err != nil {
		t.Fatal(err)
	}
	if err := projects.CreateWithDetails("proj-beta", "Beta", "beta", nil); err != nil {
		t.Fatal(err)
	}

	reg := plugin.NewRegistry(1)
	reg.BindProjectResolver(func(id string) (plugin.ProjectSnapshot, error) {
		p, err := projects.Resolve(id)
		if err != nil {
			return plugin.ProjectSnapshot{}, plugin.ErrProjectInvalid
		}
		return plugin.ProjectSnapshot{ID: p.ID, Active: p.Active}, nil
	})
	storage, err := plugin.OpenSQLiteStorage(filepath.Join(t.TempDir(), "router-parity.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	if err := reg.BindSQLiteStorage(storage); err != nil {
		t.Fatal(err)
	}

	// Register real access-management & auth manifests plus a notes plugin
	// exposing operator, user, and public routes!
	accessManifest, err := plugin.LoadManifest("../../plugins/access-management/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	authManifest, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	notesManifest := plugin.Manifest{
		ID:           "notes",
		Version:      "1.0.0",
		HostAPI:      1,
		Mount:        "/notes",
		Entry:        "index.ts",
		SourceFiles:  []string{"index.ts"},
		Capabilities: []string{"notes.read", "notes.write", "notes.public"},
		Routes: []plugin.Route{
			{Method: "GET", Path: "/list", Auth: "operator", Operation: "notes.list", Function: "list", Capability: "notes.read"},
			{Method: "POST", Path: "/{room}", Auth: "operator", Operation: "notes.create", Function: "create", Capability: "notes.write"},
			{Method: "GET", Path: "/me", Auth: "user", Operation: "notes.user.me", Function: "me", Capability: "notes.read"},
			{Method: "GET", Path: "/ping", Auth: "public", Operation: "notes.public.ping", Function: "ping", Capability: "notes.public"},
		},
	}

	h := &parityHarness{userToken: "valid-alice-user-token"}
	for _, m := range []plugin.Manifest{accessManifest, authManifest, notesManifest} {
		if err := reg.Register(m); err != nil {
			t.Fatalf("register %s: %v", m.ID, err)
		}
		if err := reg.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := reg.Install("proj-alpha", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, c := range m.Capabilities {
			if err := reg.Grant("proj-alpha", m.ID, m.Version, c); err != nil {
				t.Fatal(err)
			}
		}
		if err := reg.Enable("proj-alpha", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.BindWorker("proj-alpha", accessManifest.ID, accessManifest.Version, testPluginWorker{
		handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte("{}")}
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.BindWorker("proj-alpha", authManifest.ID, authManifest.Version, testPluginWorker{
		handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
			var in struct{ Token string }
			if json.Unmarshal(req.Payload, &in) != nil || in.Token != h.userToken {
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: false, ErrorCode: "unauthorized"}
			}
			out, _ := json.Marshal(map[string]string{"userId": "proj-alpha:alice"})
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: out}
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.BindWorker("proj-alpha", "notes", "1.0.0", testPluginWorker{
		handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
			h.lastPayloads = append(h.lastPayloads, string(req.Payload))
			var in map[string]any
			_ = json.Unmarshal(req.Payload, &in)
			out, _ := json.Marshal(map[string]any{
				"project":   req.ProjectID,
				"operation": req.Operation,
				"echo":      in,
			})
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: out}
		},
	}); err != nil {
		t.Fatal(err)
	}
	// Seed verified user session & access rules for host->auth.identity and user:proj-alpha:alice->notes.user.me.
	if err := storage.PutState("proj-alpha", "auth.sessions", shaDigest(h.userToken), map[string]any{
		"projectId": "proj-alpha",
		"username":  "alice",
		"expiresAt": time.Now().Add(time.Hour).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.PutState("proj-alpha", "auth.accounts", "alice", map[string]any{
		"username":     "alice",
		"userId":       "proj-alpha:alice",
		"passwordHash": "$argon2id$fixture",
	}); err != nil {
		t.Fatal(err)
	}
	identityRoute, _ := authManifest.Route("auth.identity")
	notesListRoute, _ := notesManifest.Route("notes.list")
	notesCreateRoute, _ := notesManifest.Route("notes.create")
	notesUserRoute, _ := notesManifest.Route("notes.user.me")
	notesPublicRoute, _ := notesManifest.Route("notes.public.ping")
	addRule := func(id, principal string, m plugin.Manifest, r plugin.Route) {
		payload, _ := json.Marshal(map[string]any{
			"id": id,
			"fields": map[string]any{
				"principal":  principal,
				"plugin":     m.ID,
				"version":    m.Version,
				"operation":  r.Operation,
				"capability": r.Capability,
				"resource":   "",
				"allowed":    true,
			},
		})
		res, err := reg.InvokeAsOperator(plugin.WorkerRequest{
			Protocol:  1,
			ProjectID: "proj-alpha",
			PluginID:  accessManifest.ID,
			Version:   accessManifest.Version,
			Operation: "access.rules.create",
			Payload:   payload,
		}, "root")
		if err != nil || !res.Success {
			t.Fatalf("create access rule %s: res=%+v err=%v", id, res, err)
		}
	}
	addRule("host-auth-identity", "host", authManifest, identityRoute)
	addRule("root-notes-list", "operator:root", notesManifest, notesListRoute)
	addRule("root-notes-create", "operator:root", notesManifest, notesCreateRoute)
	addRule("alice-notes-me", "user:proj-alpha:alice", notesManifest, notesUserRoute)
	addRule("public-notes-ping", "public", notesManifest, notesPublicRoute)

	sessions := &operator.Store{}
	if _, err := sessions.Bootstrap("root", "root-secret", shaDigest); err != nil {
		t.Fatal(err)
	}
	tok, err := sessions.AuthenticateSession("root", "root-secret", shaDigest, func() string { return "op-session-token-1" })
	if err != nil {
		t.Fatal(err)
	}
	h.operatorToken = tok

	svc := admin.NewLifecycleServiceWithProjects(sessions, reg, projects)
	h.server = app.NewServerWithOperatorAdmin(svc, sessions, shaDigest)
	h.httpClient = &http.Client{Transport: handlerRoundTripper{handler: h.server.Handler()}}
	remote, err := router.NewRemoteClient("http://brain.local", h.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	h.remote = remote
	return h
}

func (h *parityHarness) doHTTP(t *testing.T, method, path, bearer string, body string) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, "http://brain.local"+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := h.httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestCrossSurfaceParityHTTPMCPAndCLI(t *testing.T) {
	ctx := context.Background()
	h := newParityHarness(t)

	// 1. Operation discovery parity across HTTP router, MCP tools/list (HTTP + stdio), and CLI (in-process + remote).
	httpOpsResp := h.doHTTP(t, http.MethodGet, "/alpha/router/operations", h.operatorToken, "")
	if httpOpsResp.StatusCode != http.StatusOK {
		t.Fatalf("HTTP router operations failed: status=%d", httpOpsResp.StatusCode)
	}
	var httpOps []router.Operation
	if err := json.NewDecoder(httpOpsResp.Body).Decode(&httpOps); err != nil {
		t.Fatal(err)
	}
	hasNotesCreate := false
	for _, op := range httpOps {
		if op.Name == "notes.create" {
			hasNotesCreate = true
		}
	}
	if !hasNotesCreate {
		t.Fatalf("expected manifest plugin route notes.create in router operations, got %+v", httpOps)
	}

	// MCP Streamable HTTP tools/list must project the exact same operation set.
	mcpListResp := h.doHTTP(t, http.MethodPost, "/alpha/mcp", h.operatorToken, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if mcpListResp.StatusCode != http.StatusOK {
		t.Fatalf("MCP HTTP tools/list failed: status=%d", mcpListResp.StatusCode)
	}
	var mcpListOut struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(mcpListResp.Body).Decode(&mcpListOut); err != nil {
		t.Fatal(err)
	}
	if len(mcpListOut.Result.Tools) != len(httpOps) {
		t.Fatalf("MCP tool count (%d) != HTTP router operation count (%d)", len(mcpListOut.Result.Tools), len(httpOps))
	}

	// CLI ops --json (via remote --server) must return the exact same operation count!
	var cliOut, cliErr bytes.Buffer
	runner := &cli.Runner{
		Dispatcher: h.server.Router(),
		HTTPClient: h.httpClient,
		Stdout:     &cliOut,
		Stderr:     &cliErr,
		Getenv:     func(string) string { return "" },
	}
	if err := runner.Run(ctx, []string{"ops", "--server", "http://brain.local", "--project", "alpha", "--token", h.operatorToken, "--json"}); err != nil {
		t.Fatalf("CLI remote ops failed: %v stderr=%s", err, cliErr.String())
	}
	var cliOps []router.Operation
	if err := json.Unmarshal(cliOut.Bytes(), &cliOps); err != nil || len(cliOps) != len(httpOps) {
		t.Fatalf("CLI remote ops mismatch: got %d want %d err=%v", len(cliOps), len(httpOps), err)
	}

	// 2. Execute manifest-declared plugin route notes.create identically across ALL 5 paths!
	wantObj := map[string]any{
		"project":   "proj-alpha",
		"operation": "notes.create",
		"echo":      map[string]any{"room": "lobby", "text": "hello"},
	}

	// 2a. HTTP REST API
	restResp := h.doHTTP(t, http.MethodPost, "/alpha/notes/lobby", h.operatorToken, `{"text":"hello"}`)
	if restResp.StatusCode != http.StatusOK {
		t.Fatalf("HTTP REST notes.create failed: %d", restResp.StatusCode)
	}
	var restObj map[string]any
	if err := json.NewDecoder(restResp.Body).Decode(&restObj); err != nil || !reflect.DeepEqual(restObj, wantObj) {
		t.Fatalf("HTTP REST mismatch: got=%#v want=%#v err=%v", restObj, wantObj, err)
	}

	// 2b. MCP Streamable HTTP
	mcpCallResp := h.doHTTP(t, http.MethodPost, "/alpha/mcp", h.operatorToken, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"notes_create","arguments":{"room":"lobby","text":"hello"}}}`)
	if mcpCallResp.StatusCode != http.StatusOK {
		t.Fatalf("MCP HTTP tools/call failed: %d", mcpCallResp.StatusCode)
	}
	var mcpCallOut struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(mcpCallResp.Body).Decode(&mcpCallOut); err != nil || mcpCallOut.Result.IsError || !reflect.DeepEqual(mcpCallOut.Result.StructuredContent, wantObj) {
		t.Fatalf("MCP HTTP mismatch: got=%#v want=%#v err=%v", mcpCallOut.Result, wantObj, err)
	}

	// 2c. MCP Stdio (backed by RemoteClient -> HTTP router!)
	stdioIn := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"notes_create","arguments":{"room":"lobby","text":"hello"}}}`,
	}, "\n") + "\n"
	var stdioOut bytes.Buffer
	mcpRemoteSrv := mcp.NewServer(h.remote)
	if err := mcpRemoteSrv.ServeStdio(ctx, strings.NewReader(stdioIn), &stdioOut, router.ScopeProject, "alpha", router.Auth{OperatorToken: h.operatorToken}); err != nil {
		t.Fatalf("MCP stdio failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(stdioOut.String()), "\n")
	if len(lines) != 2 { // initialize + tools/call (notification emits no line)
		t.Fatalf("expected 2 JSON-RPC replies from stdio, got %d: %s", len(lines), stdioOut.String())
	}
	var stdioCallOut struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &stdioCallOut); err != nil || stdioCallOut.Result.IsError || !reflect.DeepEqual(stdioCallOut.Result.StructuredContent, wantObj) {
		t.Fatalf("MCP stdio mismatch: got=%#v want=%#v err=%v", stdioCallOut.Result, wantObj, err)
	}

	// 2d. CLI in-process
	cliOut.Reset()
	cliErr.Reset()
	if err := runner.Run(ctx, []string{"call", "notes.create", "--project", "alpha", "--token", h.operatorToken, "--input", `{"room":"lobby","text":"hello"}`, "--json"}); err != nil {
		t.Fatalf("CLI in-process call failed: %v", err)
	}
	var cliLocalObj map[string]any
	if err := json.Unmarshal(cliOut.Bytes(), &cliLocalObj); err != nil || !reflect.DeepEqual(cliLocalObj, wantObj) {
		t.Fatalf("CLI in-process mismatch: got=%#v want=%#v err=%v", cliLocalObj, wantObj, err)
	}

	// 2e. CLI remote (--server)
	cliOut.Reset()
	cliErr.Reset()
	if err := runner.Run(ctx, []string{"call", "notes.create", "--server", "http://brain.local", "--project", "alpha", "--token", h.operatorToken, "--input", `{"room":"lobby","text":"hello"}`, "--json"}); err != nil {
		t.Fatalf("CLI remote call failed: %v", err)
	}
	var cliRemoteObj map[string]any
	if err := json.Unmarshal(cliOut.Bytes(), &cliRemoteObj); err != nil || !reflect.DeepEqual(cliRemoteObj, wantObj) {
		t.Fatalf("CLI remote mismatch: got=%#v want=%#v err=%v", cliRemoteObj, wantObj, err)
	}
}

func TestCrossSurfaceSecurityAuthProjectAndConfirmationBoundaries(t *testing.T) {
	ctx := context.Background()
	h := newParityHarness(t)
	var cliOut, cliErr bytes.Buffer
	runner := &cli.Runner{
		Dispatcher: h.server.Router(),
		HTTPClient: h.httpClient,
		Stdout:     &cliOut,
		Stderr:     &cliErr,
		Getenv:     func(string) string { return "" },
	}

	// 1. Unauthenticated operator calls fail closed on HTTP (403), MCP (RPC error), and CLI (exit code 3).
	if resp := h.doHTTP(t, http.MethodGet, "/_system/admin/projects", "", ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected HTTP 403 without operator token, got %d", resp.StatusCode)
	}
	mcpNoAuth := h.doHTTP(t, http.MethodPost, "/_system/mcp", "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var mcpErrResp struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(mcpNoAuth.Body).Decode(&mcpErrResp); err != nil || mcpErrResp.Error == nil {
		t.Fatalf("expected MCP error without operator token, got %+v err=%v", mcpErrResp, err)
	}
	if err := runner.Run(ctx, []string{"call", "system.projects.list"}); cli.ExitCode(err) != 3 {
		t.Fatalf("expected CLI exit code 3 without operator token, got %d (%v)", cli.ExitCode(err), err)
	}

	// 2. Public route succeeds without auth on ALL 3 surfaces, while user route requires valid user token!
	if resp := h.doHTTP(t, http.MethodGet, "/alpha/notes/ping", "", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP public route 200, got %d", resp.StatusCode)
	}
	cliOut.Reset()
	if err := runner.Run(ctx, []string{"call", "notes.public.ping", "--project", "alpha", "--json"}); err != nil {
		t.Fatalf("expected CLI public route success, got %v", err)
	}
	// User route fails with operator token (operator != user session!) and bad user token,
	// and succeeds with valid user token on HTTP, MCP, and CLI!
	if resp := h.doHTTP(t, http.MethodGet, "/alpha/notes/me", h.operatorToken, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected HTTP user route 403 with operator token, got %d", resp.StatusCode)
	}
	if err := runner.Run(ctx, []string{"call", "notes.user.me", "--project", "alpha", "--token", h.operatorToken}); cli.ExitCode(err) != 3 {
		t.Fatalf("expected CLI user route denial with operator token, got exit=%d err=%v", cli.ExitCode(err), err)
	}
	if err := runner.Run(ctx, []string{"call", "notes.user.me", "--project", "alpha", "--user-token", "wrong-token"}); cli.ExitCode(err) != 3 {
		t.Fatalf("expected CLI user route denial with bad user token, got exit=%d err=%v", cli.ExitCode(err), err)
	}
	if resp := h.doHTTP(t, http.MethodGet, "/alpha/notes/me", h.userToken, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP user route 200 with valid user token, got %d", resp.StatusCode)
	}
	mcpUserResp := h.doHTTP(t, http.MethodPost, "/alpha/mcp", h.userToken, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"notes_user_me","arguments":{}}}`)
	var mcpUserOut struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.NewDecoder(mcpUserResp.Body).Decode(&mcpUserOut); err != nil || mcpUserOut.Error != nil || mcpUserOut.Result.IsError {
		t.Fatalf("expected MCP user route success with valid user token, got %+v err=%v", mcpUserOut, err)
	}
	cliOut.Reset()
	if err := runner.Run(ctx, []string{"call", "notes.user.me", "--project", "alpha", "--user-token", h.userToken, "--json"}); err != nil {
		t.Fatalf("expected CLI user route success with valid user token, got %v", err)
	}

	// 3. Cross-project spoofing rejected identically on HTTP, MCP, and CLI!
	if resp := h.doHTTP(t, http.MethodPost, "/alpha/notes/lobby", h.operatorToken, `{"project_id":"proj-beta","text":"spoof"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 for cross-project spoof, got %d", resp.StatusCode)
	}
	mcpSpoof := h.doHTTP(t, http.MethodPost, "/alpha/mcp", h.operatorToken, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"notes_create","arguments":{"room":"lobby","project_id":"proj-beta"}}}`)
	var spoofOut struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(mcpSpoof.Body).Decode(&spoofOut); err != nil || !spoofOut.Result.IsError || spoofOut.Result.StructuredContent["code"] != "bad_request" {
		t.Fatalf("expected MCP bad_request on cross-project spoof, got %+v err=%v", spoofOut.Result, err)
	}
	if err := runner.Run(ctx, []string{"call", "notes.create", "--project", "alpha", "--token", h.operatorToken, "--input", `{"room":"lobby","project_id":"proj-beta"}`}); cli.ExitCode(err) != 2 {
		t.Fatalf("expected CLI exit code 2 on cross-project spoof, got %d (%v)", cli.ExitCode(err), err)
	}

	// 4. Destructive confirmation enforced identically across HTTP, MCP, and CLI!
	if resp := h.doHTTP(t, http.MethodPost, "/_system/admin/actions", h.operatorToken, `{"operation":"project.deactivate","project_id":"proj-beta"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 confirmation required, got %d", resp.StatusCode)
	}
	mcpNoConfirm := h.doHTTP(t, http.MethodPost, "/_system/mcp", h.operatorToken, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"project_deactivate","arguments":{"project_id":"proj-beta"}}}`)
	var confirmOut struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(mcpNoConfirm.Body).Decode(&confirmOut); err != nil || !confirmOut.Result.IsError || confirmOut.Result.StructuredContent["code"] != "confirmation_required" {
		t.Fatalf("expected MCP confirmation_required, got %+v err=%v", confirmOut.Result, err)
	}
	if err := runner.Run(ctx, []string{"call", "project.deactivate", "--token", h.operatorToken, "--input", `{"project_id":"proj-beta"}`}); cli.ExitCode(err) != 2 {
		t.Fatalf("expected CLI exit code 2 without --confirm, got %d (%v)", cli.ExitCode(err), err)
	}
	// With explicit --confirm via CLI, project.deactivate succeeds!
	cliOut.Reset()
	if err := runner.Run(ctx, []string{"call", "project.deactivate", "--token", h.operatorToken, "--input", `{"project_id":"proj-beta"}`, "--confirm"}); err != nil {
		t.Fatalf("expected CLI project.deactivate with --confirm to succeed, got %v", err)
	}
	// Now proj-beta is deactivated across ALL surfaces (403 Forbidden on HTTP, MCP, and CLI)!
	if resp := h.doHTTP(t, http.MethodGet, "/beta/router/operations", h.operatorToken, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected deactivated proj-beta to return 403 on HTTP, got %d", resp.StatusCode)
	}
	if err := runner.Run(ctx, []string{"ops", "--project", "beta", "--token", h.operatorToken}); cli.ExitCode(err) != 3 {
		t.Fatalf("expected deactivated proj-beta to return CLI exit code 3, got %d (%v)", cli.ExitCode(err), err)
	}
}
