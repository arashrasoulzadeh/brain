package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

type mcpNotificationDispatcher struct {
	lists int
}

func (d *mcpNotificationDispatcher) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	d.lists++
	return nil, errors.New("fixture discovery unavailable")
}

func (*mcpNotificationDispatcher) Execute(context.Context, router.Request) (router.Response, error) {
	return router.Response{}, errors.New("unexpected execution")
}

func TestMCPNotificationErrorsDoNotProduceUnsolicitedReplies(t *testing.T) {
	for _, tc := range []struct {
		method string
		params string
		code   int
	}{
		{"missing", "", -32601},
		{"tools/call", `,"params":{}`, -32602},
		{"tools/list", "", -32000},
	} {
		for _, id := range []string{"", `,"id":null`} {
			d := &mcpNotificationDispatcher{}
			server := mcp.NewServer(d)
			message := `{"jsonrpc":"2.0","method":"` + tc.method + `"` + tc.params
			if out, ok := server.HandleJSONRPC(context.Background(), []byte(message+id+`}`), router.ScopeSystem, "", router.Auth{}); ok || len(out) != 0 {
				t.Errorf("notification %s%s returned %s", tc.method, id, out)
			}
			out, ok := server.HandleJSONRPC(context.Background(), []byte(message+`,"id":9}`), router.ScopeSystem, "", router.Auth{})
			var reply struct {
				ID    int
				Error *struct{ Code int }
			}
			if !ok || json.Unmarshal(out, &reply) != nil || reply.ID != 9 || reply.Error == nil || reply.Error.Code != tc.code {
				t.Fatalf("correlated error reply lost: %s", out)
			}
		}
	}
}

func TestMCPStdioKeepsNextRequestResponseCorrelated(t *testing.T) {
	server := mcp.NewServer(&mcpNotificationDispatcher{})
	input := `{"jsonrpc":"2.0","method":"tools/list"}` + "\n" + `{"jsonrpc":"2.0","id":7,"method":"ping"}` + "\n"
	var out strings.Builder
	if err := server.ServeStdio(context.Background(), strings.NewReader(input), &out, router.ScopeSystem, "", router.Auth{}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\"jsonrpc\":\"2.0\",\"id\":7,\"result\":{}}\n" {
		t.Fatalf("unexpected stdio replies: %q", out.String())
	}
}
