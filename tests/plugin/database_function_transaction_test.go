package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
)

func TestFunctionTransactionRequiresExplicitSourceAndChildGrants(t *testing.T) {
	db, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	functions, err := plugin.LoadManifest("../../plugins/functions/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := accessRegistry(t, db, functions)
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	earlyPayload := json.RawMessage(`{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"a"}}}]}`)
	earlyAllow := func(string) error { return nil }
	early := func(payload json.RawMessage, allow func(string) error) error {
		_, err := r.InvokeFunctionTransactionContext(context.Background(), "alpha", "operator:root", "writeNotes", payload, allow)
		return err
	}
	if err := early(earlyPayload, nil); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("missing authorization callback: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.InvokeFunctionTransactionContext(ctx, "alpha", "operator:root", "writeNotes", earlyPayload, earlyAllow); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("canceled context admitted: %v", err)
	}
	if _, err := r.InvokeFunctionTransactionContext(context.Background(), "alpha", "operator:", "writeNotes", earlyPayload, earlyAllow); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("empty operator identity admitted: %v", err)
	}
	if err := early(json.RawMessage(`{}`), earlyAllow); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("invalid transaction payload: %v", err)
	}
	if err := early(earlyPayload, earlyAllow); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("missing source installation: %v", err)
	}
	installAccessTestPlugin(t, r, "alpha", functions, &contractWorker{ready: true})
	if err := early(earlyPayload, earlyAllow); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("missing database installation: %v", err)
	}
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
	revoke := false
	revoked := false
	installAccessTestPlugin(t, r, "alpha", db, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls.Add(1)
		if revoke {
			revoked = true
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"approved":true,"operation":"database.records.transaction","table":""}`)}
	}})
	source, _ := functions.Route("functions.invoke")
	parent, _ := db.Route("database.records.transaction")
	insert, _ := db.Route("database.records.insert")
	createAccessRule(t, r, "alpha", "function-source", "operator:root", functions, source, "writeNotes", true)
	createAccessRule(t, r, "alpha", "function-parent", "operator:root", db, parent, "", true)
	createAccessRule(t, r, "alpha", "function-child", "operator:root", db, insert, "items", true)
	payload := json.RawMessage(`{"idempotency_key":"retry","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"a"}}}]}`)
	allow := func(capability string) error {
		if revoked {
			return plugin.ErrGrantDenied
		}
		return nil
	}
	invoke := func(principal string, allow func(string) error) error {
		_, err := r.InvokeFunctionTransactionContext(context.Background(), "alpha", principal, "writeNotes", payload, allow)
		return err
	}
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("disabled function writes admitted: %v", err)
	}
	if err := r.Configure("alpha", db.ID, db.Version, map[string]interface{}{"functionWrites": true}); err != nil {
		t.Fatal(err)
	}
	if err := invoke("public", allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("public function write admitted: %v", err)
	}
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("project-wide grant admitted a function write: %v", err)
	}
	if err := r.GrantResource("alpha", db.ID, db.Version, insert.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if err := invoke("operator:root", func(capability string) error {
		if capability == parent.Capability {
			return plugin.ErrGrantDenied
		}
		return nil
	}); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("function missing parent permission dispatched: %v", err)
	}
	if err := invoke("operator:root", func(capability string) error {
		if capability == insert.Capability {
			return plugin.ErrGrantDenied
		}
		return nil
	}); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("function missing child permission dispatched: %v", err)
	}
	revoke = true
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 1 {
		t.Fatalf("revoked function permission was not rechecked: %v", err)
	}
}
