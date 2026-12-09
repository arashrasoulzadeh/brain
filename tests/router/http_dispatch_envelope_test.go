package router_test

import (
	"net/http"
	"testing"
)

func TestHTTPRouterDispatchRejectsAmbiguousEnvelope(t *testing.T) {
	h := newParityHarness(t)
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"duplicate confirmation", `{"operation":"project.database.credentials.revoke","confirmed":false,"confirmed":true}`, http.StatusBadRequest},
		{"case variant confirmation", `{"operation":"project.database.credentials.revoke","confirmed":false,"Confirmed":true}`, http.StatusBadRequest},
		{"duplicate operation", `{"operation":"project.database.credentials.revoke","operation":"project.database.credentials.list"}`, http.StatusBadRequest},
		{"duplicate input", `{"operation":"project.database.credentials.list","input":{},"input":{"limit":1}}`, http.StatusBadRequest},
		{"case variant operation", `{"Operation":"project.database.credentials.list"}`, http.StatusBadRequest},
		{"unknown field", `{"operation":"project.database.credentials.list","unknown":true}`, http.StatusBadRequest},
		{"canonical read", `{"operation":"project.database.credentials.list","input":{"limit":1}}`, http.StatusServiceUnavailable},
		{"canonical confirmation", `{"operation":"project.database.credentials.revoke","confirmed":true,"input":{"id":"fixture"}}`, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.doHTTP(t, http.MethodPost, "/alpha/router/dispatch", h.operatorToken, tc.body)
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("dispatch status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}
