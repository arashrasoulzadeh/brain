package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"brain/internal/operator"
	"brain/internal/project"
	"brain/internal/router"
)

func routerAuthFromHTTP(r *http.Request) router.Auth {
	var auth router.Auth
	if actor, ok := operator.ActorFromContext(r.Context()); ok && actor.ID != "" {
		auth.OperatorActor = actor
		auth.HasActor = true
	}
	if bearer, ok := operatorBearerToken(r); ok {
		auth.OperatorToken = bearer
		auth.UserToken = bearer
	}
	if userTok := strings.TrimSpace(r.Header.Get("X-Brain-User-Token")); userTok != "" {
		auth.UserToken = userTok
	}
	return auth
}

func writeRouterError(w http.ResponseWriter, err error) {
	if rErr, ok := router.AsError(err); ok {
		http.Error(w, rErr.Message, rErr.Status)
		return
	}
	http.Error(w, err.Error(), http.StatusForbidden)
}

func writeRouterResponse(w http.ResponseWriter, res router.Response) {
	if res.NoStore {
		w.Header().Set("Cache-Control", "no-store")
	}
	if res.NoContent {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	raw, err := res.MarshalJSONBytes()
	if err != nil {
		http.Error(w, "invalid response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if len(raw) == 0 {
		_, _ = w.Write([]byte("{}"))
		return
	}
	_, _ = w.Write(raw)
}

// RouterOperationsHandler exposes canonical router operation discovery over HTTP
// for both system (/_system/router/operations) and project (/{project}/router/operations)
// scopes, powering remote CLI and remote MCP clients.
func RouterOperationsHandler(rt *router.Router, scope router.Scope) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || rt == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		projectID := ""
		if scope == router.ScopeProject {
			p, ok := projectIdentity(r)
			if !ok {
				http.NotFound(w, r)
				return
			}
			projectID = p.ID
		}
		ops, err := rt.ListOperations(r.Context(), scope, projectID, routerAuthFromHTTP(r))
		if err != nil {
			writeRouterError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ops)
	})
}

// RouterDispatchHandler executes one canonical operation over HTTP for remote
// CLI and MCP clients using the exact same auth, project, and confirmation rules.
func RouterDispatchHandler(rt *router.Router, scope router.Scope) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || rt == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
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
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil || len(raw) > 1<<20 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		fields, err := router.ParseJSONObject(raw)
		if err != nil {
			http.Error(w, "invalid router dispatch request", http.StatusBadRequest)
			return
		}
		// Use the canonical wire names only. encoding/json otherwise accepts
		// case-insensitive aliases and silently overwrites duplicate fields.
		for key := range fields {
			switch key {
			case "operation", "input", "confirmed":
			default:
				http.Error(w, "invalid router dispatch request", http.StatusBadRequest)
				return
			}
		}
		var payload struct {
			Operation string          `json:"operation"`
			Input     json.RawMessage `json:"input"`
			Confirmed bool            `json:"confirmed"`
		}
		if json.Unmarshal(raw, &payload) != nil || strings.TrimSpace(payload.Operation) == "" {
			http.Error(w, "invalid router dispatch request", http.StatusBadRequest)
			return
		}
		surface := strings.TrimSpace(r.Header.Get("X-Brain-Surface"))
		if surface == "" {
			surface = "http"
		}
		res, err := rt.Execute(r.Context(), router.Request{
			Operation: payload.Operation,
			Scope:     scope,
			ProjectID: projectID,
			Input:     payload.Input,
			Confirmed: payload.Confirmed,
			Auth:      routerAuthFromHTTP(r),
			Surface:   surface,
		})
		if err != nil {
			if res.NoStore {
				w.Header().Set("Cache-Control", "no-store")
			}
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}
