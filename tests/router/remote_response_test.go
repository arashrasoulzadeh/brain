package router_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brain/internal/router"
)

func TestRemoteOperationsResponseBoundary(t *testing.T) {
	const limit = 1 << 20
	for _, tc := range []struct {
		name      string
		body      string
		wantError bool
	}{
		{"exact limit", "[]" + strings.Repeat(" ", limit-2), false},
		{"oversized valid prefix", "[]" + strings.Repeat(" ", limit-2) + "x", true},
		{"oversized whitespace", "[]" + strings.Repeat(" ", limit-1), true},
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
			ops, err := client.ListOperations(context.Background(), router.ScopeSystem, "", router.Auth{})
			if tc.wantError {
				typed, ok := router.AsError(err)
				if !ok || typed.Status != http.StatusBadGateway || typed.Code != "bad_gateway" || ops != nil {
					t.Fatalf("expected bounded response rejection, got %v, %v", ops, err)
				}
			} else if err != nil || ops == nil || len(ops) != 0 {
				t.Fatalf("expected empty operation list, got %v, %v", ops, err)
			}
		})
	}
}

func TestRemoteErrorEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name                string
		status              int
		body, code, message string
	}{
		{"structured", 403, `{"code":"denied","message":"not allowed"}`, "denied", "not allowed"},
		{"missing code", 401, `{"message":"sign in"}`, "unauthorized", "sign in"},
		{"plain text", 502, " upstream unavailable \n", "bad_gateway", "upstream unavailable"},
		{"empty", 404, " \n", "not_found", "Not Found"},
		{"unknown status", 599, "", "http_599", "HTTP 599"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client, err := router.NewRemoteClient(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, listErr := client.ListOperations(context.Background(), router.ScopeSystem, "", router.Auth{})
			_, callErr := client.Execute(context.Background(), router.Request{Operation: "fixture"})
			for _, err := range []error{listErr, callErr} {
				typed, ok := router.AsError(err)
				if !ok || typed.Status != tc.status || typed.Code != tc.code || typed.Message != tc.message {
					t.Fatalf("unexpected remote error: %#v", err)
				}
			}
		})
	}
}
