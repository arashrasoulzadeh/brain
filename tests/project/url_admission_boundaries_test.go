package project_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"brain/internal/project"
)

func TestURLNamespaceAdmissionBoundaries(t *testing.T) {
	store := project.NewStore(
		project.Project{ID: "internal-alpha", Slug: "alpha", Active: true},
		project.Project{ID: "internal-beta", Slug: "beta", Active: false},
	)
	for _, tc := range []struct {
		name, path string
		ids, slugs []string
		query      string
		noStore    bool
		want       int
	}{
		{name: "root", path: "/", want: 404},
		{name: "repeated separator", path: "/alpha//rooms", want: 404},
		{name: "dot segment", path: "/alpha/./rooms", want: 404},
		{name: "encoded dot", path: "/alpha/%2e%2e/rooms", want: 404},
		{name: "encoded slash", path: "/alpha/%2frooms", want: 404},
		{name: "encoded backslash", path: "/alpha/%5crooms", want: 404},
		{name: "double encoding", path: "/alpha/%252frooms", want: 404},
		{name: "namespace only", path: "/alpha", want: 404},
		{name: "empty resource", path: "/alpha/", want: 404},
		{name: "no store", path: "/alpha/rooms", noStore: true, want: 404},
		{name: "unknown namespace", path: "/missing/rooms", want: 404},
		{name: "inactive namespace", path: "/beta/rooms", want: 403},
		{name: "duplicate id headers", path: "/alpha/rooms", ids: []string{"alpha", "internal-alpha"}, want: 400},
		{name: "duplicate slug headers", path: "/alpha/rooms", slugs: []string{"alpha", "alpha"}, want: 400},
		{name: "conflicting id", path: "/alpha/rooms", ids: []string{"internal-beta"}, want: 400},
		{name: "conflicting slug", path: "/alpha/rooms", slugs: []string{"beta"}, want: 400},
		{name: "conflicting query alias", path: "/alpha/rooms", query: "projectId=beta", want: 400},
		{name: "malformed query", path: "/alpha/rooms", query: "project=%zz", want: 400},
		{name: "matching aliases", path: "/alpha/rooms", ids: []string{"internal-alpha"}, slugs: []string{"alpha"}, query: "project=alpha&projectId=internal-alpha", want: 204},
		{name: "system without store", path: "/_system/health", noStore: true, want: 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := project.Resolver{Store: store}
			if tc.noStore {
				resolver.Store = nil
			}
			called := 0
			handler := resolver.URLMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called++
				p, ok := project.FromContext(r.Context())
				if tc.path == "/_system/health" {
					if ok {
						t.Fatal("system route acquired a project context")
					}
				} else if !ok || p.ID != "internal-alpha" || !p.Active {
					t.Fatalf("incorrect resolved identity: %+v, %v", p, ok)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.URL.RawQuery = tc.query
			for _, v := range tc.ids {
				req.Header.Add("X-Project-ID", v)
			}
			for _, v := range tc.slugs {
				req.Header.Add("X-Project-Slug", v)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want || (called == 1) != (tc.want == http.StatusNoContent) {
				t.Fatalf("status=%d dispatches=%d want status=%d", rec.Code, called, tc.want)
			}
		})
	}
}
