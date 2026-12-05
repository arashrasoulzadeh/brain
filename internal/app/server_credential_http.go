package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

// ServerCredentialHandler exposes a dedicated host-only HTTP boundary for
// backend services authenticating with a project-scoped database server
// credential. No plugin worker is started, no bearer is logged or echoed, and
// project identity is selected exclusively by the host route context.
func ServerCredentialHandler(registry *plugin.Registry, pgStore *database.Store, usePostgresPolicy bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		p, ok := project.FromContext(r.Context())
		if !ok || !p.Active {
			http.Error(w, "project boundary denied", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		prefix := "/" + p.ID + "/_server/database/"
		slugPrefix := "/" + p.Slug + "/_server/database/"
		var kind string
		switch {
		case strings.HasPrefix(r.URL.Path, prefix):
			kind = strings.TrimPrefix(r.URL.Path, prefix)
		case p.Slug != "" && strings.HasPrefix(r.URL.Path, slugPrefix):
			kind = strings.TrimPrefix(r.URL.Path, slugPrefix)
		default:
			http.Error(w, "project boundary denied", http.StatusForbidden)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 {
			http.Error(w, "server credential required", http.StatusUnauthorized)
			return
		}
		scheme, bearer, hasBearer := strings.Cut(r.Header.Get("Authorization"), " ")
		if !hasBearer || !strings.EqualFold(scheme, "Bearer") || len(bearer) != 97 {
			http.Error(w, "server credential required", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 256*1024+1))
		if err != nil || len(body) > 256*1024 {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || fields == nil || fields["projectId"] != nil || fields["project_id"] != nil {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		var result json.RawMessage
		if usePostgresPolicy {
			result, err = registry.ExecutePostgresServerCredentialCommand(r.Context(), pgStore, p.ID, bearer, kind, body)
		} else {
			result, err = registry.ExecuteServerCredentialCommand(r.Context(), p.ID, bearer, kind, body)
		}
		if err != nil {
			switch {
			case errors.Is(err, plugin.ErrInvalidWorkerRequest):
				http.Error(w, "bad request", http.StatusBadRequest)
			case errors.Is(err, plugin.ErrModelConflict):
				http.Error(w, "conflict", http.StatusConflict)
			case errors.Is(err, plugin.ErrStoredResourceMissing):
				http.Error(w, "not found", http.StatusNotFound)
			default:
				http.Error(w, "forbidden", http.StatusForbidden)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(result)
	})
}
