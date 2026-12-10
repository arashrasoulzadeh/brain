package router_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"brain/internal/router"
)

func TestRemoteDualCredentialTransport(t *testing.T) {
	auth := router.Auth{OperatorToken: "operator-fixture", UserToken: "user-fixture"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer operator-fixture" || r.Header.Get("X-Brain-User-Token") != "user-fixture" {
			t.Error("operator and user credentials were not transported separately")
		}
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, `[]`)
		case http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer server.Close()
	client, err := router.NewRemoteClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListOperations(context.Background(), router.ScopeProject, "alpha", auth); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Execute(context.Background(), router.Request{Scope: router.ScopeProject, ProjectID: "alpha", Operation: "fixture", Auth: auth}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteDualCredentialRedirectBoundary(t *testing.T) {
	var foreignRequests atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignRequests.Add(1)
		_, _ = io.WriteString(w, `[]`)
	}))
	defer foreign.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client, err := router.NewRemoteClient(source.URL, source.Client())
	if err != nil {
		t.Fatal(err)
	}
	for _, auth := range []router.Auth{
		{OperatorToken: "operator-fixture", UserToken: "user-fixture"},
		{OperatorToken: "operator-fixture"},
		{UserToken: "user-fixture"},
	} {
		_, listErr := client.ListOperations(context.Background(), router.ScopeProject, "alpha", auth)
		_, callErr := client.Execute(context.Background(), router.Request{Scope: router.ScopeProject, ProjectID: "alpha", Operation: "fixture", Auth: auth})
		for _, err := range []error{listErr, callErr} {
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadGateway {
				t.Errorf("cross-origin redirect was not rejected: %v", err)
			}
		}
	}
	if foreignRequests.Load() != 0 {
		t.Fatal("credential-bearing redirect reached another origin")
	}
}

func TestRemoteDualCredentialSameOriginRedirect(t *testing.T) {
	var redirected atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/canonical" {
			http.Redirect(w, r, "/canonical", http.StatusTemporaryRedirect)
			return
		}
		redirected.Add(1)
		if r.Header.Get("Authorization") != "Bearer operator-fixture" || r.Header.Get("X-Brain-User-Token") != "user-fixture" {
			t.Error("same-origin redirect lost credentials")
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	defer server.Close()
	transport := server.Client()
	var policyCalls atomic.Int32
	transport.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		policyCalls.Add(1)
		return nil
	}
	client, err := router.NewRemoteClient(server.URL, transport)
	if err != nil {
		t.Fatal(err)
	}
	auth := router.Auth{OperatorToken: "operator-fixture", UserToken: "user-fixture"}
	if _, err := client.ListOperations(context.Background(), router.ScopeProject, "alpha", auth); err != nil {
		t.Fatal(err)
	}
	if redirected.Load() != 1 || policyCalls.Load() != 1 {
		t.Fatal("same-origin redirect did not honor caller policy")
	}
	transport.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return errors.New("fixture denied redirect") }
	if _, err := client.ListOperations(context.Background(), router.ScopeProject, "alpha", auth); err == nil || redirected.Load() != 1 {
		t.Fatal("caller redirect denial was ignored")
	}
}

func TestRemoteCredentialRedirectLimit(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := router.NewRemoteClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ListOperations(context.Background(), router.ScopeProject, "alpha", router.Auth{UserToken: "user-fixture"})
	if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadGateway || requests.Load() != 10 {
		t.Fatalf("default redirect limit not preserved: requests=%d error=%v", requests.Load(), err)
	}
}
