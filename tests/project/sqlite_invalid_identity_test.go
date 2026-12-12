package project_test

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

func TestSQLiteNamespaceRejectsInvalidPersistedIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CreateWithDetails("alpha", "Alpha", "alpha-public", nil); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`INSERT INTO projects(id,active,name,slug) VALUES (?,?,?,?)`, "bad/id", true, "Invalid", "invalid-public"); err != nil {
		t.Fatal(err)
	}
	if p, err := store.ResolveNamespace("invalid-public"); !errors.Is(err, project.ErrInvalidID) || p.ID != "" || p.Active {
		t.Fatalf("invalid stored identity resolved: %+v, %v", p, err)
	}
	calls := 0
	handler := project.Resolver{Store: store}.URLMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		p, ok := project.FromContext(r.Context())
		if !ok || p.ID != "alpha" {
			t.Fatalf("unexpected bound project: %+v, %v", p, ok)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/invalid-public/rooms", http.StatusNotFound},
		{"/alpha-public/rooms", http.StatusNoContent},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s: status=%d, want %d", tc.path, rec.Code, tc.want)
		}
	}
	if calls != 1 {
		t.Fatalf("handler dispatched %d times, want one", calls)
	}
}
