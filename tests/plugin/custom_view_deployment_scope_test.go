package plugin_test

import (
	"errors"
	"testing"

	"brain/internal/plugin"
)

func TestAdminCustomViewSandboxAndBridgeBoundaries(t *testing.T) {
	manifest := plugin.Manifest{
		ID:           "analytics-ui",
		Version:      "1.0.0",
		HostAPI:      1,
		Declarative:  true,
		Capabilities: []string{"analytics.run"},
		Routes: []plugin.Route{
			{Operation: "analytics.run", Capability: "analytics.run", Helper: "sdk.response", Response: &plugin.ResponseSpec{Output: map[string]any{"ok": true}}},
		},
	}

	// Valid isolated custom view.
	validView := plugin.AdminCustomView{
		ID:                  "cohort-view",
		Title:               "Cohort Explorer",
		Origin:              "https://extensions.brain.example",
		Sandbox:             []string{"allow-scripts"},
		AllowedActions:      []string{"analytics.run"},
		RequireConfirmation: true,
	}
	if err := plugin.ValidateAdminCustomView(manifest, validView); err != nil {
		t.Fatalf("expected valid custom view, got %v", err)
	}

	// Reject dangerous sandbox combinations (allow-same-origin, allow-top-navigation).
	for _, badToken := range []string{"allow-same-origin", "allow-top-navigation", "allow-popups"} {
		bad := validView
		bad.Sandbox = []string{"allow-scripts", badToken}
		if err := plugin.ValidateAdminCustomView(manifest, bad); !errors.Is(err, plugin.ErrInvalidManifest) {
			t.Fatalf("expected ErrInvalidManifest for sandbox token %q, got %v", badToken, err)
		}
	}

	// Bridge rejects same-as-host origin, unconfirmed action, undeclared action, and credential/sensitive keys.
	hostOrigin := "https://admin.brain.example"
	msg := plugin.CustomViewBridgeMessage{
		Origin:    validView.Origin,
		ViewID:    validView.ID,
		Operation: "analytics.run",
		Payload:   map[string]any{"window": "7d"},
	}
	if err := plugin.ValidateCustomViewBridgeAction(validView, hostOrigin, msg, false); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("expected ErrActorDenied without operator confirmation, got %v", err)
	}
	if err := plugin.ValidateCustomViewBridgeAction(validView, hostOrigin, msg, true); err != nil {
		t.Fatalf("expected confirmed bridge action to pass, got %v", err)
	}
	sameOriginView := validView
	sameOriginView.Origin = hostOrigin
	sameOriginMsg := msg
	sameOriginMsg.Origin = hostOrigin
	if err := plugin.ValidateCustomViewBridgeAction(sameOriginView, hostOrigin, sameOriginMsg, true); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("expected ErrActorDenied when custom view shares host origin, got %v", err)
	}
	for _, secretKey := range []string{"token", "Authorization", "cookie", "secret", "password"} {
		badMsg := msg
		badMsg.Payload = map[string]any{"nested": map[string]any{secretKey: "leaked"}}
		if err := plugin.ValidateCustomViewBridgeAction(validView, hostOrigin, badMsg, true); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
			t.Fatalf("expected ErrInvalidWorkerRequest for sensitive key %q, got %v", secretKey, err)
		}
	}
}

func TestDeploymentPluginScopeAndCredentialSeparation(t *testing.T) {
	reg := plugin.NewRegistry(1)

	deployManifest := plugin.Manifest{
		ID:              "deploy-helm",
		Version:         "1.0.0",
		HostAPI:         1,
		Scope:           "deployment",
		DeploymentHooks: []string{"preflight", "post-deploy"},
		Declarative:     true,
		Capabilities:    []string{"deploy.verify"},
		Routes: []plugin.Route{
			{Operation: "deploy.verify", Function: "verify", Capability: "deploy.verify", Helper: "sdk.response", Response: &plugin.ResponseSpec{Output: map[string]any{"ok": true}}},
		},
	}
	if err := reg.Register(deployManifest); err != nil {
		t.Fatalf("register deployment plugin: %v", err)
	}

	// Deployment-scoped plugins can NEVER be installed into a project runtime.
	if err := reg.Install("proj-a", "deploy-helm", "1.0.0"); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("expected ErrGrantDenied installing deployment plugin into project, got %v", err)
	}

	// Project-scoped plugins cannot declare deployment hooks.
	badProject := deployManifest
	badProject.ID = "bad-proj"
	badProject.Scope = "project"
	if err := reg.Register(badProject); !errors.Is(err, plugin.ErrInvalidManifest) {
		t.Fatalf("expected ErrInvalidManifest for project plugin with deployment_hooks, got %v", err)
	}

	// Deployment plugins cannot claim project data capabilities.
	badCap := deployManifest
	badCap.ID = "bad-deploy-cap"
	badCap.Capabilities = []string{"database.records.list"}
	badCap.Routes = []plugin.Route{{Operation: "deploy.verify", Function: "verify", Capability: "database.records.list", Helper: "sdk.response", Response: &plugin.ResponseSpec{Output: map[string]any{"ok": true}}}}
	if err := reg.Register(badCap); !errors.Is(err, plugin.ErrInvalidManifest) {
		t.Fatalf("expected ErrInvalidManifest for deployment plugin claiming database.* capability, got %v", err)
	}

	// AuthorizeDeploymentHook enforces approved stages and blocks host secrets/Docker sockets.
	if err := plugin.AuthorizeDeploymentHook(deployManifest, "preflight", map[string]string{"DEPLOY_TARGET": "staging"}); err != nil {
		t.Fatalf("expected authorized deployment hook, got %v", err)
	}
	if err := plugin.AuthorizeDeploymentHook(deployManifest, "build", map[string]string{"DEPLOY_TARGET": "staging"}); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("expected ErrGrantDenied for undeclared stage, got %v", err)
	}
	for _, env := range []map[string]string{
		{"DOCKER_HOST": "tcp://127.0.0.1:2375"},
		{"GITHUB_TOKEN": "ghp_secret"},
		{"BRAIN_DATABASE_MIGRATION_DSN": "postgres://..."},
		{"MOUNT": "/var/run/docker.sock"},
	} {
		if err := plugin.AuthorizeDeploymentHook(deployManifest, "preflight", env); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("expected ErrActorDenied for forbidden deployment env %v, got %v", env, err)
		}
	}
}
