package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"brain/internal/cli"
	"brain/internal/mcp"
	"brain/internal/router"
)

func TestDualCredentialCrossSurfaceParity(t *testing.T) {
	h := newParityHarness(t)
	ctx := context.Background()
	auth := router.Auth{OperatorToken: h.operatorToken, UserToken: h.userToken}
	const operation = "notes.user.me"
	check := func(raw []byte) {
		t.Helper()
		var got struct {
			Project   string `json:"project"`
			Operation string `json:"operation"`
		}
		if err := json.Unmarshal(raw, &got); err != nil || got.Project != "proj-alpha" || got.Operation != operation {
			t.Fatalf("unexpected user operation response: %s (%v)", raw, err)
		}
	}
	for _, d := range []router.Dispatcher{h.server.Router(), h.remote} {
		res, err := d.Execute(ctx, router.Request{Scope: router.ScopeProject, ProjectID: "alpha", Operation: operation, Auth: auth})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := res.MarshalJSONBytes()
		if err != nil {
			t.Fatal(err)
		}
		check(raw)
		bad := auth
		bad.UserToken = "invalid-user-token"
		if _, err := d.Execute(ctx, router.Request{Scope: router.ScopeProject, ProjectID: "alpha", Operation: operation, Auth: bad}); err == nil {
			t.Fatal("operator credential substituted for invalid user session")
		}
	}
	var out, stderr bytes.Buffer
	runner := &cli.Runner{Dispatcher: h.server.Router(), HTTPClient: h.httpClient, Stdout: &out, Stderr: &stderr, Getenv: func(string) string { return "" }}
	if err := runner.Run(ctx, []string{"call", operation, "--server", "http://brain.local", "--project", "alpha", "--token", auth.OperatorToken, "--user-token", auth.UserToken, "--json"}); err != nil {
		t.Fatalf("remote CLI dual credentials: %v", err)
	}
	check(out.Bytes())

	const rpc = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"notes_user_me","arguments":{}}}`
	checkRPC := func(raw []byte) {
		t.Helper()
		var reply struct {
			Result struct {
				IsError           bool            `json:"isError"`
				StructuredContent json.RawMessage `json:"structuredContent"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil || len(reply.Error) != 0 || reply.Result.IsError {
			t.Fatalf("MCP dual credentials failed: %s (%v)", raw, err)
		}
		check(reply.Result.StructuredContent)
	}
	out.Reset()
	if err := mcp.NewServer(h.remote).ServeStdio(ctx, strings.NewReader(rpc+"\n"), &out, router.ScopeProject, "alpha", auth); err != nil {
		t.Fatal(err)
	}
	checkRPC(out.Bytes())
	request, err := http.NewRequest(http.MethodPost, "http://brain.local/alpha/mcp", strings.NewReader(rpc))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+auth.OperatorToken)
	request.Header.Set("X-Brain-User-Token", auth.UserToken)
	response, err := h.httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("MCP HTTP status %d", response.StatusCode)
	}
	out.Reset()
	if _, err := out.ReadFrom(response.Body); err != nil {
		t.Fatal(err)
	}
	checkRPC(out.Bytes())
}
