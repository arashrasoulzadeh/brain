package router_test

import (
	"context"
	"encoding/json"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

func TestMCPRejectsAmbiguousEnvelopeAndToolParameters(t *testing.T) {
	const params = `"params":{"name":"fixture_delete","arguments":{"confirmed":true}}`
	for _, tc := range []struct {
		name, raw string
		code      int
	}{
		{"duplicate method", `{"jsonrpc":"2.0","id":1,"method":"ping","method":"tools/call",` + params + `}`, -32600},
		{"case alias method", `{"jsonrpc":"2.0","id":1,"method":"ping","METHOD":"tools/call",` + params + `}`, -32600},
		{"duplicate id", `{"jsonrpc":"2.0","id":1,"id":2,"method":"tools/call",` + params + `}`, -32600},
		{"duplicate params", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{},` + params + `}`, -32600},
		{"duplicate name", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"other","name":"fixture_delete"}}`, -32602},
		{"case alias name", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"other","NAME":"fixture_delete"}}`, -32602},
		{"duplicate arguments", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":{"confirmed":false},"arguments":{"confirmed":true}}}`, -32602},
		{"case alias arguments", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":{"confirmed":false},"ARGUMENTS":{"confirmed":true}}}`, -32602},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &mcpArgumentDispatcher{}
			out, ok := mcp.NewServer(d).HandleJSONRPC(context.Background(), []byte(tc.raw), router.ScopeProject, "alpha", router.Auth{})
			var reply struct{ Error *struct{ Code int } }
			if !ok || json.Unmarshal(out, &reply) != nil || reply.Error == nil || reply.Error.Code != tc.code || d.lists != 0 || len(d.calls) != 0 {
				t.Fatalf("ambiguous protocol message admitted: lists=%d calls=%d reply=%s", d.lists, len(d.calls), out)
			}
		})
	}
}

func TestMCPSingleLegacyFieldSpellingStillWorks(t *testing.T) {
	d := &mcpArgumentDispatcher{}
	raw := `{"JSONRPC":"2.0","ID":1,"METHOD":"tools/call","PARAMS":{"NAME":"fixture_delete","ARGUMENTS":{"confirmed":true}}}`
	out, ok := mcp.NewServer(d).HandleJSONRPC(context.Background(), []byte(raw), router.ScopeProject, "alpha", router.Auth{})
	if !ok || !json.Valid(out) || len(d.calls) != 1 || !d.calls[0].Confirmed {
		t.Fatalf("single legacy spelling rejected: %s", out)
	}
}
