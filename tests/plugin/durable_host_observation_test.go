package plugin_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestDurableHostObservationHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handoff.sqlite")
	publisher := plugin.Manifest{ID: "source", Version: "1", HostAPI: 1, Capabilities: []string{"source.read"}, Routes: []plugin.Route{{Operation: "source.read", Function: "read", Capability: "source.read"}}, Events: []plugin.EventSpec{{Name: "changed", Source: "host", Fields: map[string]string{"table": "string"}}}}
	subscriber := plugin.Manifest{ID: "sink", Version: "1", HostAPI: 1, Capabilities: []string{"observe.source.changed"}, Observers: []plugin.ObserverSpec{{Plugin: "source", Event: "changed", Function: "record", Capability: "observe.source.changed"}}}
	other := subscriber
	other.ID = "other-sink"
	makeRegistry := func(storage *plugin.SQLiteStorage) *plugin.Registry {
		t.Helper()
		r := plugin.NewRegistry(1)
		for _, m := range []plugin.Manifest{publisher, subscriber, other} {
			if err := r.Register(m); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.BindSQLiteStorage(storage); err != nil {
			t.Fatal(err)
		}
		return r
	}
	storage, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	r := makeRegistry(storage)
	for _, m := range []plugin.Manifest{publisher, subscriber, other} {
		if err := r.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := r.Install("alpha", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, capability := range m.Capabilities {
			if err := r.Grant("alpha", m.ID, m.Version, capability); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Enable("alpha", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := strings.Repeat("a", 64)
	payload := json.RawMessage(`{"table":"items"}`)
	publish := func(id string, payload json.RawMessage) error {
		return r.PublishDurableHostObservation("alpha", publisher.ID, publisher.Version, "changed", id, payload)
	}
	for _, ambiguous := range []json.RawMessage{
		json.RawMessage(`{"table":"other","table":"items"}`),
		json.RawMessage(`{"table":"other","\u0074able":"items"}`),
	} {
		if err := publish(id, ambiguous); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
			t.Fatalf("ambiguous handoff payload accepted: %v", err)
		}
	}
	// The second queue insert fails. Both the first insert and the receipt
	// must roll back, allowing the same stable identity to be retried.
	if _, err := db.Exec(`CREATE TRIGGER reject_second BEFORE INSERT ON plugin_observation_queue WHEN NEW.target_plugin='sink' BEGIN SELECT RAISE(ABORT,'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := publish(id, payload); err == nil {
		t.Fatal("partial handoff acknowledged")
	}
	var queued, receipts int
	if err := db.QueryRow("SELECT count(*) FROM plugin_observation_queue").Scan(&queued); err != nil || queued != 0 {
		t.Fatalf("partial queue: %d %v", queued, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM plugin_observation_handoffs").Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("partial receipt: %d %v", receipts, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_second"); err != nil {
		t.Fatal(err)
	}
	if err := publish(id, payload); err != nil {
		t.Fatal(err)
	}
	if err := publish(id, payload); err != nil {
		t.Fatal(err)
	}
	if err := publish(id, json.RawMessage(`{"table":"other"}`)); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("changed replay: %v", err)
	}
	if err := r.PublishDurableHostObservation("beta", publisher.ID, publisher.Version, "changed", id, payload); err == nil {
		t.Fatal("cross-project publisher accepted")
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	storage, err = plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	r = makeRegistry(storage)
	calls := 0
	for _, m := range []plugin.Manifest{subscriber, other} {
		if err := r.BindWorker("alpha", m.ID, m.Version, &storageCommitWorker{handle: func(request plugin.WorkerRequest) plugin.WorkerResponse {
			var event plugin.Observation
			if json.Unmarshal(request.Payload, &event) != nil || event.ID != id || event.ProjectID != "alpha" || event.PluginID != publisher.ID {
				t.Fatalf("invalid delivered event: %+v", event)
			}
			calls++
			return plugin.WorkerResponse{Protocol: 1, Success: true}
		}}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(time.Second)
	// A stored row must not redirect execution or acknowledgment using an
	// embedded target identity that differs from its durable primary key.
	if _, err := db.Exec("UPDATE plugin_observation_queue SET target_plugin='forged' WHERE target_plugin='sink'"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.DrainObservations(now, 10); !errors.Is(err, plugin.ErrInvalidWorkerRequest) || n != 0 || calls != 0 {
		t.Fatalf("mismatched durable queue identity dispatched: %d %d %v", n, calls, err)
	}
	if _, err := db.Exec("UPDATE plugin_observation_queue SET target_plugin='sink' WHERE target_plugin='forged'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE plugin_observation_queue SET attempts=-1 WHERE target_plugin='sink'"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.DrainObservations(now, 10); !errors.Is(err, plugin.ErrInvalidWorkerRequest) || n != 0 || calls != 0 {
		t.Fatalf("invalid retry state dispatched: %d %d %v", n, calls, err)
	}
	if _, err := db.Exec("UPDATE plugin_observation_queue SET attempts=0 WHERE target_plugin='sink'"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.DrainObservations(now, 10); err != nil || n != 2 || calls != 2 {
		t.Fatalf("delivery: %d %d %v", n, calls, err)
	}
	if err := publish(id, payload); err != nil {
		t.Fatal(err)
	}
	if n, err := r.DrainObservations(now, 10); err != nil || n != 0 || calls != 2 {
		t.Fatalf("post-ack replay: %d %d %v", n, calls, err)
	}
	id = strings.Repeat("b", 64)
	if err := publish(id, payload); err != nil {
		t.Fatal(err)
	}
	if err := r.Revoke("alpha", publisher.ID, publisher.Version, publisher.Capabilities[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := r.DrainObservations(now.Add(time.Second), 10); err != nil || calls != 2 {
		t.Fatalf("revoked source delivered: %d %v", calls, err)
	}
	if err := publish(strings.Repeat("c", 64), payload); err == nil {
		t.Fatal("revoked source could publish")
	}
}

// Independent SQLite handles model two hosts sharing the existing durable
// policy authority. A stale host may not consume an observation attempt.
func TestDurableHostObservationSharedPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-observation.sqlite")
	publisher := plugin.Manifest{ID: "source", Version: "1", HostAPI: 1, Capabilities: []string{"source.read"}, Routes: []plugin.Route{{Operation: "source.read", Function: "read", Capability: "source.read"}}, Events: []plugin.EventSpec{{Name: "changed", Source: "host", Fields: map[string]string{"table": "string"}}}}
	subscriber := plugin.Manifest{ID: "sink", Version: "1", HostAPI: 1, Capabilities: []string{"observe.source.changed"}, Observers: []plugin.ObserverSpec{{Plugin: "source", Event: "changed", Function: "record", Capability: "observe.source.changed", Persist: true}}}
	r, storage := accessRegistryAtPath(t, path, publisher, subscriber)
	installAccessTestPlugin(t, r, "alpha", publisher, &contractWorker{ready: true})
	other := plugin.NewRegistry(1)
	calls := 0
	revokeDuringDelivery := false
	installAccessTestPlugin(t, r, "alpha", subscriber, &storageCommitWorker{handle: func(plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		if revokeDuringDelivery {
			if err := other.Revoke("alpha", publisher.ID, publisher.Version, publisher.Capabilities[0]); err != nil {
				t.Fatal(err)
			}
		}
		return plugin.WorkerResponse{Protocol: 1, Success: true}
	}})
	for _, manifest := range r.RegisteredManifests() {
		if err := other.Register(manifest); err != nil {
			t.Fatal(err)
		}
	}
	second, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := other.BindSQLiteStorage(second); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := strings.Repeat("d", 64)
	payload := json.RawMessage(`{"table":"items"}`)
	publish := func(id string) error {
		return r.PublishDurableHostObservation("alpha", publisher.ID, publisher.Version, "changed", id, payload)
	}
	assertQueue := func(want int) {
		t.Helper()
		var count, attempts int
		if err := db.QueryRow("SELECT count(*),COALESCE(sum(attempts),0) FROM plugin_observation_queue").Scan(&count, &attempts); err != nil || count != want || attempts != 0 {
			t.Fatalf("unexpected durable queue: %d attempts=%d err=%v", count, attempts, err)
		}
	}
	assertReceipts := func(want int) {
		t.Helper()
		receipts, err := storage.ObservationReceipts("alpha", subscriber.ID, 10)
		if err != nil || len(receipts) != want {
			t.Fatalf("unexpected observer receipts: %d %v", len(receipts), err)
		}
	}
	if err := publish(id); err != nil {
		t.Fatal(err)
	}
	if err := other.Revoke("alpha", publisher.ID, publisher.Version, publisher.Capabilities[0]); err != nil {
		t.Fatal(err)
	}
	if err := publish(strings.Repeat("e", 64)); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("stale publisher admitted: %v", err)
	}
	now := time.Now().Add(time.Second)
	if n, err := r.DrainObservations(now, 10); n != 0 || !errors.Is(err, plugin.ErrLifecycleStorage) || calls != 0 {
		t.Fatalf("stale host dispatched: %d %d %v", n, calls, err)
	}
	assertQueue(1)
	assertReceipts(0)
	if err := other.Grant("alpha", publisher.ID, publisher.Version, publisher.Capabilities[0]); err != nil {
		t.Fatal(err)
	}
	revokeDuringDelivery = true
	if n, err := r.DrainObservations(now, 10); n != 0 || !errors.Is(err, plugin.ErrLifecycleStorage) || calls != 1 {
		t.Fatalf("revocation during execution was not fenced: %d %d %v", n, calls, err)
	}
	assertQueue(1)
	assertReceipts(0)
	if err := other.Grant("alpha", publisher.ID, publisher.Version, publisher.Capabilities[0]); err != nil {
		t.Fatal(err)
	}
	revokeDuringDelivery = false
	if n, err := r.DrainObservations(now, 10); n != 1 || err != nil || calls != 2 {
		t.Fatalf("recovered delivery: %d %d %v", n, calls, err)
	}
	assertQueue(0)
	assertReceipts(1)
	if err := publish(id); err != nil {
		t.Fatal(err)
	}
	assertQueue(0)
	assertReceipts(1)
}
