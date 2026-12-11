package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"brain/internal/admin"
	"brain/internal/operator"
	"brain/internal/project"
	"brain/internal/router"
)

func AuthenticatedAdminHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sessions == nil {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		actor, ok := operatorActorFromRequest(sessions, r)
		if !ok {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		AdminHandler(service).ServeHTTP(w, r.WithContext(operator.WithActor(r.Context(), actor)))
	})
}

func AuthenticatedProjectsHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || service == nil || sessions == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Operation: "system.projects.list",
			Scope:     router.ScopeSystem,
			Auth:      routerAuthFromHTTP(r),
			Surface:   "http",
		})
		if err != nil {
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}

func AuthenticatedPluginsHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || service == nil || sessions == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		projectID := r.URL.Query().Get("project_id")
		input, _ := json.Marshal(map[string]string{"project_id": projectID})
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Operation: "system.plugins.list",
			Scope:     router.ScopeSystem,
			Input:     input,
			Auth:      routerAuthFromHTTP(r),
			Surface:   "http",
		})
		if err != nil {
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}

func AuthenticatedAuditHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || service == nil || sessions == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Operation: "system.audit.list",
			Scope:     router.ScopeSystem,
			Auth:      routerAuthFromHTTP(r),
			Surface:   "http",
		})
		if err != nil {
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}

func AuthenticatedSystemHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || service == nil || sessions == nil {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Operation: "system.capabilities.list",
			Scope:     router.ScopeSystem,
			Auth:      routerAuthFromHTTP(r),
			Surface:   "http",
		})
		if err != nil {
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}

type adminNamespaceKey struct{}

func adminNamespaceHandler(next http.Handler, system bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminNamespaceKey{}, system)))
	})
}

func isSystemAdminOperation(operation string) bool {
	return router.IsSystemAdminOperation(operation)
}

func requiresAdminConfirmation(operation string) bool {
	return router.RequiresAdminConfirmation(operation)
}

// AdminHandler is the thin HTTP presentation adapter over router.Router for
// POST /_system/admin/actions and POST /{project}/admin/actions.
func AdminHandler(service *admin.LifecycleService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil || r.Method != http.MethodPost {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		actor, ok := operator.ActorFromContext(r.Context())
		if !ok {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
		if err != nil || len(raw) > 64<<10 {
			http.Error(w, "invalid admin command", http.StatusBadRequest)
			return
		}
		var header struct {
			Operation string `json:"operation"`
			ProjectID string `json:"project_id"`
			Confirmed bool   `json:"confirmed"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&header); err != nil {
			http.Error(w, "invalid admin command", http.StatusBadRequest)
			return
		}
		if _, exists := router.LookupBuiltin(header.Operation); !exists {
			if system, scoped := r.Context().Value(adminNamespaceKey{}).(bool); scoped && system != router.IsSystemAdminOperation(header.Operation) {
				http.Error(w, "admin operation belongs to a different namespace", http.StatusForbidden)
				return
			}
			http.Error(w, "unsupported admin operation", http.StatusBadRequest)
			return
		}
		var scope router.Scope
		if system, scoped := r.Context().Value(adminNamespaceKey{}).(bool); scoped {
			if system {
				scope = router.ScopeSystem
			} else {
				scope = router.ScopeProject
			}
		}
		projectID := header.ProjectID
		if p, ok := project.FromContext(r.Context()); ok && p.ID != "" {
			projectID = p.ID
		}
		res, err := router.New(service, service.OperatorStore()).Execute(r.Context(), router.Request{
			Operation: header.Operation,
			Scope:     scope,
			ProjectID: projectID,
			Input:     raw,
			Confirmed: header.Confirmed,
			Auth:      router.Auth{OperatorActor: actor, HasActor: true},
			Surface:   "http",
		})
		if err != nil {
			writeRouterError(w, err)
			return
		}
		writeRouterResponse(w, res)
	})
}
