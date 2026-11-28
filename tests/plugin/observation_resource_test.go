package plugin_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestDurableObservationResourceScope(t *testing.T) {
	publisher := plugin.Manifest{ID: "source", Version: "1", HostAPI: 1, Capabilities: []string{"source.read"}, Routes: []plugin.Route{{Operation: "source.read", Function: "read", Capability: "source.read"}}, Events: []plugin.EventSpec{{Name: "changed", Source: "host", Fields: map[string]string{"table": "string"}, ResourceField: "table"}}}
	subscriber := plugin.Manifest{ID: "sink", Version: "1", HostAPI: 1, Capabilities: []string{"observe.source.changed"}, Observers: []plugin.ObserverSpec{{Plugin: "source", Event: "changed", Function: "record", Capability: "observe.source.changed", ResourceField: "table"}}}
	unscoped := subscriber
	unscoped.ID = "unscoped"
	unscoped.Observers = append([]plugin.ObserverSpec(nil), subscriber.Observers...)
	unscoped.Observers[0].ResourceField = ""
	r, _ := accessRegistry(t, publisher, subscriber, unscoped)
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	installAccessTestPlugin(t, r, "alpha", publisher, &contractWorker{ready: true})
	calls := 0
	installAccessTestPlugin(t, r, "alpha", subscriber, &storageCommitWorker{handle: func(request plugin.WorkerRequest) plugin.WorkerResponse {
		auth := request.HostContext.Auth
		if len(auth.Permissions) != 1 || auth.Permissions[0].Resource != "source.changed:items" || auth.Caller.ID != "source@1" {
			t.Fatalf("incorrect observer grant: %+v", auth)
		}
		calls++
		return plugin.WorkerResponse{Protocol: 1, Success: true}
	}})
	installAccessTestPlugin(t, r, "alpha", unscoped, &storageCommitWorker{handle: func(plugin.WorkerRequest) plugin.WorkerResponse {
		t.Fatal("unscoped observer received scoped event")
		return plugin.WorkerResponse{}
	}})
	route := plugin.Route{Operation: "@observe/source/changed", Capability: "observe.source.changed"}
	revision := createAccessRule(t, r, "alpha", "scoped-allow", "plugin:source@1", subscriber, route, "*", true)
	createAccessRule(t, r, "alpha", "unscoped-allow", "plugin:source@1", unscoped, route, "source.changed", true)
	publish := func(id, table string) error {
		payload, _ := json.Marshal(map[string]string{"table": table})
		return r.PublishDurableHostObservation("alpha", "source", "1", "changed", strings.Repeat(id, 64), payload)
	}
	if err := publish("a", "items"); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("wildcard installation grant admitted: %v", err)
	}
	if err := r.GrantResource("alpha", subscriber.ID, subscriber.Version, route.Capability, "source.changed:items"); err != nil {
		t.Fatal(err)
	}
	if err := publish("a", "items"); err != nil {
		t.Fatal(err)
	}
	if err := publish("b", "private"); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("cross-resource delivery: %v", err)
	}
	if err := publish("c", "*"); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("wildcard event identity accepted: %v", err)
	}
	r.PublishHostObservation("alpha", "source", "changed", map[string]any{"table": "items"})
	now := time.Now().Add(time.Second)
	if n, err := r.DrainObservations(now, 10); err != nil || n != 1 || calls != 1 {
		t.Fatalf("scoped delivery: %d %d %v", n, calls, err)
	}
	if err := publish("d", "items"); err != nil {
		t.Fatal(err)
	}
	revokeAccessRule(t, r, "alpha", "scoped-allow", revision)
	if _, err := r.DrainObservations(now.Add(time.Second), 10); err != nil || calls != 1 {
		t.Fatalf("revoked recipient was dispatched: %d %v", calls, err)
	}
}

func TestScopedObservationManifestRejectsWorkerAndNonStringResources(t *testing.T) {
	for _, event := range []plugin.EventSpec{
		{Name: "changed", Fields: map[string]string{"table": "string"}, ResourceField: "table"},
		{Name: "changed", Source: "host", Fields: map[string]string{"table": "number"}, ResourceField: "table"},
		{Name: "changed", Source: "host", Fields: map[string]string{"other": "string"}, ResourceField: "table"},
	} {
		m := plugin.Manifest{ID: "source", Version: "1", HostAPI: 1, Entry: "index.ts", SourceFiles: []string{"index.ts"}, Events: []plugin.EventSpec{event}}
		if err := plugin.ValidateManifestContract(m); err == nil {
			t.Fatalf("unsafe scoped event: %#v", event)
		}
	}
}
