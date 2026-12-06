package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"brain/internal/operator"
	"brain/internal/project"
)

// Scope identifies whether an operation targets the server control plane or a
// specific host-resolved project namespace.
type Scope string

const (
	ScopeSystem  Scope = "system"
	ScopeProject Scope = "project"
)

// AuthKind identifies the authentication boundary required by an operation.
type AuthKind string

const (
	AuthOperator AuthKind = "operator"
	AuthUser     AuthKind = "user"
	AuthPublic   AuthKind = "public"
)

// Operation is the canonical transport-neutral descriptor for one host or
// manifest-declared plugin operation shared by HTTP API, MCP, and CLI layers.
type Operation struct {
	Name                 string         `json:"name"`
	Scope                Scope          `json:"scope"`
	Auth                 AuthKind       `json:"auth"`
	Summary              string         `json:"summary"`
	RequiresConfirmation bool           `json:"requires_confirmation,omitempty"`
	ReadOnly             bool           `json:"read_only,omitempty"`
	PluginID             string         `json:"plugin_id,omitempty"`
	PluginVersion        string         `json:"plugin_version,omitempty"`
	HTTPMethod           string         `json:"http_method,omitempty"`
	HTTPPath             string         `json:"http_path,omitempty"`
	ResourceField        string         `json:"resource_field,omitempty"`
	InputSchema          map[string]any `json:"input_schema"`
}

// Auth carries transport-authenticated credentials. It is never serialized into
// worker payloads, logs, or tool inputs.
type Auth struct {
	OperatorToken string
	OperatorActor operator.Actor
	HasActor      bool
	UserToken     string
}

// Request is the canonical input accepted by the unified Router across HTTP,
// MCP, and CLI presentation layers.
type Request struct {
	Operation string          `json:"operation"`
	Scope     Scope           `json:"scope,omitempty"`
	ProjectID string          `json:"project_id,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Confirmed bool            `json:"confirmed,omitempty"`

	// Optional pre-matched HTTP route (used by HTTP plugin presentation layer).
	HTTPMethod  string            `json:"-"`
	HTTPPath    string            `json:"-"`
	RawQuery    string            `json:"-"`
	QueryParams map[string]string `json:"-"`
	Auth        Auth              `json:"-"`
	Surface     string            `json:"-"` // "http", "mcp", "cli" (observability only; never weakens auth)
}

// Response is the canonical transport-neutral result returned by the Router.
type Response struct {
	Data      any    `json:"data,omitempty"`
	RawJSON   []byte `json:"-"`
	NoContent bool   `json:"no_content,omitempty"`
	NoStore   bool   `json:"-"`
}

// MarshalJSONBytes returns the exact JSON representation of the response payload.
func (r Response) MarshalJSONBytes() ([]byte, error) {
	if len(r.RawJSON) > 0 {
		return r.RawJSON, nil
	}
	if r.NoContent || r.Data == nil {
		return nil, nil
	}
	return json.Marshal(r.Data)
}

// Error is a typed router error mapped cleanly by HTTP, MCP, and CLI adapters.
type Error struct {
	Code    string `json:"code"`
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func newError(status int, code, message string) *Error {
	return &Error{Code: code, Status: status, Message: message}
}

// AsError extracts a typed router.Error from err.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// Dispatcher is the single interface implemented by both the in-process *Router
// and *RemoteClient so CLI and MCP layers work identically locally or remotely.
type Dispatcher interface {
	ListOperations(ctx context.Context, scope Scope, projectID string, auth Auth) ([]Operation, error)
	Execute(ctx context.Context, req Request) (Response, error)
}

const maxRouterInputBytes = 1 << 20

// ParseJSONObject strictly decodes a JSON object, rejecting duplicate keys,
// non-objects, oversized inputs, and trailing tokens while preserving exact numbers.
func ParseJSONObject(data []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	if len(trimmed) > maxRouterInputBytes {
		return nil, newError(http.StatusBadRequest, "bad_request", "request payload too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, newError(http.StatusBadRequest, "bad_request", "JSON object required")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, newError(http.StatusBadRequest, "bad_request", "malformed JSON object")
		}
		key, ok := token.(string)
		if !ok {
			return nil, newError(http.StatusBadRequest, "bad_request", "invalid object property")
		}
		if _, repeated := fields[key]; repeated {
			return nil, newError(http.StatusBadRequest, "bad_request", "duplicate object property")
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, newError(http.StatusBadRequest, "bad_request", "malformed JSON value")
		}
		fields[key] = raw
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return nil, newError(http.StatusBadRequest, "bad_request", "malformed JSON object")
	}
	var extra json.RawMessage
	if decoder.Decode(&extra) != io.EOF {
		return nil, newError(http.StatusBadRequest, "bad_request", "trailing JSON")
	}
	return fields, nil
}

// CheckProjectIdentity ensures any project_id/projectId/project key in fields
// matches the host-resolved project ID or slug (never allowing cross-project spoofing).
func CheckProjectIdentity(p project.Project, fields map[string]json.RawMessage) bool {
	for _, key := range []string{"project_id", "projectId", "project"} {
		raw, exists := fields[key]
		if !exists {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" || (value != p.ID && value != p.Slug) {
			return false
		}
	}
	return true
}

func formatStatusText(status int) string {
	text := http.StatusText(status)
	if text == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return text
}
