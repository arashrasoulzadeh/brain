package plugin_test

import (
	"errors"
	"path/filepath"
	"testing"

	"brain/internal/plugin"
)

func TestMatchmakingTicketTransitionsFenceConcurrentWriters(t *testing.T) {
	for _, tc := range []struct {
		name, initial, operation, competing string
	}{
		{"duplicate queue", "", "matchmaking.queue", "queued"},
		{"assignment after cancellation", "queued", "matchmaking.assign", "cancelled"},
		{"cancellation after assignment", "queued", "matchmaking.cancel", "assigned"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "matchmaking.sqlite")
			storage, err := plugin.OpenSQLiteStorage(path)
			if err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			other, err := plugin.OpenSQLiteStorage(path)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			const project, ticket = "alpha", "ticket"
			state := func(status string) map[string]any {
				return map[string]any{"id": ticket, "status": status}
			}
			if tc.initial != "" {
				if err := storage.PutState(project, "matchmaking", ticket, state(tc.initial)); err != nil {
					t.Fatal(err)
				}
			}
			if err := storage.PutState("beta", "matchmaking", ticket, state("queued")); err != nil {
				t.Fatal(err)
			}
			manifest := plugin.Manifest{
				ID: "matchmaking", Version: "1.0.0", HostAPI: 1,
				Capabilities: []string{"matchmaking.queue", "matchmaking.assign", "matchmaking.cancel", "matchmaking.status"},
				Routes: []plugin.Route{
					{Operation: "matchmaking.queue", Function: "queue", Capability: "matchmaking.queue", ResourceField: "id"},
					{Operation: "matchmaking.assign", Function: "assign", Capability: "matchmaking.assign", ResourceField: "id"},
					{Operation: "matchmaking.cancel", Function: "cancel", Capability: "matchmaking.cancel", ResourceField: "id"},
					{Operation: "matchmaking.status", Function: "status", Capability: "matchmaking.status", ResourceField: "id"},
				},
			}
			registry := plugin.NewRegistry(1)
			if err := registry.Register(manifest); err != nil {
				t.Fatal(err)
			}
			if err := registry.BindSQLiteStorage(storage); err != nil {
				t.Fatal(err)
			}
			calls := 0
			worker := &storageCommitWorker{handle: func(request plugin.WorkerRequest) plugin.WorkerResponse {
				calls++
				if calls == 1 {
					// A second connection commits after this invocation planned its write.
					if err := other.PutState(project, "matchmaking", ticket, state(tc.competing)); err != nil {
						t.Fatal(err)
					}
				}
				return plugin.WorkerResponse{Protocol: request.Protocol, Success: true}
			}}
			installAccessTestPlugin(t, registry, project, manifest, worker)
			invoke := func(op string) error {
				_, err := registry.Invoke(plugin.WorkerRequest{
					Protocol: 1, ProjectID: project, PluginID: manifest.ID, Version: manifest.Version,
					Operation: op, Payload: []byte(`{"id":"ticket","ticket":{"status":"forged"}}`),
				})
				return err
			}
			if err := invoke(tc.operation); !errors.Is(err, plugin.ErrModelConflict) {
				t.Fatalf("stale transition error = %v, want conflict", err)
			}
			if err := invoke("matchmaking.queue"); !errors.Is(err, plugin.ErrModelConflict) {
				t.Fatalf("duplicate queue error = %v, want conflict", err)
			}
			if tc.competing != "queued" {
				for _, op := range []string{"matchmaking.assign", "matchmaking.cancel"} {
					if err := invoke(op); !errors.Is(err, plugin.ErrModelConflict) {
						t.Fatalf("terminal transition %s error = %v, want conflict", op, err)
					}
				}
			}
			if calls != 1 {
				t.Fatalf("invalid transitions reached worker: %d calls", calls)
			}
			if err := invoke("matchmaking.status"); err != nil {
				t.Fatalf("status read after conflict: %v", err)
			}
			got, err := storage.State(project, "matchmaking", ticket)
			if err != nil || got["status"] != tc.competing {
				t.Fatalf("committed winner overwritten: %+v %v", got, err)
			}
			foreign, err := storage.State("beta", "matchmaking", ticket)
			if err != nil || foreign["status"] != "queued" {
				t.Fatalf("foreign ticket changed: %+v %v", foreign, err)
			}
		})
	}
}
