package router_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brain/internal/router"
)

func TestRemoteTransportProjectAndCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if r.URL.EscapedPath() != "/alpha%2Fbeta/router/operations" || r.Header.Get("Authorization") != "Bearer user-fixture" {
				t.Errorf("unexpected discovery request: %s %s", r.URL.EscapedPath(), r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `[{"name":"fixture"}]`)
		case http.MethodPost:
			if r.URL.EscapedPath() != "/alpha%2Fbeta/router/dispatch" || r.Header.Get("Authorization") != "Bearer operator-fixture" || r.Header.Get("X-Brain-Surface") != "cli" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected dispatch request: %s %v", r.URL.EscapedPath(), r.Header)
			}
			var payload map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload) != 3 || string(payload["operation"]) != `"fixture"` || string(payload["confirmed"]) != "true" || string(payload["input"]) != `{"count":9007199254740993}` {
				t.Errorf("unexpected dispatch payload: %v, %v", payload, err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method: %s", r.Method)
		}
	}))
	defer server.Close()
	client, err := router.NewRemoteClient("  "+server.URL+"/ \t", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ops, err := client.ListOperations(context.Background(), router.ScopeProject, "alpha/beta", router.Auth{UserToken: "user-fixture"})
	if err != nil || len(ops) != 1 || ops[0].Name != "fixture" {
		t.Fatalf("unexpected operation list: %v, %v", ops, err)
	}
	res, err := client.Execute(context.Background(), router.Request{ProjectID: "alpha/beta", Operation: "fixture", Input: json.RawMessage(`{"count":9007199254740993}`), Confirmed: true, Surface: "cli", Auth: router.Auth{OperatorToken: "operator-fixture", UserToken: "user-fixture"}})
	if err != nil || !res.NoContent || len(res.RawJSON) != 0 {
		t.Fatalf("unexpected dispatch response: %+v, %v", res, err)
	}
}

func TestRemoteTransportRejectsInvalidInputs(t *testing.T) {
	for _, base := range []string{"%", "ftp://brain.local", "http://", ""} {
		if _, err := router.NewRemoteClient(base, nil); err == nil {
			t.Errorf("accepted invalid URL %q", base)
		}
	}
	client, err := router.NewRemoteClient("https://brain.local", nil)
	if err != nil || client.HTTP == nil || client.HTTP.Timeout <= 0 {
		t.Fatalf("invalid default client: %v, %v", client, err)
	}
	_, listErr := client.ListOperations(context.Background(), router.ScopeProject, "", router.Auth{})
	_, scopeErr := client.Execute(context.Background(), router.Request{Scope: router.ScopeProject, Operation: "fixture"})
	_, inputErr := client.Execute(context.Background(), router.Request{Operation: "fixture", Input: json.RawMessage("{")})
	for _, err := range []error{listErr, scopeErr, inputErr} {
		typed, ok := router.AsError(err)
		if !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" {
			t.Errorf("unexpected invalid input error: %v", err)
		}
	}
}

func TestRemoteTransportResponseFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"malformed discovery", "{"},
		{"oversized", strings.Repeat("x", (1<<20)+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client, err := router.NewRemoteClient(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.ListOperations(context.Background(), router.ScopeSystem, "", router.Auth{})
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadGateway {
				t.Fatalf("unexpected discovery error: %v", err)
			}
			if tc.name == "oversized" {
				_, err = client.Execute(context.Background(), router.Request{Operation: "fixture"})
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadGateway {
					t.Fatalf("unexpected dispatch error: %v", err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, listErr := client.ListOperations(ctx, router.ScopeSystem, "", router.Auth{})
			_, callErr := client.Execute(ctx, router.Request{Operation: "fixture"})
			for _, err := range []error{listErr, callErr} {
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadGateway {
					t.Errorf("unexpected cancelled request error: %v", err)
				}
			}
		})
	}
}
