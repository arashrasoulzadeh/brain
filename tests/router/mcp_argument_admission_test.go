package router_test

import (
	"context"
	"encoding/json"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

type mcpArgumentDispatcher struct {
	lists int
	calls []router.Request
}

func (d *mcpArgumentDispatcher) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	d.lists++
	return []router.Operation{{Name: "fixture.delete", RequiresConfirmation: true}}, nil
}

func (d *mcpArgumentDispatcher) Execute(_ context.Context, req router.Request) (router.Response, error) {
	d.calls = append(d.calls, req)
	return router.Response{NoContent: true}, nil
}

func TestMCPArgumentsRejectAmbiguousObjectsBeforeDiscovery(t *testing.T) {
	for _, args := range []string{`[]`, `true`, `42`, `"value"`, `{"confirmed":false,"confirmed":true}`, `{"id":1,"\u0069d":2}`} {
		t.Run(args, func(t *testing.T) {
			d := &mcpArgumentDispatcher{}
			server := mcp.NewServer(d)
			raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":` + args + `}}`
			out, ok := server.HandleJSONRPC(context.Background(), []byte(raw), router.ScopeProject, "alpha", router.Auth{})
			var reply struct {
				Error *struct{ Code int }
			}
			if !ok || json.Unmarshal(out, &reply) != nil || reply.Error == nil || reply.Error.Code != -32602 || d.lists != 0 || len(d.calls) != 0 {
				t.Fatalf("invalid arguments admitted: lists=%d calls=%d reply=%s", d.lists, len(d.calls), out)
			}
		})
	}
}

func TestMCPConfirmationPreservesLosslessArgumentNumbers(t *testing.T) {
	const args = `{"confirmed":true,"n":1e1000,"integer":9007199254740993123456789}`
	d := &mcpArgumentDispatcher{}
	server := mcp.NewServer(d)
	raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":` + args + `}}`
	out, ok := server.HandleJSONRPC(context.Background(), []byte(raw), router.ScopeProject, "alpha", router.Auth{})
	if !ok || !json.Valid(out) || d.lists != 1 || len(d.calls) != 1 || !d.calls[0].Confirmed || string(d.calls[0].Input) != args {
		t.Fatalf("confirmation or exact arguments lost: lists=%d calls=%+v reply=%s", d.lists, d.calls, out)
	}
}
