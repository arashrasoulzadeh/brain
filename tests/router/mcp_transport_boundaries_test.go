package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brain/internal/mcp"
	"brain/internal/project"
	"brain/internal/router"
)

var errMCPTransportFixture = errors.New("fixture transport failure")

type mcpBrokenTransport struct{}

func (mcpBrokenTransport) Read([]byte) (int, error)  { return 0, errMCPTransportFixture }
func (mcpBrokenTransport) Write([]byte) (int, error) { return 0, errMCPTransportFixture }

type mcpTransportDispatcher struct {
	calls []router.Request
}

func (d *mcpTransportDispatcher) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	return []router.Operation{{Name: "fixture.read", ReadOnly: true}}, nil
}

func (d *mcpTransportDispatcher) Execute(_ context.Context, req router.Request) (router.Response, error) {
	d.calls = append(d.calls, req)
	return router.Response{RawJSON: []byte(`{"n":9007199254740993}`)}, nil
}

const mcpTransportCall = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_read"}}`

func TestMCPHTTPTransportAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		identity     *project.Project
		body         io.Reader
		want         int
	}{
		{"wrong method", http.MethodGet, nil, strings.NewReader(mcpTransportCall), http.StatusMethodNotAllowed},
		{"missing project", http.MethodPost, nil, strings.NewReader(mcpTransportCall), http.StatusNotFound},
		{"inactive project", http.MethodPost, &project.Project{ID: "alpha"}, strings.NewReader(mcpTransportCall), http.StatusNotFound},
		{"empty project", http.MethodPost, &project.Project{Active: true}, strings.NewReader(mcpTransportCall), http.StatusNotFound},
		{"body read failure", http.MethodPost, &project.Project{ID: "alpha", Active: true}, mcpBrokenTransport{}, http.StatusBadRequest},
		{"oversized body", http.MethodPost, &project.Project{ID: "alpha", Active: true}, strings.NewReader(strings.Repeat("x", (1<<20)+1)), http.StatusBadRequest},
		{"notification", http.MethodPost, &project.Project{ID: "alpha", Active: true}, strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), http.StatusAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &mcpTransportDispatcher{}
			req := httptest.NewRequest(tc.method, "/alpha/mcp", tc.body)
			if tc.identity != nil {
				req = req.WithContext(project.WithProject(req.Context(), *tc.identity))
			}
			rec := httptest.NewRecorder()
			mcp.NewServer(d).HTTPHandler(router.ScopeProject).ServeHTTP(rec, req)
			if rec.Code != tc.want || len(d.calls) != 0 || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d calls=%d cache=%q", rec.Code, len(d.calls), rec.Header().Get("Cache-Control"))
			}
			if tc.want == http.StatusAccepted && rec.Body.Len() != 0 {
				t.Fatal("notification returned a body")
			}
		})
	}
}

func TestMCPHTTPTransportPreservesTrustedScopeAndCredentials(t *testing.T) {
	d := &mcpTransportDispatcher{}
	req := httptest.NewRequest(http.MethodPost, "/alpha/mcp", strings.NewReader(mcpTransportCall))
	req = req.WithContext(project.WithProject(req.Context(), project.Project{ID: "internal-alpha", Active: true}))
	req.Header.Set("Authorization", "Bearer operator-fixture")
	req.Header.Set("X-Brain-User-Token", " user-fixture ")
	rec := httptest.NewRecorder()
	mcp.NewServer(d).HTTPHandler(router.ScopeProject).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || len(d.calls) != 1 {
		t.Fatalf("status=%d calls=%d", rec.Code, len(d.calls))
	}
	call := d.calls[0]
	if call.ProjectID != "internal-alpha" || call.Scope != router.ScopeProject || call.Surface != "mcp" || call.Auth.OperatorToken != "operator-fixture" || call.Auth.UserToken != "user-fixture" {
		t.Fatal("dispatch scope or credentials did not match the transport context")
	}
	if !json.Valid(rec.Body.Bytes()) || !bytes.Contains(rec.Body.Bytes(), []byte(`"structuredContent":{"n":9007199254740993}`)) {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
}

func TestMCPStdioTransportFailuresAndNotifications(t *testing.T) {
	server := mcp.NewServer(&mcpTransportDispatcher{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := server.ServeStdio(ctx, strings.NewReader(mcpTransportCall), io.Discard, router.ScopeSystem, "", router.Auth{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled reader: %v", err)
	}
	if err := server.ServeStdio(context.Background(), mcpBrokenTransport{}, io.Discard, router.ScopeSystem, "", router.Auth{}); !errors.Is(err, errMCPTransportFixture) {
		t.Fatalf("read failure: %v", err)
	}
	if err := server.ServeStdio(context.Background(), strings.NewReader(mcpTransportCall), mcpBrokenTransport{}, router.ScopeSystem, "", router.Auth{}); !errors.Is(err, errMCPTransportFixture) {
		t.Fatalf("write failure: %v", err)
	}
	if err := server.ServeStdio(context.Background(), strings.NewReader(strings.Repeat("x", (1<<20)+1)), io.Discard, router.ScopeSystem, "", router.Auth{}); err == nil {
		t.Fatal("oversized stdio frame accepted")
	}
	var out bytes.Buffer
	input := "\n  \n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" + mcpTransportCall + "\n"
	if err := server.ServeStdio(context.Background(), strings.NewReader(input), &out, router.ScopeSystem, "", router.Auth{}); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(out.Bytes(), []byte("\n")) != 1 || !json.Valid(bytes.TrimSpace(out.Bytes())) {
		t.Fatalf("expected one JSON-RPC response: %q", out.String())
	}
}
