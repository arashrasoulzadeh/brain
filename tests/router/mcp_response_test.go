package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"brain/internal/mcp"
	"brain/internal/router"
)

type mcpResponseFixture struct {
	response router.Response
}

func (f mcpResponseFixture) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	return []router.Operation{{Name: "fixture.read"}}, nil
}

func (f mcpResponseFixture) Execute(context.Context, router.Request) (router.Response, error) {
	return f.response, nil
}

func TestMCPResponseLosslessWireValues(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response router.Response
		want     string
	}{
		{"large_integer", router.Response{RawJSON: []byte(`{"n":9007199254740993123456789}`)}, `{"n":9007199254740993123456789}`},
		{"decimal", router.Response{RawJSON: []byte(`{"n":1.23000000000000000001}`)}, `{"n":1.23000000000000000001}`},
		{"exponent", router.Response{RawJSON: []byte(`{"n":1e1000}`)}, `{"n":1e1000}`},
		{"typed_integer", router.Response{Data: map[string]any{"n": int64(9007199254740993)}}, `{"n":9007199254740993}`},
		{"nested", router.Response{RawJSON: []byte(`{"rows":[{"n":9007199254740993},null]}`)}, `{"rows":[{"n":9007199254740993},null]}`},
		{"no_content", router.Response{NoContent: true}, `{"status":"success"}`},
		{"null", router.Response{RawJSON: []byte(`null`)}, `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := callMCPResponseFixture(t, tc.response)
			if result.IsError || string(result.StructuredContent) != tc.want || len(result.Content) != 1 || result.Content[0].Text != tc.want {
				t.Fatalf("MCP response did not preserve wire values: structured=%s content=%v", result.StructuredContent, result.Content)
			}
		})
	}
}

func TestMCPResponseSerializationFailures(t *testing.T) {
	for _, response := range []router.Response{
		{RawJSON: []byte(`{"n":1} trailing`)},
		{Data: make(chan int)},
	} {
		result := callMCPResponseFixture(t, response)
		var typed struct {
			Code       string `json:"code"`
			HTTPStatus int    `json:"http_status"`
		}
		if !result.IsError || json.Unmarshal(result.StructuredContent, &typed) != nil || typed.Code != "bad_gateway" || typed.HTTPStatus != http.StatusBadGateway {
			t.Fatalf("invalid response was not a typed tool error: %s", result.StructuredContent)
		}
	}
}

type mcpResponseResult struct {
	IsError           bool            `json:"isError"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	Content           []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func callMCPResponseFixture(t *testing.T, response router.Response) mcpResponseResult {
	t.Helper()
	server := mcp.NewServer(mcpResponseFixture{response: response})
	raw, hasReply := server.HandleJSONRPC(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_read","arguments":{}}}`), router.ScopeSystem, "", router.Auth{})
	var reply struct {
		Result mcpResponseResult `json:"result"`
		Error  json.RawMessage   `json:"error"`
	}
	if err := json.Unmarshal(raw, &reply); !hasReply || err != nil || len(reply.Error) != 0 {
		t.Fatalf("invalid JSON-RPC reply: %s (%v)", raw, err)
	}
	return reply.Result
}
