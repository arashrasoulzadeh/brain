package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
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
	run("alpha", bearer, "records.upsert", payload, plugin.ErrGrantDenied)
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
