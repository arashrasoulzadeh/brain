package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"brain/internal/admin"
	"brain/internal/operator"
	"brain/internal/project"
	"brain/internal/router"
)

func projectIdentity(r *http.Request) (project.Project, bool) {
	p, ok := project.FromContext(r.Context())
	return p, ok && p.ID != "" && p.Active
}

// parseRequestJSONObject rejects duplicate fields and trailing JSON documents.
// RawMessage also preserves exact JSON numeric values when binding the
// authoritative project ID into an operator command or plugin invocation.
func parseRequestJSONObject(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errors.New("JSON object required")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid object property")
		}
		if _, repeated := fields[key]; repeated {
			return nil, errors.New("duplicate object property")
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, err
		}
		fields[key] = raw
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return nil, errors.New("malformed JSON object")
	}
	var extra json.RawMessage
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("trailing JSON")
	}
	return fields, nil
}

func checkedRawIdentity(p project.Project, fields map[string]json.RawMessage) bool {
	for _, key := range []string{"project_id", "projectId", "project"} {
		raw, exists := fields[key]
		if !exists {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" || value != p.ID && value != p.Slug {
			return false
		}
	}
	return true
}

// AuthenticatedProjectCommandHandler authenticates before parsing input, so
// unauthenticated callers never inspect command validation or project data.
func AuthenticatedProjectCommandHandler(next http.Handler, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, authorized := operatorActorFromRequest(sessions, r); !authorized {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		ProjectCommandHandler(next).ServeHTTP(w, r)
	})
}

// ProjectCommandHandler binds the command's project ID to host-resolved context
// before an existing operator or functions handler sees request JSON.
func ProjectCommandHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := projectIdentity(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil || len(data) > 1<<20 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		command, err := parseRequestJSONObject(data)
		if err != nil || !checkedRawIdentity(p, command) {
			http.Error(w, "invalid project command", http.StatusBadRequest)
			return
		}
		boundID, _ := json.Marshal(p.ID)
		command["project_id"] = boundID
		bound, err := json.Marshal(command)
		if err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bound))
		r.ContentLength = int64(len(bound))
		next.ServeHTTP(w, r)
	})
}

// ProjectQueryHandler binds the project ID for existing internal service
// adapters without trusting any caller-provided project ID.
func ProjectQueryHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := projectIdentity(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		query := clone.URL.Query()
		query.Set("project_id", p.ID)
		clone.URL.RawQuery = query.Encode()
		next.ServeHTTP(w, clone)
	})
}

func AuthenticatedProjectRoutesHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := projectIdentity(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Operation: "project.routes.list",
			Scope:     router.ScopeProject,
			ProjectID: p.ID,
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

// PluginHTTPHandler is the thin HTTP presentation adapter over router.Router
// for manifest-declared plugin routes under /{project}/{resource...}.
func PluginHTTPHandler(service *admin.LifecycleService, sessions *operator.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := projectIdentity(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, relative, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		queryParams := make(map[string]string)
		for key, values := range r.URL.Query() {
			if len(values) != 1 {
				http.Error(w, "invalid query", http.StatusBadRequest)
				return
			}
			queryParams[key] = values[0]
		}
		var body []byte
		if r.Method != http.MethodGet {
			input, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
			if err != nil || len(input) > 1<<20 {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}
			body = input
		}
		res, err := router.New(service, sessions).Execute(r.Context(), router.Request{
			Scope:       router.ScopeProject,
			ProjectID:   p.ID,
			HTTPMethod:  r.Method,
			HTTPPath:    "/" + relative,
			RawQuery:    r.URL.RawQuery,
			QueryParams: queryParams,
			Input:       body,
			Auth:        routerAuthFromHTTP(r),
			Surface:     "http",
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
