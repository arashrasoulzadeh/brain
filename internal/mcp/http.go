package mcp

import (
	"io"
	"net/http"
	"strings"

	"brain/internal/project"
	"brain/internal/router"
)

// HTTPHandler serves Streamable HTTP MCP (POST /_system/mcp or POST /{project}/mcp)
// over the exact same JSON-RPC 2.0 handler and router.Dispatcher as stdio MCP.
func (s *Server) HTTPHandler(scope router.Scope) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		projectID := ""
		if scope == router.ScopeProject {
			p, ok := project.FromContext(r.Context())
			if !ok || p.ID == "" || !p.Active {
				http.NotFound(w, r)
				return
			}
			projectID = p.ID
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxStdioLineBytes+1))
		if err != nil || len(raw) > maxStdioLineBytes {
			http.Error(w, "invalid MCP request body", http.StatusBadRequest)
			return
		}
		var auth router.Auth
		if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && bearer != "" {
			// Operator sessions and user sessions live in completely separate stores,
			// so passing the bearer token to the router's typed auth check never
			// conflates operator and end-user identities.
			auth.OperatorToken = bearer
			auth.UserToken = bearer
		}
		if userTok := strings.TrimSpace(r.Header.Get("X-Brain-User-Token")); userTok != "" {
			auth.UserToken = userTok
		}

		out, hasReply := s.HandleJSONRPC(r.Context(), raw, scope, projectID, auth)
		if !hasReply {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
	})
}
