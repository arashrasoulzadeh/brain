package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"brain/internal/router"
)

const ProtocolVersion = "2025-03-26"

// Server is the MCP (Model Context Protocol) presentation layer backed by any
// router.Dispatcher (either in-process *router.Router or *router.RemoteClient).
type Server struct {
	dispatcher router.Dispatcher
	name       string
	version    string
}

func NewServer(dispatcher router.Dispatcher) *Server {
	return &Server{
		dispatcher: dispatcher,
		name:       "brain",
		version:    "1.0.0",
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

type mcpTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpCallToolResult struct {
	Content           []mcpTextContent `json:"content"`
	StructuredContent any              `json:"structuredContent,omitempty"`
	IsError           bool             `json:"isError,omitempty"`
}

// ToolName converts a canonical router operation name (e.g. "database.records.list")
// into an MCP-safe tool identifier ("database_records_list").
func ToolName(operation string) string {
	return strings.ReplaceAll(operation, ".", "_")
}

// Reject ambiguous protocol fields before decoding into case-insensitive Go
// structs. A single legacy field spelling remains accepted, while arbitrary
// argument values are handled separately by the canonical router parser.
func uniqueProtocolFields(raw []byte, names ...string) bool {
	fields, err := router.ParseJSONObject(raw)
	if err != nil {
		return false
	}
	for _, name := range names {
		seen := false
		for key := range fields {
			if strings.EqualFold(key, name) {
				if seen {
					return false
				}
				seen = true
			}
		}
	}
	return true
}

// HandleJSONRPC processes one JSON-RPC 2.0 MCP message and returns the encoded
// response bytes, or (nil, false) for JSON-RPC notifications that require no reply.
func (s *Server) HandleJSONRPC(ctx context.Context, raw []byte, scope router.Scope, projectID string, auth router.Auth) ([]byte, bool) {
	var req rpcRequest
	if !uniqueProtocolFields(raw, "jsonrpc", "id", "method", "params") || json.Unmarshal(raw, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" {
		resp := rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32600, Message: "invalid JSON-RPC 2.0 request"},
		}
		out, _ := json.Marshal(resp)
		return out, true
	}

	isNotification := len(bytes.TrimSpace(req.ID)) == 0 || string(bytes.TrimSpace(req.ID)) == "null"
	reply := func(result any, rpcErr *rpcError) ([]byte, bool) {
		if isNotification {
			return nil, false
		}
		out, _ := json.Marshal(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  result,
			Error:   rpcErr,
		})
		return out, true
	}

	switch req.Method {
	case "initialize":
		return reply(map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    s.name,
				"version": s.version,
			},
		}, nil)

	case "notifications/initialized":
		return nil, false

	case "ping":
		return reply(map[string]any{}, nil)

	case "tools/list":
		ops, err := s.dispatcher.ListOperations(ctx, scope, projectID, auth)
		if err != nil {
			code := -32000
			msg := err.Error()
			if rErr, ok := router.AsError(err); ok {
				msg = fmt.Sprintf("%s: %s", rErr.Code, rErr.Message)
			}
			return reply(nil, &rpcError{Code: code, Message: msg})
		}
		tools := make([]mcpTool, 0, len(ops))
		for _, op := range ops {
			desc := op.Summary
			if op.RequiresConfirmation {
				desc += " [requires confirmed=true]"
			}
			schema := op.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, mcpTool{
				Name:        ToolName(op.Name),
				Description: desc,
				InputSchema: schema,
				Annotations: map[string]any{
					"readOnlyHint":    op.ReadOnly,
					"destructiveHint": op.RequiresConfirmation,
				},
			})
		}
		return reply(map[string]any{"tools": tools}, nil)

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !uniqueProtocolFields(req.Params, "name", "arguments") || json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
			return reply(nil, &rpcError{Code: -32602, Message: "invalid tools/call parameters"})
		}
		args := bytes.TrimSpace(params.Arguments)
		if len(args) == 0 || bytes.Equal(args, []byte("null")) {
			args = []byte("{}")
		}
		// Use the canonical object parser before discovery or dispatch. Keep
		// raw numbers intact when extracting the explicit confirmation flag.
		parsedArgs, err := router.ParseJSONObject(args)
		if err != nil {
			return reply(nil, &rpcError{Code: -32602, Message: "invalid tools/call arguments"})
		}
		confirmed := bytes.Equal(parsedArgs["confirmed"], []byte("true"))

		ops, err := s.dispatcher.ListOperations(ctx, scope, projectID, auth)
		if err != nil {
			return reply(errorToolResult(err), nil)
		}
		var target *router.Operation
		for i := range ops {
			if ops[i].Name == params.Name || ToolName(ops[i].Name) == params.Name {
				target = &ops[i]
				break
			}
		}
		if target == nil {
			return reply(nil, &rpcError{Code: -32602, Message: "unknown or unauthorized tool: " + params.Name})
		}

		res, err := s.dispatcher.Execute(ctx, router.Request{
			Operation: target.Name,
			Scope:     scope,
			ProjectID: projectID,
			Input:     args,
			Confirmed: confirmed,
			Auth:      auth,
			Surface:   "mcp",
		})
		if err != nil {
			return reply(errorToolResult(err), nil)
		}
		return reply(successToolResult(res), nil)

	default:
		return reply(nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

func successToolResult(res router.Response) mcpCallToolResult {
	raw, err := res.MarshalJSONBytes()
	if err != nil {
		return errorToolResult(&router.Error{Code: "bad_gateway", Status: http.StatusBadGateway, Message: "invalid dispatch response"})
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		structured := map[string]any{"status": "success"}
		text, _ := json.Marshal(structured)
		return mcpCallToolResult{
			Content:           []mcpTextContent{{Type: "text", Text: string(text)}},
			StructuredContent: structured,
		}
	}
	if !json.Valid(raw) {
		return errorToolResult(&router.Error{Code: "bad_gateway", Status: http.StatusBadGateway, Message: "invalid dispatch response"})
	}
	// Keep the canonical router JSON intact: decoding to interface{} rounds
	// integers and decimals through float64 before re-encoding structured output.
	return mcpCallToolResult{
		Content:           []mcpTextContent{{Type: "text", Text: string(raw)}},
		StructuredContent: json.RawMessage(raw),
	}
}

func errorToolResult(err error) mcpCallToolResult {
	payload := map[string]any{"status": "error", "code": "error", "message": err.Error()}
	if rErr, ok := router.AsError(err); ok {
		payload["code"] = rErr.Code
		payload["http_status"] = rErr.Status
		payload["message"] = rErr.Message
	}
	text, _ := json.Marshal(payload)
	return mcpCallToolResult{
		Content:           []mcpTextContent{{Type: "text", Text: string(text)}},
		StructuredContent: payload,
		IsError:           true,
	}
}
