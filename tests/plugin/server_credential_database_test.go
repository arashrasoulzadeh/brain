package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"brain/internal/plugin"
)

func TestServerCredentialHostAdmissionRequiresIndependentPolicy(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := accessRegistry(t, m)
	var dispatched atomic.Int32
	installAccessTestPlugin(t, r, "alpha", m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		dispatched.Add(1)
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true}
	}})
	if err := r.BindRelationalStorage(nil); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bearer := strings.Repeat("a", 32) + "." + strings.Repeat("b", 64)
	payload := json.RawMessage(`{"table":"items","columns":["name"]}`)
	run := func(project, token, kind string, body json.RawMessage, want error) {
		t.Helper()
		result, err := r.ExecuteServerCredentialCommand(ctx, project, token, kind, body)
		if !errors.Is(err, want) || result != nil || dispatched.Load() != 0 {
			t.Fatalf("host admission: err=%v want=%v, dispatched=%d", err, want, dispatched.Load())
		}
	}
	run("alpha", "", "records.list", payload, plugin.ErrActorDenied)
	run("alpha", bearer, "tables.list", payload, plugin.ErrGrantDenied)
	run("alpha", bearer, "records.upsert", json.RawMessage(`{"table":"items","id":"00000000-0000-4000-8000-000000000001","version":"0","fields":{"name":"x"},"idempotency_key":"up-1"}`), plugin.ErrGrantDenied)
	run("alpha", bearer, "records.list", json.RawMessage(`{"table":"items","projectId":"alpha"}`), plugin.ErrInvalidWorkerRequest)
	run("alpha", bearer, "records.list", payload, plugin.ErrGrantDenied)
	route, _ := m.Route("database.records.list")
	if err := r.GrantResource("alpha", m.ID, m.Version, route.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	run("alpha", bearer, "records.list", payload, plugin.ErrActorDenied)
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	run("alpha", bearer, "records.list", payload, plugin.ErrActorDenied)
	revision := createAccessRule(t, r, "alpha", "credential-host", "host", m, route, "items", true)
	run("alpha", bearer, "records.list", payload, plugin.ErrActorDenied)
	if err := r.Configure("alpha", m.ID, m.Version, map[string]any{"publishedReads": true}); err != nil {
		t.Fatal(err)
	}
	run("alpha", bearer, "records.list", payload, plugin.ErrStoredResourceMissing)
	run("alpha", bearer, "records.list", json.RawMessage(`{"table":"other"}`), plugin.ErrGrantDenied)
	run("beta", bearer, "records.list", payload, plugin.ErrGrantDenied)
	revokeAccessRule(t, r, "alpha", "credential-host", revision)
	run("alpha", bearer, "records.list", payload, plugin.ErrActorDenied)
}

func TestServerCredentialHostRejectsStaleDurablePolicy(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "shared.sqlite")
	first, _ := accessRegistryAtPath(t, path, m)
	installAccessTestPlugin(t, first, "alpha", m, &contractWorker{ready: true})
	installAccessTestPlugin(t, first, "alpha", accessManifest(t), &contractWorker{ready: true})
	route, _ := m.Route("database.records.list")
	if err := first.GrantResource("alpha", m.ID, m.Version, route.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	createAccessRule(t, first, "alpha", "shared-host", "host", m, route, "items", true)
	if err := first.Configure("alpha", m.ID, m.Version, map[string]any{"publishedReads": true}); err != nil {
		t.Fatal(err)
	}
	bearer := strings.Repeat("a", 32) + "." + strings.Repeat("b", 64)
	payload := json.RawMessage(`{"table":"items","columns":["name"]}`)
	run := func(want error) {
		t.Helper()
		result, err := first.ExecuteServerCredentialCommand(context.Background(), "alpha", bearer, "records.list", payload)
		if !errors.Is(err, want) || result != nil {
			t.Fatalf("durable admission: %v, want %v", err, want)
		}
	}
	run(plugin.ErrStoredResourceMissing)
	second, _ := accessRegistryAtPath(t, path, m)
	if err := second.Configure("alpha", m.ID, m.Version, map[string]any{"publishedReads": false}); err != nil {
		t.Fatal(err)
	}
	// First still has an enabled local snapshot, but the durable gate wins.
	run(plugin.ErrActorDenied)
	// A different lifecycle change from the stale host must not overwrite
	// the newer gate. Retrying a full snapshot is equally unsafe.
	if err := first.Configure("alpha", m.ID, m.Version, map[string]any{"publishedReads": true}); !errors.Is(err, plugin.ErrLifecycleStorage) {
		t.Fatalf("stale lifecycle write: %v", err)
	}
	if err := first.FlushLifecycleState(); !errors.Is(err, plugin.ErrLifecycleStorage) {
		t.Fatalf("stale lifecycle flush: %v", err)
	}
	third, _ := accessRegistryAtPath(t, path, m)
	result, err := third.ExecuteServerCredentialCommand(context.Background(), "alpha", bearer, "records.list", payload)
	if !errors.Is(err, plugin.ErrActorDenied) || result != nil {
		t.Fatalf("revoked gate was overwritten: %v", err)
	}
}
