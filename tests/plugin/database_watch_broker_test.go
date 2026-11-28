package plugin_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
)

func TestDatabaseWatchBrokerRequiresReadGrantAndLiveSession(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, storage := accessRegistry(t, m, auth)
	seedVerifiedSession(t, storage, "alpha")
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	installAccessTestPlugin(t, r, "alpha", auth, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"userId":"alpha:alice"}`)}
	}})
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, "alpha", "auth-host", "host", auth, identity, "", true)
	pool, err := sql.Open("postgres", "postgres://127.0.0.1:1/denied?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := database.NewStore(pool, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.BindRelationalStorage(store); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	installAccessTestPlugin(t, r, "alpha", m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls.Add(1)
		var fields map[string]string
		if json.Unmarshal(req.Payload, &fields) != nil || len(fields) != 1 || fields["table"] != "items" {
			t.Fatalf("watch ticket leaked to worker: %s", req.Payload)
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"approved":true,"operation":"` + req.Operation + `","table":"items"}`)}
	}})
	open, _ := m.Route("database.published.user.watch.open")
	poll, _ := m.Route("database.published.user.watch.poll")
	read, _ := m.Route("database.published.user.list")
	createAccessRule(t, r, "alpha", "watch-open", "user:alpha:alice", m, open, "items", true)
	createAccessRule(t, r, "alpha", "watch-poll", "user:alpha:alice", m, poll, "items", true)
	invoke := func(route plugin.Route, token, payload string) error {
		match, found := r.MatchHTTPRoute("alpha", "POST", m.Mount+route.Path)
		if !found {
			t.Fatal("missing watch route")
		}
		_, err := r.InvokeHTTPRoute("alpha", match, []byte(payload), token)
		return err
	}
	list := `{"table":"items"}`
	if err := invoke(open, "valid-session", list); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("disabled watch dispatched: %v", err)
	}
	if err := r.Configure("alpha", m.ID, m.Version, map[string]interface{}{"publishedReads": true, "publishedSubscriptions": true, "observationDelivery": true}); err != nil {
		t.Fatal(err)
	}
	if err := r.GrantResource("alpha", m.ID, m.Version, open.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if err := invoke(open, "valid-session", list); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("watch without list policy dispatched: %v", err)
	}
	revision := createAccessRule(t, r, "alpha", "watch-read", "user:alpha:alice", m, read, "items", true)
	if err := invoke(open, "", list); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("anonymous watch dispatched: %v", err)
	}
	for _, payload := range []string{`{"table":"items","project_id":"beta"}`, `{"table":"items","ticket":"forged"}`} {
		if err := invoke(open, "valid-session", payload); err == nil || calls.Load() != 0 {
			t.Fatalf("unsafe watch payload dispatched: %v", err)
		}
	}
	for _, payload := range []string{`{"table":"items","ticket":"short","after":"short"}`, `{"table":"items","ticket":null,"after":"short"}`, `{"table":"items","ticket":"short","after":"short","actor":"operator:root"}`} {
		if err := invoke(poll, "valid-session", payload); err == nil || calls.Load() != 0 {
			t.Fatalf("malformed watch poll dispatched: %v", err)
		}
	}
	pollPayload := `{"table":"items","ticket":"` + strings.Repeat("a", 32) + `","after":"` + strings.Repeat("b", 32) + `"}`
	if err := invoke(poll, "valid-session", pollPayload); !errors.Is(err, plugin.ErrStoredResourceMissing) || calls.Load() != 1 {
		t.Fatalf("authorized poll did not reach restricted storage: %v", err)
	}
	revokeAccessRule(t, r, "alpha", "watch-read", revision)
	if err := invoke(poll, "valid-session", pollPayload); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 1 {
		t.Fatalf("revoked read dispatched watch: %v", err)
	}
}
