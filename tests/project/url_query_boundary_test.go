package project_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"brain/internal/project"
)

func TestURLNamespaceRejectsMalformedQueryBeforeDispatch(t *testing.T) {
	store := project.NewStore(project.Project{ID: "internal-alpha", Slug: "alpha", Active: true})
	for _, tc := range []struct {
		name, query string
		want        int
	}{
		{"malformed project ID", "project_id=%zz", http.StatusBadRequest},
		{"malformed alias", "projectId=%", http.StatusBadRequest},
		{"malformed project key", "pro%ject=beta", http.StatusBadRequest},
		{"ambiguous separator", "project_id=alpha;project_id=beta", http.StatusBadRequest},
		{"malformed duplicate", "project_id=alpha&project_id=%zz", http.StatusBadRequest},
		{"malformed unrelated parameter", "project_id=alpha&filter=%zz", http.StatusBadRequest},
		{"duplicate project identities", "project=alpha&project=internal-alpha", http.StatusBadRequest},
		{"encoded project alias", "project%5Fid=internal-alpha", http.StatusNoContent},
		{"valid encoded separator", "project_id=alpha&filter=a%3Bb", http.StatusNoContent},
		{"no query", "", http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			handler := project.Resolver{Store: store}.URLMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				p, ok := project.FromContext(r.Context())
				if !ok || p.ID != "internal-alpha" {
					t.Fatalf("unexpected project context: %+v, %v", p, ok)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "/alpha/rooms", nil)
			req.URL.RawQuery = tc.query
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want || called != (tc.want == http.StatusNoContent) {
				t.Fatalf("status = %d, dispatched = %v; want %d", rec.Code, called, tc.want)
			}
		})
	}
}
