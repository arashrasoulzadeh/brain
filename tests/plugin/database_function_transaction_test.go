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
	if err := early(json.RawMessage(`{"idempotency_key":"invalid key","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"a"}}}]}`), earlyAllow); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("invalid retry key did not map to a conflict: %v", err)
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
	var workerReply *plugin.WorkerResponse
	var afterWorker func()
	installAccessTestPlugin(t, r, "alpha", db, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls.Add(1)
		if workerReply != nil {
			return *workerReply
		}
		if revoke {
			revoked = true
		}
		if afterWorker != nil {
			afterWorker()
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"approved":true,"operation":"database.records.transaction","table":""}`)}
	}})
	source, _ := functions.Route("functions.invoke")
	parent, _ := db.Route("database.records.transaction")
	insert, _ := db.Route("database.records.insert")
	createAccessRule(t, r, "alpha", "function-parent", "operator:root", db, parent, "", true)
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
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("missing source actor policy dispatched: %v", err)
	}
	sourceRevision := createAccessRule(t, r, "alpha", "function-source", "operator:root", functions, source, "writeNotes", true)
	if err := invoke("public", allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("public function write admitted: %v", err)
	}
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("project-wide grant admitted a function write: %v", err)
	}
	if err := r.GrantResource("alpha", db.ID, db.Version, insert.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("missing child actor policy dispatched: %v", err)
	}
	childRevision := createAccessRule(t, r, "alpha", "function-child", "operator:root", db, insert, "items", true)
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
	// The first child being authorized must not authorize a different table.
	multi := json.RawMessage(`{"idempotency_key":"multi","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"first"}}},{"operation":"records.insert","payload":{"table":"other_items","fields":{"name":"second"}}}]}`)
	if err := early(multi, allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("transaction with ungranted second table dispatched: %v", err)
	}
	if err := r.GrantResource("alpha", db.ID, db.Version, insert.Capability, "other_items"); err != nil {
		t.Fatal(err)
	}
	if err := early(multi, allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("transaction with missing second-table actor policy dispatched: %v", err)
	}
	// Failed or forged worker approvals must never reach relational storage.
	for _, tc := range []struct {
		name      string
		reply     plugin.WorkerResponse
		wantError error
	}{
		{"failed", plugin.WorkerResponse{Protocol: r.HostAPI}, plugin.ErrGrantDenied},
		{"error code", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, ErrorCode: "denied"}, plugin.ErrGrantDenied},
		{"wrong protocol", plugin.WorkerResponse{Protocol: r.HostAPI + 1, Success: true}, plugin.ErrInvalidWorkerRequest},
		{"invalid JSON", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, Payload: json.RawMessage(`{`)}, plugin.ErrInvalidWorkerRequest},
		{"not approved", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, Payload: json.RawMessage(`{"approved":false,"operation":"database.records.transaction","table":""}`)}, plugin.ErrInvalidWorkerRequest},
		{"wrong operation", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, Payload: json.RawMessage(`{"approved":true,"operation":"database.records.insert","table":""}`)}, plugin.ErrInvalidWorkerRequest},
		{"wrong table", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, Payload: json.RawMessage(`{"approved":true,"operation":"database.records.transaction","table":"items"}`)}, plugin.ErrInvalidWorkerRequest},
		{"unexpected observation", plugin.WorkerResponse{Protocol: r.HostAPI, Success: true, Payload: json.RawMessage(`{"approved":true,"operation":"database.records.transaction","table":""}`), Observations: []plugin.ObservationIntent{{Event: "unexpected", Payload: json.RawMessage(`{}`)}}}, plugin.ErrInvalidWorkerRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			workerReply = &tc.reply
			response, err := r.InvokeFunctionTransactionContext(context.Background(), "alpha", "operator:root", "writeNotes", payload, allow)
			workerReply = nil
			if !errors.Is(err, tc.wantError) || response.Success || len(response.Payload) != 0 || calls.Load() != before+1 {
				t.Fatalf("unexpected worker rejection: response=%+v err=%v calls=%d", response, err, calls.Load()-before)
			}
		})
	}
	calls.Store(0)
	revoke = true
	if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 1 {
		t.Fatalf("revoked function permission was not rechecked: %v", err)
	}
	revoked = false
	if err := invoke("operator:root", func(capability string) error {
		if revoked && capability == insert.Capability {
			return plugin.ErrGrantDenied
		}
		return nil
	}); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 2 {
		t.Fatalf("revoked child permission was not rechecked after worker approval: %v", err)
	}

	// Revoke actual actor policies after dispatch, independently of the
	// saved function permission callback. No SQL connection should be needed.
	revoke, revoked = false, false
	cancelled, stop := context.WithCancel(context.Background())
	defer stop()
	afterWorker = stop
	before := calls.Load()
	response, err := r.InvokeFunctionTransactionContext(cancelled, "alpha", "operator:root", "writeNotes", payload, allow)
	afterWorker = nil
	if !errors.Is(err, context.Canceled) || response.Success || len(response.Payload) != 0 || calls.Load() != before+1 {
		t.Fatalf("cancellation during execution was not propagated: %v", err)
	}

	for _, rule := range []struct {
		id       string
		revision string
	}{
		{"function-child", childRevision},
		{"function-source", sourceRevision},
	} {
		afterWorker = func() {
			revokeAccessRule(t, r, "alpha", rule.id, rule.revision)
		}
		before := calls.Load()
		response, err := r.InvokeFunctionTransactionContext(context.Background(), "alpha", "operator:root", "writeNotes", payload, allow)
		afterWorker = nil
		if !errors.Is(err, plugin.ErrActorDenied) || response.Success || len(response.Payload) != 0 || calls.Load() != before+1 {
			t.Fatalf("revoked actor policy %s survived worker dispatch: %v", rule.id, err)
		}
		if err := invoke("operator:root", allow); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != before+1 {
			t.Fatalf("revoked actor policy %s admitted retry: %v", rule.id, err)
		}
		if rule.id == "function-child" {
			createAccessRule(t, r, "alpha", "function-child-restored", "operator:root", db, insert, "items", true)
		}
	}
}
