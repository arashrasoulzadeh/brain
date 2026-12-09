package router_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"brain/internal/router"
)

func TestRemoteDispatchJSONResponse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		wantError bool
	}{
		{"lossless JSON", ` {"count":9007199254740993} `, false},
		{"array", `[1,2]`, false},
		{"null", `null`, false},
		{"malformed", `{"count":`, true},
		{"trailing value", `{} []`, true},
		{"HTML proxy response", `<html>unavailable</html>`, true},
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
			res, err := client.Execute(context.Background(), router.Request{Operation: "fixture"})
			if tc.wantError {
				typed, ok := router.AsError(err)
				if !ok || typed.Status != http.StatusBadGateway || typed.Code != "bad_gateway" || len(res.RawJSON) != 0 {
					t.Fatalf("expected invalid response rejection, got %+v, %v", res, err)
				}
			} else if err != nil || res.NoContent || string(res.RawJSON) != tc.body {
				t.Fatalf("expected lossless response, got %+v, %v", res, err)
			}
		})
	}
}

func TestRemoteMalformedEndpoint(t *testing.T) {
	// BaseURL is exported, so callers can construct an invalid client directly.
	client := &router.RemoteClient{BaseURL: "%", HTTP: http.DefaultClient}
	_, listErr := client.ListOperations(context.Background(), router.ScopeSystem, "", router.Auth{})
	_, callErr := client.Execute(context.Background(), router.Request{Operation: "fixture"})
	for _, err := range []error{listErr, callErr} {
		if err == nil {
			t.Error("invalid endpoint did not return an error")
		}
	}
}
