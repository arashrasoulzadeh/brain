package app_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brain/internal/app"
	"brain/internal/plugin"
	"brain/internal/project"
)

func TestServerCredentialHTTPBoundaryRejectsMalformedAndLeaksNoSecrets(t *testing.T) {
	r := plugin.NewRegistry(1)
	h := app.ServerCredentialHandler(r, nil, false)

	call := func(method, path, bearer, body string, active bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if active {
			req = req.WithContext(project.WithProject(req.Context(), project.Project{ID: "alpha", Slug: "alpha", Active: true}))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Missing project context -> 403.
	if rec := call(http.MethodPost, "/alpha/_server/database/records.list", strings.Repeat("a", 97), `{"table":"items"}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without project context, got %d", rec.Code)
	}
	// Missing bearer -> 401 with Cache-Control: no-store.
	rec := call(http.MethodPost, "/alpha/_server/database/records.list", "", `{"table":"items"}`, true)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected 401 + no-store without bearer, got %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	// Non-POST rejected -> 405.
	if rec := call(http.MethodGet, "/alpha/_server/database/records.list", strings.Repeat("a", 97), "", true); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET, got %d", rec.Code)
	}
	// Payload carrying projectId rejected -> 400 and never echoes bearer.
	secretBearer := "brain_sc_" + strings.Repeat("x", 88)
	rec = call(http.MethodPost, "/alpha/_server/database/records.list", secretBearer, `{"projectId":"beta","table":"items"}`, true)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), secretBearer) {
		t.Fatalf("expected 400 without secret echo, got %d %q", rec.Code, rec.Body.String())
	}
}
