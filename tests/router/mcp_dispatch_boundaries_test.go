package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

type mcpDispatchBoundaryFixture struct {
	listErr, executeErr error
	lists               int
	calls               []router.Request
}

func (f *mcpDispatchBoundaryFixture) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	f.lists++
	return []router.Operation{
		{Name: "fixture.read", Summary: "Read", ReadOnly: true},
		{Name: "fixture.delete", Summary: "Delete", RequiresConfirmation: true, InputSchema: map[string]any{"type": "object", "required": []string{"id"}}},
	}, f.listErr
}

func (f *mcpDispatchBoundaryFixture) Execute(_ context.Context, req router.Request) (router.Response, error) {
	f.calls = append(f.calls, req)
	return router.Response{NoContent: true}, f.executeErr
}

type mcpBoundaryReply struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func mcpBoundaryCall(t *testing.T, server *mcp.Server, raw string) mcpBoundaryReply {
	t.Helper()
	out, ok := server.HandleJSONRPC(context.Background(), []byte(raw), router.ScopeProject, "alpha", router.Auth{OperatorToken: "fixture-token"})
	var reply mcpBoundaryReply
	if !ok || json.Unmarshal(out, &reply) != nil {
		t.Fatalf("expected JSON-RPC response: %q", out)
	}
	return reply
}

func TestMCPDispatchRejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		code      int
		lists     int
	}{
		{"malformed", `{`, -32600, 0},
		{"wrong version", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, -32600, 0},
		{"missing method", `{"jsonrpc":"2.0","id":1}`, -32600, 0},
		{"unknown method", `{"jsonrpc":"2.0","id":1,"method":"missing"}`, -32601, 0},
		{"invalid params", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[]}`, -32602, 0},
		{"empty name", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":" "}}`, -32602, 0},
		{"unknown tool", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"missing"}}`, -32602, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &mcpDispatchBoundaryFixture{}
			reply := mcpBoundaryCall(t, mcp.NewServer(f), tc.raw)
			if reply.Error == nil || reply.Error.Code != tc.code || f.lists != tc.lists || len(f.calls) != 0 {
				t.Fatalf("unexpected response: %+v; lists=%d calls=%d", reply.Error, f.lists, len(f.calls))
			}
		})
	}
}

func TestMCPDispatchDiscoveryFailuresAndSchema(t *testing.T) {
	const list = `{"jsonrpc":"2.0","id":"list","method":"tools/list"}`
	const call = `{"jsonrpc":"2.0","id":"call","method":"tools/call","params":{"name":"fixture_read"}}`
	for _, tc := range []struct {
		err     error
		message string
	}{
		{errors.New("fixture unavailable"), "fixture unavailable"},
		{&router.Error{Code: "forbidden", Status: http.StatusForbidden, Message: "denied"}, "forbidden: denied"},
	} {
		f := &mcpDispatchBoundaryFixture{listErr: tc.err}
		server := mcp.NewServer(f)
		reply := mcpBoundaryCall(t, server, list)
		if reply.Error == nil || reply.Error.Code != -32000 || reply.Error.Message != tc.message || string(reply.ID) != `"list"` {
			t.Fatalf("unexpected list error: %+v", reply.Error)
		}
		reply = mcpBoundaryCall(t, server, call)
		var result struct {
			IsError bool `json:"isError"`
		}
		if reply.Error != nil || json.Unmarshal(reply.Result, &result) != nil || !result.IsError || len(f.calls) != 0 {
			t.Fatalf("discovery failure dispatched a tool: %s", reply.Result)
		}
	}
	f := &mcpDispatchBoundaryFixture{}
	reply := mcpBoundaryCall(t, mcp.NewServer(f), list)
	var result struct {
		Tools []struct {
			Name, Description string
			InputSchema       map[string]json.RawMessage
			Annotations       map[string]bool
		} `json:"tools"`
	}
	if reply.Error != nil || json.Unmarshal(reply.Result, &result) != nil || len(result.Tools) != 2 {
		t.Fatalf("unexpected tools: %s", reply.Result)
	}
	read, remove := result.Tools[0], result.Tools[1]
	if read.Name != "fixture_read" || string(read.InputSchema["type"]) != `"object"` || string(read.InputSchema["properties"]) != `{}` || !read.Annotations["readOnlyHint"] || read.Annotations["destructiveHint"] {
		t.Fatalf("unexpected default schema: %+v", read)
	}
	if remove.Name != "fixture_delete" || !strings.Contains(remove.Description, "confirmed=true") || string(remove.InputSchema["required"]) != `["id"]` || !remove.Annotations["destructiveHint"] {
		t.Fatalf("confirmation metadata lost: %+v", remove)
	}
}

func TestMCPDispatchConfirmationAndNotifications(t *testing.T) {
	for _, tc := range []struct {
		args, want string
		confirmed  bool
	}{
		{"", `{}`, false},
		{`,"arguments":null`, `{}`, false},
		{`,"arguments":{"confirmed":true,"id":1}`, `{"confirmed":true,"id":1}`, true},
		{`,"arguments":{"confirmed":"true"}`, `{"confirmed":"true"}`, false},
	} {
		f := &mcpDispatchBoundaryFixture{executeErr: &router.Error{Code: "conflict", Status: http.StatusConflict, Message: "fixture conflict"}}
		server := mcp.NewServer(f)
		reply := mcpBoundaryCall(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture.delete"`+tc.args+`}}`)
		if reply.Error != nil || len(f.calls) != 1 || !strings.Contains(string(reply.Result), `"isError":true`) {
			t.Fatalf("unexpected dispatch result: %s", reply.Result)
		}
		got := f.calls[0]
		if got.Confirmed != tc.confirmed || string(got.Input) != tc.want || got.Operation != "fixture.delete" || got.ProjectID != "alpha" || got.Scope != router.ScopeProject || got.Auth.OperatorToken != "fixture-token" {
			t.Fatalf("unexpected canonical request: %+v", got)
		}
	}
	f := &mcpDispatchBoundaryFixture{}
	server := mcp.NewServer(f)
	for _, raw := range []string{`{"jsonrpc":"2.0","method":"ping"}`, `{"jsonrpc":"2.0","id":null,"method":"ping"}`} {
		if out, ok := server.HandleJSONRPC(context.Background(), []byte(raw), router.ScopeSystem, "", router.Auth{}); ok || len(out) != 0 {
			t.Fatalf("notification returned a response: %s", out)
		}
	}
	init := mcpBoundaryCall(t, server, `{"jsonrpc":"2.0","id":7,"method":"initialize"}`)
	var info struct {
		ProtocolVersion string
		ServerInfo      struct{ Name, Version string }
	}
	if init.Error != nil || string(init.ID) != "7" || json.Unmarshal(init.Result, &info) != nil || info.ProtocolVersion != mcp.ProtocolVersion || info.ServerInfo.Name != "brain" || info.ServerInfo.Version == "" {
		t.Fatalf("unexpected initialize response: %s", init.Result)
	}
	reply := mcpBoundaryCall(t, server, `{"jsonrpc":"2.0","id":42,"method":"ping"}`)
	if reply.Error != nil || string(reply.ID) != "42" || string(reply.Result) != `{}` {
		t.Fatalf("unexpected ping reply: %+v", reply)
	}
}
