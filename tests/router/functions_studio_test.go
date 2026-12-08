package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/admin"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
	"brain/internal/router"
)

func TestRouterFunctionsStudioLifecycleAndIsolation(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(cwd, "..", "..", "plugins", "functions", "plugin.yaml")
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})

	projects := project.NewStore()
	if err := projects.CreateWithDetails("alpha", "Alpha", "alpha", nil); err != nil {
		t.Fatal(err)
	}
	if err := projects.CreateWithDetails("beta", "Beta", "beta", nil); err != nil {
		t.Fatal(err)
	}
	registry := plugin.NewRegistry(1)
	registry.BindProjectResolver(func(id string) (plugin.ProjectSnapshot, error) {
		p, err := projects.Resolve(id)
		if err != nil {
			return plugin.ProjectSnapshot{}, plugin.ErrProjectInvalid
		}
		return plugin.ProjectSnapshot{ID: p.ID, Active: p.Active}, nil
	})
	manifest, err := plugin.LoadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(manifest); err != nil {
		t.Fatal(err)
	}
	if err := registry.SetReadiness(manifest.ID, manifest.Version, true); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"alpha", "beta"} {
		if err := registry.Install(pid, manifest.ID, manifest.Version); err != nil {
			t.Fatal(err)
		}
		for _, capName := range manifest.Capabilities {
			if err := registry.Grant(pid, manifest.ID, manifest.Version, capName); err != nil {
				t.Fatal(err)
			}
		}
		if err := registry.Enable(pid, manifest.ID, manifest.Version); err != nil {
			t.Fatal(err)
		}
	}

	sessions := &operator.Store{}
	if _, err := sessions.Bootstrap("op", "fixture-secret", shaDigest); err != nil {
		t.Fatal(err)
	}
	token, err := sessions.AuthenticateSession("op", "fixture-secret", shaDigest, func() string { return "studio-op-token-1" })
	if err != nil {
		t.Fatal(err)
	}

	service := admin.NewLifecycleServiceWithProjects(sessions, registry, projects)
	r := router.New(service, sessions)
	ctx := context.Background()
	opAuth := router.Auth{OperatorToken: token}

	call := func(pid, op string, payload any, confirmed bool) (router.Response, error) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return r.Execute(ctx, router.Request{
			Scope:     router.ScopeProject,
			ProjectID: pid,
			Operation: op,
			Input:     raw,
			Auth:      opAuth,
			Confirmed: confirmed,
		})
	}

	const v1 = "export const config = { method: 'POST' }; export default (input) => ({ v: 1, input })"
	const v2 = "export const config = { method: 'GET' }; export default () => ({ v: 2 })"

	// Create, test, run, get, update, publish v1 & v2.
	if _, err := call("alpha", "project.functions.create", map[string]any{"name": "hello", "source": v1, "function_version": 1}, false); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := call("alpha", "project.functions.test", map[string]any{"name": "hello", "source": v1}, false); err != nil {
		t.Fatalf("test: %v", err)
	}
	runResp, err := call("alpha", "project.functions.run", map[string]any{"name": "hello", "source": v1, "input": map[string]any{"n": 7}}, false)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	runData := runResp.Data.(map[string]any)
	if runData["valid"] != true || runData["request_id"] == "" {
		t.Fatalf("unexpected run response: %+v", runData)
	}
	if _, err := call("alpha", "project.functions.publish", map[string]any{"name": "hello"}, false); err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := call("alpha", "project.functions.update", map[string]any{"name": "hello", "source": v2, "function_version": 2}, false); err != nil {
		t.Fatalf("update v2: %v", err)
	}
	if _, err := call("alpha", "project.functions.publish", map[string]any{"name": "hello"}, false); err != nil {
		t.Fatalf("publish v2: %v", err)
	}

	// Cross-project isolation: beta must NOT see alpha's function.
	if _, err := call("beta", "project.functions.get", map[string]any{"name": "hello"}, false); err == nil {
		t.Fatalf("expected cross-project get to fail")
	}

	// Rollback requires explicit confirmation.
	if _, err := call("alpha", "project.functions.rollback", map[string]any{"name": "hello", "function_version": 1}, false); err == nil {
		t.Fatalf("expected rollback without confirmation to fail")
	}
	rbResp, err := call("alpha", "project.functions.rollback", map[string]any{"name": "hello", "function_version": 1, "confirmed": true}, true)
	if err != nil {
		t.Fatalf("confirmed rollback: %v", err)
	}
	if rbData := rbResp.Data.(map[string]any); rbData["version"] != 1 || rbData["method"] != "POST" {
		t.Fatalf("unexpected rollback response: %+v", rbData)
	}

	// Delete fails closed while public, and requires confirmation.
	if _, err := call("alpha", "project.functions.delete", map[string]any{"name": "hello"}, false); err == nil {
		t.Fatalf("expected unconfirmed delete to fail")
	}
	if _, err := call("alpha", "project.functions.delete", map[string]any{"name": "hello", "confirmed": true}, true); err == nil {
		t.Fatalf("expected delete while public to fail closed")
	} else if rErr, ok := err.(*router.Error); !ok || rErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 conflict for public delete, got %v", err)
	}

	// Disable public visibility, then delete succeeds.
	if _, err := call("alpha", "project.functions.permissions", map[string]any{"name": "hello", "permissions": []string{}, "public": false}, false); err != nil {
		t.Fatalf("disable public: %v", err)
	}
	if _, err := call("alpha", "project.functions.delete", map[string]any{"name": "hello", "confirmed": true}, true); err != nil {
		t.Fatalf("delete private: %v", err)
	}
}
