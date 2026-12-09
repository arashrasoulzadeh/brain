package router_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"brain/internal/router"
)

func TestRemoteRejectsAmbiguousBaseURL(t *testing.T) {
	for _, base := range []string{
		"https://brain.local?route=elsewhere",
		"https://brain.local?",
		"https://brain.local#fragment",
		"https://brain.local#",
		"https://user:password@brain.local",
	} {
		client, err := router.NewRemoteClient(base, nil)
		if typed, ok := router.AsError(err); client != nil || !ok || typed.Code != "bad_request" || typed.Status != http.StatusBadRequest {
			t.Errorf("ambiguous base URL accepted: %v", err)
		}
	}
}

func TestRemoteRejectsUnknownScope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid scope reached HTTP transport: %s", r.URL.Path)
		_, _ = io.WriteString(w, "[]")
	}))
	defer server.Close()
	client, err := router.NewRemoteClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, listErr := client.ListOperations(ctx, router.Scope("unknown"), "alpha", router.Auth{})
	_, callErr := client.Execute(ctx, router.Request{Scope: router.Scope("unknown"), ProjectID: "alpha", Operation: "fixture"})
	for _, err := range []error{listErr, callErr} {
		if typed, ok := router.AsError(err); !ok || typed.Code != "bad_request" || typed.Status != http.StatusBadRequest {
			t.Errorf("expected invalid scope error, got %v", err)
		}
	}
}

func TestRemoteBasePathAndEmptyDispatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prefix/_system/router/dispatch" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, " \n")
	}))
	defer server.Close()
	client, err := router.NewRemoteClient(server.URL+"/prefix/", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Execute(context.Background(), router.Request{Operation: "fixture"})
	if err != nil || !res.NoContent || len(res.RawJSON) != 0 {
		t.Fatalf("expected empty response, got %+v, %v", res, err)
	}
}
