package database_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"brain/internal/admin"
	"brain/internal/app"
	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/project"
)

func verifyLegacyDatabaseAdminHTTP(t *testing.T, service *admin.LifecycleService, sessions *operator.Store, p project.Project, token, id string, stale bool) {
	t.Helper()
	handler := app.AuthenticatedAdminHandler(service, sessions)
	call := func(operation, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"operation": operation,
			"confirmed": true,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/"+p.Slug+"/admin/actions", bytes.NewReader(raw))
		req = req.WithContext(project.WithProject(req.Context(), p))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	const list = "project.database.credentials.list"
	rec := call(list, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy admin credential inventory status %d: %s", rec.Code, rec.Body.String())
	}
	var inventory struct {
		Credentials []database.ServerCredentialSummary `json:"credentials"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inventory); err != nil || len(inventory.Credentials) != 1 || inventory.Credentials[0].ID != id {
		t.Fatalf("legacy admin inventory differs from router: %v", err)
	}
	for _, invalid := range []string{"", "invalid-session"} {
		if rec := call(list, invalid); rec.Code != http.StatusForbidden {
			t.Fatalf("unauthenticated legacy admin inventory status %d", rec.Code)
		}
	}
	// The empty scope must reach input validation when recent authentication
	// is valid; stale sessions must still fail before mutation.
	want := http.StatusBadRequest
	if stale {
		want = http.StatusForbidden
	}
	rec = call("project.database.credentials.issue", token)
	if rec.Code != want {
		t.Fatalf("legacy admin credential issue status %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
}
