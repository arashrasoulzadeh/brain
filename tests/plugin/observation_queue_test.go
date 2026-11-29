package plugin_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestDurableObservationDeliverySurvivesRestartAndRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observations.sqlite")
	publisher := plugin.Manifest{ID: "rooms", Version: "1", HostAPI: 1, Capabilities: []string{"rooms.join"}, Routes: []plugin.Route{{Operation: "rooms.join", Function: "join", Capability: "rooms.join"}}, Events: []plugin.EventSpec{{Name: "connected", Fields: map[string]string{"roomId": "string"}}}}
	subscriber := plugin.Manifest{ID: "analytics", Version: "1", HostAPI: 1, Capabilities: []string{"observe.rooms.connected"}, Observers: []plugin.ObserverSpec{{Plugin: "rooms", Event: "connected", Function: "track", Capability: "observe.rooms.connected", Persist: true}}}
	makeRegistry := func(storage *plugin.SQLiteStorage) *plugin.Registry {
		r := plugin.NewRegistry(1)
		for _, m := range []plugin.Manifest{publisher, subscriber} {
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
	for _, m := range []plugin.Manifest{publisher, subscriber} {
		if err := r.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := r.Install("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, capability := range m.Capabilities {
			if err := r.Grant("project", m.ID, m.Version, capability); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Enable("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.BindWorker("project", "rooms", "1", &storageCommitWorker{handle: func(plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: 1, Success: true, Observations: []plugin.ObservationIntent{{Event: "connected", Payload: json.RawMessage(`{"roomId":"room"}`)}}}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := storage.PutState("project", "rooms", "room", map[string]any{"id": "room", "members": []any{}}); err != nil {
		t.Fatal(err)
	}
	request := plugin.WorkerRequest{Protocol: 1, ProjectID: "project", PluginID: "rooms", Version: "1", Operation: "rooms.join", Payload: []byte(`{"id":"room","member":"alice"}`)}
	if response, err := r.InvokeAsOperator(request, "root"); err != nil || !response.Success {
		t.Fatalf("publisher blocked by missing observer worker: %+v %v", response, err)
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
	now := time.Now().Add(time.Second)
	if count, err := r.DrainObservations(now, 10); err != nil || count != 1 {
		t.Fatalf("first attempt = %d, %v", count, err)
	}
	calls := 0
	revokeDuringDelivery := false
	if err := r.BindWorker("project", "analytics", "1", &storageCommitWorker{handle: func(request plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		auth := request.HostContext.Auth
		if auth.Actor.Kind != "operator" || auth.Actor.ID != "root" || auth.Caller.Kind != "plugin" || auth.Caller.ID != "rooms@1" || len(auth.Permissions) != 1 || auth.Permissions[0].Resource != "rooms.connected" {
			t.Fatalf("lost actor across durable observation restart: %+v", auth)
		}
		var event plugin.Observation
		if err := json.Unmarshal(request.Payload, &event); err != nil || event.ID == "" || event.ProjectID != "project" {
			t.Fatalf("invalid persisted event: %+v %v", event, err)
		}
		if revokeDuringDelivery {
			if err := r.Revoke("project", "rooms", "1", "rooms.join"); err != nil {
				t.Fatal(err)
			}
		}
		return plugin.WorkerResponse{Protocol: 1, Success: true}
	}}); err != nil {
		t.Fatal(err)
	}
	if count, err := r.DrainObservations(now, 10); err != nil || count != 0 {
		t.Fatalf("retry was not delayed: %d %v", count, err)
	}
	if count, err := r.DrainObservations(now.Add(2*time.Second), 10); err != nil || count != 1 || calls != 1 {
		t.Fatalf("retry = %d, %v, calls=%d", count, err, calls)
	}
	if count, err := r.DrainObservations(now.Add(10*time.Second), 10); err != nil || count != 0 {
		t.Fatalf("acknowledged event was delivered again: %d %v", count, err)
	}
	receipts, err := storage.ObservationReceipts("project", "analytics", 10)
	if err != nil || len(receipts) != 1 || receipts[0].Event != "connected" {
		t.Fatalf("receipts = %+v, %v", receipts, err)
	}
	other, err := storage.ObservationReceipts("other", "analytics", 10)
	if err != nil || len(other) != 0 {
		t.Fatalf("receipt leaked across projects: %+v %v", other, err)
	}
	// The publisher may lose its grant after the observer starts running.
	// Its effect and success receipt must both remain uncommitted.
	if err := r.BindWorker("project", "rooms", "1", &storageCommitWorker{handle: func(plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: 1, Success: true, Observations: []plugin.ObservationIntent{{Event: "connected", Payload: json.RawMessage(`{"roomId":"room"}`)}}}
	}}); err != nil {
		t.Fatal(err)
	}
	if response, err := r.InvokeAsOperator(request, "root"); err != nil || !response.Success {
		t.Fatalf("second publisher call: %+v %v", response, err)
	}
	revokeDuringDelivery = true
	if count, err := r.DrainObservations(now.Add(20*time.Second), 10); err != nil || count != 1 || calls != 2 {
		t.Fatalf("revoked delivery: %d %v calls=%d", count, err, calls)
	}
	state, err := storage.State("project", "analytics", "events")
	if err != nil {
		t.Fatal(err)
	}
	if events, ok := state["events"].([]any); !ok || len(events) != 1 {
		t.Fatalf("observer committed after source revocation: %+v", state)
	}
	receipts, err = storage.ObservationReceipts("project", "analytics", 10)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("revoked observer received a success receipt: %+v %v", receipts, err)
	}
}

func TestStorageMutationAndObservationEnqueueAreAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atomic.sqlite")
	storage, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	r := plugin.NewRegistry(1)
	publisher := plugin.Manifest{ID: "tables", Version: "1", HostAPI: 1, Capabilities: []string{"tables.write"}, Routes: []plugin.Route{{Operation: "tables.write", Function: "write", Capability: "tables.write"}}, Events: []plugin.EventSpec{{Name: "recordWritten", Fields: map[string]string{}}}}
	subscriber := plugin.Manifest{ID: "observer", Version: "1", HostAPI: 1, Capabilities: []string{"observe.tables.recordWritten"}, Observers: []plugin.ObserverSpec{{Plugin: "tables", Event: "recordWritten", Function: "record", Capability: "observe.tables.recordWritten"}}}
	for _, m := range []plugin.Manifest{publisher, subscriber} {
		if err := r.Register(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.BindSQLiteStorage(storage); err != nil {
		t.Fatal(err)
	}
	for _, m := range []plugin.Manifest{publisher, subscriber} {
		if err := r.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := r.Install("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, capability := range m.Capabilities {
			if err := r.Grant("project", m.ID, m.Version, capability); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Enable("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.BindWorker("project", "tables", "1", &storageCommitWorker{handle: func(plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: 1, Success: true, Observations: []plugin.ObservationIntent{{Event: "recordWritten", Payload: json.RawMessage(`{}`)}}}
	}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("DROP TABLE plugin_observation_queue"); err != nil {
		t.Fatal(err)
	}
	request := plugin.WorkerRequest{Protocol: 1, ProjectID: "project", PluginID: "tables", Version: "1", Operation: "tables.write", Payload: []byte(`{"table":"messages","row":{"id":"one"}}`)}
	if _, err := r.Invoke(request); err == nil {
		t.Fatal("broken outbox allowed storage mutation")
	}
	rows, err := storage.Rows("project", "messages")
	if err != nil || len(rows) != 0 {
		t.Fatalf("mutation escaped transaction: %+v %v", rows, err)
	}
}

func TestConcurrentAnalyticsEffectAndOutboxRemainAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics-conflict.sqlite")
	first, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	publisher := plugin.Manifest{ID: "analytics", Version: "1", HostAPI: 1, Capabilities: []string{"analytics.capture"}, Routes: []plugin.Route{{Operation: "analytics.capture", Function: "capture", Capability: "analytics.capture"}}, Events: []plugin.EventSpec{{Name: "captured", Fields: map[string]string{"name": "string"}}}}
	subscriber := plugin.Manifest{ID: "observer", Version: "1", HostAPI: 1, Capabilities: []string{"observe.analytics.captured"}, Observers: []plugin.ObserverSpec{{Plugin: "analytics", Event: "captured", Function: "record", Capability: "observe.analytics.captured"}}}
	makeRegistry := func(storage *plugin.SQLiteStorage) *plugin.Registry {
		t.Helper()
		r := plugin.NewRegistry(1)
		for _, m := range []plugin.Manifest{publisher, subscriber} {
			if err := r.Register(m); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.BindSQLiteStorage(storage); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r1 := makeRegistry(first)
	for _, m := range []plugin.Manifest{publisher, subscriber} {
		if err := r1.SetReadiness(m.ID, m.Version, true); err != nil {
			t.Fatal(err)
		}
		if err := r1.Install("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
		for _, capability := range m.Capabilities {
			if err := r1.Grant("project", m.ID, m.Version, capability); err != nil {
				t.Fatal(err)
			}
		}
		if err := r1.Enable("project", m.ID, m.Version); err != nil {
			t.Fatal(err)
		}
	}
	second, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	r2 := makeRegistry(second)
	request := func(name string) plugin.WorkerRequest {
		payload, err := json.Marshal(map[string]any{"name": name, "fields": map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		return plugin.WorkerRequest{Protocol: 1, ProjectID: "project", PluginID: "analytics", Version: "1", Operation: "analytics.capture", Payload: payload}
	}
	response := func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var event struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(req.Payload, &event); err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		return plugin.WorkerResponse{Protocol: 1, Success: true, Observations: []plugin.ObservationIntent{{Event: "captured", Payload: payload}}}
	}
	if err := r2.BindWorker("project", "analytics", "1", &storageCommitWorker{handle: response}); err != nil {
		t.Fatal(err)
	}
	interleave := true
	if err := r1.BindWorker("project", "analytics", "1", &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		if interleave {
			interleave = false
			// Both registries have independent invocation locks. Commit the
			// second host's event after the first host prepared its snapshot.
			if result, err := r2.InvokeAsOperator(request("fresh"), "root"); err != nil || !result.Success {
				t.Fatalf("second host capture: %+v %v", result, err)
			}
		}
		return response(req)
	}}); err != nil {
		t.Fatal(err)
	}
	if err := first.PutState("other", "analytics", "events", map[string]any{"events": []any{map[string]any{"name": "isolated"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r1.InvokeAsOperator(request("stale"), "root"); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale analytics effect was not fenced: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertState := func(names ...string) {
		t.Helper()
		state, err := first.State("project", "analytics", "events")
		if err != nil {
			t.Fatal(err)
		}
		events, ok := state["events"].([]any)
		if !ok || len(events) != len(names) {
			t.Fatalf("analytics state: %+v", state)
		}
		for i, name := range names {
			if event, ok := events[i].(map[string]any); !ok || event["name"] != name {
				t.Fatalf("event %d: %+v", i, events[i])
			}
		}
		var queued int
		if err := db.QueryRow("SELECT count(*) FROM plugin_observation_queue WHERE project_id=?", "project").Scan(&queued); err != nil || queued != len(names) {
			t.Fatalf("outbox does not match effects: %d %v", queued, err)
		}
	}
	assertState("fresh")
	if result, err := r1.InvokeAsOperator(request("stale"), "root"); err != nil || !result.Success {
		t.Fatalf("retry against current snapshot: %+v %v", result, err)
	}
	assertState("fresh", "stale")
	other, err := first.State("other", "analytics", "events")
	if err != nil || other["events"].([]any)[0].(map[string]any)["name"] != "isolated" {
		t.Fatalf("cross-project mutation: %+v %v", other, err)
	}
}
