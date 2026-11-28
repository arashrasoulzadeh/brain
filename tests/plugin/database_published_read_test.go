package plugin_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
)

func TestPublishedDatabaseReadBrokerGate(t *testing.T) {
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
	revokeSession := false
	installAccessTestPlugin(t, r, "alpha", m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls.Add(1)
		if revokeSession {
			// Simulate external durable session expiry during worker execution.
			digest := sha256.Sum256([]byte("valid-session"))
			if err := storage.PutState("alpha", "auth.sessions", hex.EncodeToString(digest[:]), map[string]interface{}{"projectId": "alpha", "username": "alice", "expiresAt": int64(1)}); err != nil {
				t.Error(err)
			}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"approved":true,"operation":"` + req.Operation + `","table":"items"}`)}
	}})
	publicRoute, _ := m.Route("database.published.public.list")
	userRoute, _ := m.Route("database.published.user.list")
	createAccessRule(t, r, "alpha", "public-read", "public", m, publicRoute, "*", true)
	createAccessRule(t, r, "alpha", "user-read", "user:alpha:alice", m, userRoute, "items", true)
	invoke := func(path, token, payload string) error {
		match, found := r.MatchHTTPRoute("alpha", "POST", path)
		if !found {
			t.Fatalf("missing route %s", path)
		}
		_, err := r.InvokeHTTPRoute("alpha", match, []byte(payload), token)
		return err
	}
	const publicPath = "/database/published/public/list"
	const userPath = "/database/published/user/list"
	const list = `{"table":"items"}`
	if err := invoke(publicPath, "", list); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("disabled exposure dispatched: %v", err)
	}
	if err := r.Configure("alpha", m.ID, m.Version, map[string]interface{}{"publishedReads": true}); err != nil {
		t.Fatal(err)
	}
	if err := invoke(publicPath, "", list); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("project-wide grant admitted publication: %v", err)
	}
	if err := r.GrantResource("alpha", m.ID, m.Version, publicRoute.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if err := invoke(publicPath, "", `{"table":"private_items"}`); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("ungranted table dispatched: %v", err)
	}
	if err := invoke(publicPath, "", `{"table":"items","fields":{"name":"bad"}}`); !errors.Is(err, plugin.ErrInvalidWorkerRequest) || calls.Load() != 0 {
		t.Fatalf("write intent reached read worker: %v", err)
	}
	direct := plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: m.ID, Version: m.Version, Operation: publicRoute.Operation, Payload: []byte(list)}
	if _, err := r.InvokeAsPublic(direct); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("unmatched route admitted: %v", err)
	}
	// Valid authorization reaches the worker, then fails closed on the
	// deliberately unavailable PostgreSQL connection.
	if err := invoke(publicPath, "", list); !errors.Is(err, plugin.ErrStoredResourceMissing) || calls.Load() != 1 {
		t.Fatalf("authorized read did not reach restricted storage: %v", err)
	}
	writeRoute, _ := m.Route("database.published.user.insert")
	createAccessRule(t, r, "alpha", "user-write", "user:alpha:alice", m, writeRoute, "items", true)
	const writePath = "/database/published/user/insert"
	const write = `{"table":"items","fields":{"name":"Alice"},"idempotency_key":"retry"}`
	if err := invoke(writePath, "valid-session", write); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 1 {
		t.Fatalf("disabled write dispatched: %v", err)
	}
	if err := r.Configure("alpha", m.ID, m.Version, map[string]interface{}{"publishedReads": true, "publishedWrites": true}); err != nil {
		t.Fatal(err)
	}
	if err := invoke(writePath, "valid-session", write); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 1 {
		t.Fatalf("write inherited project-wide grant: %v", err)
	}
	if err := r.GrantResource("alpha", m.ID, m.Version, writeRoute.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if err := invoke(writePath, "", write); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 1 {
		t.Fatalf("anonymous mutation dispatched: %v", err)
	}
	if err := invoke(writePath, "valid-session", write); !errors.Is(err, plugin.ErrStoredResourceMissing) || calls.Load() != 2 {
		t.Fatalf("authorized write did not reach restricted storage: %v", err)
	}
	revokeSession = true
	if err := invoke(userPath, "valid-session", list); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 3 {
		t.Fatalf("expired session passed commit checks: %v", err)
	}
}
