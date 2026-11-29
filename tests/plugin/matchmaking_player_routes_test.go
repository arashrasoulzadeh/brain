package plugin_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestPlayerMatchmakingHTTPRequiresOwnedDurableTicket(t *testing.T) {
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	matchmaking, err := plugin.LoadManifest("../../plugins/matchmaking/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const project = "alpha"
	r, storage := accessRegistry(t, auth, matchmaking)
	for _, user := range []string{"alice", "bob"} {
		digest := sha256.Sum256([]byte(user + "-token"))
		if err := storage.PutState(project, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": project, "username": user, "expiresAt": time.Now().Add(time.Hour).UnixMilli()}); err != nil {
			t.Fatal(err)
		}
		if err := storage.PutState(project, "auth.accounts", user, map[string]any{"username": user, "userId": project + ":" + user, "passwordHash": "$argon2id$fixture"}); err != nil {
			t.Fatal(err)
		}
	}
	authWorker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var input struct{ Token string }
		_ = json.Unmarshal(req.Payload, &input)
		user := strings.TrimSuffix(input.Token, "-token")
		if user != "alice" && user != "bob" {
			return plugin.WorkerResponse{Protocol: req.Protocol, ErrorCode: "invalid session"}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"userId":"alpha:` + user + `"}`)}
	}}
	calls := 0
	lastStatus := ""
	compete := false
	worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		var payload struct {
			ID     string
			Ticket struct {
				ID       string
				PlayerID string
				Scope    string
				Status   string
			}
		}
		if err := json.Unmarshal(req.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if req.HostContext == nil || payload.ID == "" || payload.Ticket.ID != payload.ID ||
			payload.Ticket.PlayerID != req.HostContext.Auth.Caller.ID || payload.Ticket.Scope != "casual" {
			t.Fatalf("worker received untrusted ticket: %s", req.Payload)
		}
		lastStatus = payload.Ticket.Status
		if compete {
			// Simulate a competing host writing another ticket after planning.
			if err := storage.PutState(project, "matchmaking", "competing", map[string]any{"id": "competing", "playerId": "alpha:alice", "scope": "casual", "status": "queued", "createdAt": time.Now().UnixMilli(), "expiresAt": time.Now().Add(time.Minute).UnixMilli()}); err != nil {
				t.Fatal(err)
			}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true}
	}}
	installAccessTestPlugin(t, r, project, auth, authWorker)
	installAccessTestPlugin(t, r, project, matchmaking, worker)
	if err := r.Configure(project, matchmaking.ID, matchmaking.Version, map[string]any{"ticketTtlSeconds": 120}); err != nil {
		t.Fatal(err)
	}
	installAccessTestPlugin(t, r, project, accessManifest(t), &contractWorker{ready: true})
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, project, "auth-host", "host", auth, identity, "", true)
	revision := ""
	for _, user := range []string{"alice", "bob"} {
		for _, action := range []string{"queue", "status", "cancel"} {
			route, exists := matchmaking.Route("matchmaking.player." + action)
			if !exists || route.Auth != "user" {
				t.Fatalf("missing user route: %s", action)
			}
			rev := createAccessRule(t, r, project, user+"-"+action, "user:"+project+":"+user, matchmaking, route, "ticket-1", true)
			if user == "alice" && action == "status" {
				revision = rev
			}
		}
	}
	invoke := func(action, token, body string) error {
		t.Helper()
		match, ok := r.MatchHTTPRoute(project, "POST", "/matchmaking/player/"+action)
		if !ok {
			t.Fatalf("missing HTTP route: %s", action)
		}
		response, err := r.InvokeHTTPRoute(project, match, []byte(body), token)
		if err == nil && !response.Success {
			t.Fatalf("worker rejected %s: %+v", action, response)
		}
		return err
	}
	const ticket = `{"id":"ticket-1"}`
	const queue = `{"id":"ticket-1","scope":"casual","ticket":{"playerId":"alpha:bob","status":"assigned"}}`
	if err := invoke("queue", "", queue); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("anonymous queue: %v", err)
	}
	if err := invoke("queue", "alice-token", `{"id":"ticket-1","scope":"casual","playerId":"alpha:bob"}`); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("forged owner: %v", err)
	}
	if err := invoke("queue", "alice-token", queue); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"queue", "status", "cancel"} {
		if err := invoke(action, "bob-token", queue); !errors.Is(err, plugin.ErrStoredResourceMissing) {
			t.Fatalf("foreign ticket %s: %v", action, err)
		}
	}
	if err := invoke("queue", "alice-token", queue); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("duplicate queue: %v", err)
	}
	if err := invoke("status", "alice-token", ticket); err != nil {
		t.Fatal(err)
	}
	if err := invoke("cancel", "alice-token", ticket); err != nil {
		t.Fatal(err)
	}
	if err := invoke("cancel", "alice-token", ticket); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("terminal cancellation: %v", err)
	}
	state, err := storage.State(project, "matchmaking", "ticket-1")
	if err != nil || state["status"] != "cancelled" || state["playerId"] != "alpha:alice" || state["scope"] != "casual" || state["pluginVersion"] != matchmaking.Version || state["createdAt"] == nil {
		t.Fatalf("wrong durable ticket: %+v %v", state, err)
	}
	revokeAccessRule(t, r, project, "alice-status", revision)
	if err := invoke("status", "alice-token", ticket); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("revoked status grant: %v", err)
	}
	if state["expiresAt"] == nil || state["expiresAt"].(float64)-state["createdAt"].(float64) != 120000 {
		t.Fatalf("configured ticket lifetime not applied: %+v", state)
	}
	if calls != 3 {
		t.Fatalf("invalid requests reached worker: %d calls", calls)
	}
	// An existing expired ticket (including a pre-upgrade record) must not
	// prevent requeue or be assignable/cancellable.
	for _, id := range []string{"expired-ticket", "ticket-2", "ticket-3"} {
		for _, action := range []string{"queue", "status", "cancel"} {
			route, _ := matchmaking.Route("matchmaking.player." + action)
			createAccessRule(t, r, project, id+"-"+action, "user:alpha:alice", matchmaking, route, id, true)
		}
	}
	if err := storage.PutState(project, "matchmaking", "expired-ticket", map[string]any{"id": "expired-ticket", "playerId": "alpha:alice", "scope": "casual", "status": "queued", "createdAt": time.Now().Add(-time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := invoke("status", "alice-token", `{"id":"expired-ticket"}`); err != nil || lastStatus != "expired" {
		t.Fatalf("expired status: %s %v", lastStatus, err)
	}
	if err := invoke("cancel", "alice-token", `{"id":"expired-ticket"}`); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("expired cancellation: %v", err)
	}
	assignRoute, _ := matchmaking.Route("matchmaking.assign")
	createAccessRule(t, r, project, "operator-expired-assign", "operator:root", matchmaking, assignRoute, "expired-ticket", true)
	if _, err := r.InvokeAsOperator(plugin.WorkerRequest{Protocol: 1, ProjectID: project, PluginID: matchmaking.ID, Version: matchmaking.Version, Operation: "matchmaking.assign", Payload: []byte(`{"id":"expired-ticket"}`)}, "root"); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("expired assignment: %v", err)
	}
	compete = true
	if err := invoke("queue", "alice-token", `{"id":"ticket-2","scope":"casual"}`); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("competing active ticket accepted: %v", err)
	}
	compete = false
	if got, err := storage.State(project, "matchmaking", "ticket-2"); err != nil || got != nil {
		t.Fatalf("conflicting ticket committed: %+v %v", got, err)
	}
	if err := invoke("queue", "alice-token", `{"id":"ticket-3","scope":"casual"}`); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("second active ticket accepted: %v", err)
	}
	if err := storage.PutState(project, "matchmaking", "competing", map[string]any{"id": "competing", "playerId": "alpha:alice", "scope": "casual", "status": "queued", "createdAt": time.Now().Add(-time.Hour).UnixMilli(), "expiresAt": time.Now().Add(-time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := invoke("queue", "alice-token", `{"id":"ticket-3","scope":"casual"}`); err != nil {
		t.Fatalf("requeue after expiry: %v", err)
	}
	assign, ok := r.MatchHTTPRoute(project, "POST", "/matchmaking/assign")
	if !ok || assign.Auth != "operator" {
		t.Fatal("assignment must remain operator-only")
	}
}
