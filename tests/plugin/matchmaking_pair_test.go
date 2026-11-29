package plugin_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestDurablePlayerPairingFIFOAndAtomicCommit(t *testing.T) {
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	matchmaking, err := plugin.LoadManifest("../../plugins/matchmaking/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rooms, err := plugin.LoadManifest("../../plugins/rooms/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	arena, err := plugin.LoadManifest("../../plugins/arena/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const project = "alpha"
	r, storage := accessRegistry(t, auth, matchmaking, rooms, arena)
	seedVerifiedSession(t, storage, project)
	authWorker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"userId":"alpha:alice"}`)}
	}}
	now := time.Now().UnixMilli()
	ticket := func(id, owner, scope, version string, createdAt, deadline int64) map[string]any {
		return map[string]any{"id": id, "playerId": owner, "scope": scope, "pluginVersion": version, "status": "queued", "createdAt": createdAt, "expiresAt": deadline}
	}
	put := func(project, id string, value map[string]any) {
		t.Helper()
		if err := storage.PutState(project, "matchmaking", id, value); err != nil {
			t.Fatal(err)
		}
	}
	deadline := now + 60000
	put(project, "alice", ticket("alice", "alpha:alice", "casual", matchmaking.Version, now-1000, deadline))
	put(project, "foreign-scope", ticket("foreign-scope", "alpha:other", "ranked", matchmaking.Version, now-5000, deadline))
	put(project, "old-version", ticket("old-version", "alpha:older", "casual", "0.0.1", now-5000, deadline))
	put(project, "expired", ticket("expired", "alpha:expired", "casual", matchmaking.Version, now-70000, now-1))
	put("beta", "foreign-project", ticket("foreign-project", "beta:bob", "casual", matchmaking.Version, now-5000, deadline))
	var candidates []string
	badIntent, cancelPeer, revokePeer := false, false, false
	var peerRevision string
	worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var payload struct {
			ID         string
			Candidates []string
			MatchSize  int
		}
		if err := json.Unmarshal(req.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		candidates = payload.Candidates
		ids := []string{}
		if len(candidates) == payload.MatchSize && slices.Contains(candidates, payload.ID) {
			ids = candidates
		}
		if badIntent {
			ids = []string{"alice", "foreign-scope"}
		}
		if revokePeer {
			revokeAccessRule(t, r, project, "charlie-queue", peerRevision)
		}
		if cancelPeer {
			state, err := storage.State(project, "matchmaking", "bob")
			if err != nil {
				t.Fatal(err)
			}
			state["status"] = "cancelled"
			put(project, "bob", state)
		}
		encoded, err := json.Marshal(map[string]any{"ticketIds": ids})
		if err != nil {
			t.Fatal(err)
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: encoded}
	}}
	installAccessTestPlugin(t, r, project, auth, authWorker)
	installAccessTestPlugin(t, r, project, matchmaking, worker)
	installAccessTestPlugin(t, r, project, accessManifest(t), &contractWorker{ready: true})
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, project, "auth-host", "host", auth, identity, "", true)
	route, exists := matchmaking.Route("matchmaking.player.match")
	if !exists || route.Auth != "user" {
		t.Fatal("missing player match route")
	}
	createAccessRule(t, r, project, "alice-match", "user:alpha:alice", matchmaking, route, "*", true)
	queueRoute, _ := matchmaking.Route("matchmaking.player.queue")
	for _, user := range []string{"alice", "bob", "charlie"} {
		if user != "alice" {
			digest := sha256.Sum256([]byte(user + "-token"))
			if err := storage.PutState(project, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": project, "username": user, "expiresAt": time.Now().Add(time.Hour).UnixMilli()}); err != nil {
				t.Fatal(err)
			}
			if err := storage.PutState(project, "auth.accounts", user, map[string]any{"username": user, "userId": project + ":" + user, "passwordHash": "$argon2id$fixture"}); err != nil {
				t.Fatal(err)
			}
		}
		revision := createAccessRule(t, r, project, user+"-queue", "user:alpha:"+user, matchmaking, queueRoute, user, true)
		if user == "charlie" {
			peerRevision = revision
		}
	}
	invoke := func(id string) (map[string]any, error) {
		t.Helper()
		match, ok := r.MatchHTTPRoute(project, "POST", "/matchmaking/player/match")
		if !ok {
			t.Fatal("missing HTTP match route")
		}
		body, _ := json.Marshal(map[string]any{"id": id, "candidates": []string{"foreign-scope", "old-version"}})
		response, err := r.InvokeHTTPRoute(project, match, body, "valid-session")
		if err != nil {
			return nil, err
		}
		var view map[string]any
		if !response.Success {
			t.Fatalf("worker failure: %+v", response)
		}
		if err := json.Unmarshal(response.Payload, &view); err != nil {
			t.Fatal(err)
		}
		if view["ticketIds"] != nil || view["players"] != nil || view["candidates"] != nil {
			t.Fatalf("private pairing data leaked: %+v", view)
		}
		return view, nil
	}
	view, err := invoke("alice")
	if err != nil || view["status"] != "queued" || !slices.Equal(candidates, []string{"alice"}) {
		t.Fatalf("incompatible ticket selected: %+v %v %v", view, candidates, err)
	}
	put(project, "bob", ticket("bob", "alpha:bob", "casual", matchmaking.Version, now-900, deadline))
	put(project, "charlie", ticket("charlie", "alpha:charlie", "casual", matchmaking.Version, now-800, deadline))
	if _, err := invoke("bob"); !errors.Is(err, plugin.ErrStoredResourceMissing) {
		t.Fatalf("foreign ticket paired: %v", err)
	}
	badIntent = true
	if _, err := invoke("alice"); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("forged worker pairing committed: %v", err)
	}
	badIntent = false
	cancelPeer = true
	if _, err := invoke("alice"); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale pairing committed: %v", err)
	}
	cancelPeer = false
	state, err := storage.State(project, "matchmaking", "alice")
	if err != nil || state["status"] != "queued" || state["matchId"] != nil {
		t.Fatalf("partial pairing committed: %+v %v", state, err)
	}
	revokePeer = true
	if _, err := invoke("alice"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("revoked peer paired: %v", err)
	}
	revokePeer = false
	state, err = storage.State(project, "matchmaking", "alice")
	if err != nil || state["status"] != "queued" || state["matchId"] != nil {
		t.Fatalf("partial pairing after revocation: %+v %v", state, err)
	}
	createAccessRule(t, r, project, "charlie-queue-restored", "user:alpha:charlie", matchmaking, queueRoute, "charlie", true)
	peerDigest := sha256.Sum256([]byte("charlie-token"))
	peerSession := func(expiresAt int64) {
		t.Helper()
		if err := storage.PutState(project, "auth.sessions", hex.EncodeToString(peerDigest[:]), map[string]any{"projectId": project, "username": "charlie", "expiresAt": expiresAt}); err != nil {
			t.Fatal(err)
		}
	}
	peerSession(now - 1)
	if _, err := invoke("alice"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("expired peer paired: %v", err)
	}
	peerSession(time.Now().Add(time.Hour).UnixMilli())
	if err := storage.PutState(project, "auth.accounts", "charlie", map[string]any{"username": "charlie", "userId": "alpha:charlie", "suspended": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("alice"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("suspended peer paired: %v", err)
	}
	if err := storage.PutState(project, "auth.accounts", "charlie", map[string]any{"username": "charlie", "userId": "alpha:charlie", "passwordHash": "$argon2id$fixture"}); err != nil {
		t.Fatal(err)
	}
	view, err = invoke("alice")
	if err != nil || view["status"] != "assigned" || !slices.Equal(candidates, []string{"alice", "charlie"}) {
		t.Fatalf("FIFO retry failed: %+v %v %v", view, candidates, err)
	}
	matchID, ok := view["matchId"].(string)
	if !ok || matchID == "" {
		t.Fatal("missing shared match ID")
	}
	for _, id := range []string{"alice", "charlie"} {
		state, err := storage.State(project, "matchmaking", id)
		if err != nil || state["status"] != "assigned" || state["matchId"] != matchID {
			t.Fatalf("ticket %s: %+v %v", id, state, err)
		}
	}
	match, err := storage.State(project, "matchmaking.matches", matchID)
	if err != nil || match["id"] != matchID || len(match["players"].([]any)) != 2 {
		t.Fatalf("missing match record: %+v %v", match, err)
	}
	view, err = invoke("alice")
	if err != nil || view["matchId"] != matchID || len(candidates) != 0 {
		t.Fatalf("assigned ticket retry: %+v %v", view, err)
	}

	roomCalls := 0
	workerRoom := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		roomCalls++
		var plan struct {
			ID      string
			Created bool
			Room    struct {
				ID      string
				MatchID string
				Members []string
			}
		}
		if err := json.Unmarshal(req.Payload, &plan); err != nil {
			t.Fatal(err)
		}
		if plan.ID != matchID || plan.Room.ID != matchID || plan.Room.MatchID != matchID ||
			!slices.Equal(plan.Room.Members, []string{"alpha:alice", "alpha:charlie"}) {
			t.Fatalf("untrusted room plan: %s", req.Payload)
		}
		if plan.Created {
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"created":true}`)}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"created":false}`)}
	}}
	installAccessTestPlugin(t, r, project, rooms, workerRoom)
	roomRoute, ok := rooms.Route("rooms.player.provision")
	if !ok || roomRoute.Auth != "user" {
		t.Fatal("missing player room provision route")
	}
	createAccessRule(t, r, project, "alice-room", "user:alpha:alice", rooms, roomRoute, matchID, true)
	provision := func() error {
		t.Helper()
		route, ok := r.MatchHTTPRoute(project, "POST", "/rooms/player/provision")
		if !ok {
			t.Fatal("missing room provision HTTP route")
		}
		body, _ := json.Marshal(map[string]any{"id": matchID, "members": []string{"alpha:intruder"}})
		result, err := r.InvokeHTTPRoute(project, route, body, "valid-session")
		if err == nil && !result.Success {
			t.Fatalf("worker failed: %+v", result)
		}
		return err
	}
	if err := provision(); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("room created without peer grant: %v", err)
	}
	if got, err := storage.State(project, "rooms", matchID); err != nil || got != nil {
		t.Fatalf("room committed without consent: %+v %v", got, err)
	}
	createAccessRule(t, r, project, "charlie-room", "user:alpha:charlie", rooms, roomRoute, matchID, true)
	if err := provision(); err != nil {
		t.Fatal(err)
	}
	room, err := storage.State(project, "rooms", matchID)
	if err != nil || room["matchId"] != matchID || !slices.Equal(room["members"].([]any), []any{"alpha:alice", "alpha:charlie"}) {
		t.Fatalf("invalid room membership: %+v %v", room, err)
	}
	if err := provision(); err != nil {
		t.Fatalf("idempotent room retry: %v", err)
	}
	roomAfterRetry, err := storage.State(project, "rooms", matchID)
	if err != nil || roomAfterRetry["matchId"] != matchID || !slices.Equal(roomAfterRetry["members"].([]any), []any{"alpha:alice", "alpha:charlie"}) {
		t.Fatalf("retry changed room: %+v %v", roomAfterRetry, err)
	}
	if roomCalls < 2 {
		t.Fatalf("room worker calls: %d", roomCalls)
	}
	closeDuringStart := false
	unexpectedSnapshotEvent := false
	arenaWorker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var input struct {
			RoomID   string
			Players  []string
			Snapshot json.RawMessage `json:"_brainArena"`
		}
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			t.Fatal(err)
		}
		if input.RoomID != matchID {
			t.Fatalf("incorrect room: %s", req.Payload)
		}
		if req.Operation == "arena.player.start" && !slices.Equal(input.Players, []string{"alpha:alice", "alpha:charlie"}) {
			t.Fatalf("forged arena roster: %s", req.Payload)
		}
		if closeDuringStart {
			closed := map[string]any{}
			for key, value := range room {
				closed[key] = value
			}
			closed["closed"] = true
			if err := storage.PutState(project, "rooms", matchID, closed); err != nil {
				t.Fatal(err)
			}
		}
		if req.Operation == "arena.player.snapshot" && unexpectedSnapshotEvent {
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Observations: []plugin.ObservationIntent{{Event: "started", Payload: []byte(`{"roomId":"match","playerCount":2}`)}}}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"state":"active"}`)}
	}}
	installAccessTestPlugin(t, r, project, arena, arenaWorker)
	startRoute, ok := arena.Route("arena.player.start")
	if !ok || startRoute.Auth != "user" {
		t.Fatal("missing player arena start route")
	}
	createAccessRule(t, r, project, "alice-arena-start", "user:alpha:alice", arena, startRoute, matchID, true)
	arenaInvoke := func(action, body string) error {
		t.Helper()
		route, ok := r.MatchHTTPRoute(project, "POST", "/arena/"+matchID+"/"+action)
		if !ok {
			t.Fatalf("missing arena %s route", action)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatal(err)
		}
		payload["roomId"] = matchID
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		result, err := r.InvokeHTTPRoute(project, route, encoded, "valid-session")
		if err == nil && !result.Success {
			t.Fatalf("arena worker failed: %+v", result)
		}
		return err
	}
	const startBody = `{"players":["alpha:intruder","alpha:other"]}`
	if err := arenaInvoke("start", startBody); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("started without peer permission: %v", err)
	}
	createAccessRule(t, r, project, "charlie-arena-start", "user:alpha:charlie", arena, startRoute, matchID, true)
	closeDuringStart = true
	if err := arenaInvoke("start", startBody); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale room start: %v", err)
	}
	closeDuringStart = false
	if got, err := storage.State(project, "arena", matchID); err != nil || got != nil {
		t.Fatalf("arena committed on failed start: %+v %v", got, err)
	}
	if err := storage.PutState(project, "rooms", matchID, room); err != nil {
		t.Fatal(err)
	}
	if err := arenaInvoke("start", startBody); err != nil {
		t.Fatal(err)
	}
	started, err := storage.State(project, "arena", matchID)
	if err != nil || started["matchId"] != matchID || !slices.Equal(started["players"].([]any), []any{"alpha:alice", "alpha:charlie"}) {
		t.Fatalf("wrong arena: %+v %v", started, err)
	}
	connectRoute, _ := arena.Route("arena.connect")
	inputRoute, _ := arena.Route("arena.player.input")
	createAccessRule(t, r, project, "alice-arena-connect", "user:alpha:alice", arena, connectRoute, matchID, true)
	createAccessRule(t, r, project, "alice-arena-input", "user:alpha:alice", arena, inputRoute, matchID, true)
	if err := arenaInvoke("connect", "{}"); err != nil {
		t.Fatal(err)
	}
	if err := arenaInvoke("input", `{"sequence":1,"payload":{}}`); err != nil {
		t.Fatal(err)
	}
	if err := arenaInvoke("start", "{}"); err != nil {
		t.Fatalf("idempotent arena startup: %v", err)
	}
	started, err = storage.State(project, "arena", matchID)
	if err != nil || started["sequences"].(map[string]any)["alpha:alice"] != float64(1) {
		t.Fatalf("arena retry reset sequence: %+v %v", started, err)
	}
	snapshotRoute, ok := arena.Route("arena.player.snapshot")
	if !ok || snapshotRoute.Auth != "user" || snapshotRoute.Capability != "arena.snapshot" {
		t.Fatal("missing player snapshot route")
	}
	if err := arenaInvoke("snapshot", "{}"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("snapshot without exact grant: %v", err)
	}
	snapshotRevision := createAccessRule(t, r, project, "alice-arena-snapshot", "user:alpha:alice", arena, snapshotRoute, matchID, true)
	if err := arenaInvoke("snapshot", "{}"); err != nil {
		t.Fatal(err)
	}
	unexpectedSnapshotEvent = true
	if err := arenaInvoke("snapshot", "{}"); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("snapshot published an event: %v", err)
	}
	unexpectedSnapshotEvent = false
	closeDuringStart = true
	if err := arenaInvoke("snapshot", "{}"); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale snapshot after concurrent closure: %v", err)
	}
	closeDuringStart = false
	if err := storage.PutState(project, "rooms", matchID, room); err != nil {
		t.Fatal(err)
	}
	started["state"] = "finished"
	started["result"] = map[string]any{"winnerIds": []string{"alpha:alice"}, "completedAt": "2026-01-01T00:00:00Z"}
	if err := storage.PutState(project, "arena", matchID, started); err != nil {
		t.Fatal(err)
	}
	if err := arenaInvoke("snapshot", "{}"); err != nil {
		t.Fatalf("terminal player snapshot: %v", err)
	}
	revokeAccessRule(t, r, project, "alice-arena-snapshot", snapshotRevision)
	if err := arenaInvoke("snapshot", "{}"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("revoked snapshot: %v", err)
	}
	createAccessRule(t, r, project, "alice-arena-snapshot-restored", "user:alpha:alice", arena, snapshotRoute, matchID, true)
	started["state"] = "active"
	delete(started, "result")
	if err := storage.PutState(project, "arena", matchID, started); err != nil {
		t.Fatal(err)
	}
	room["closed"] = true
	if err := storage.PutState(project, "rooms", matchID, room); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "connect", "input", "snapshot"} {
		if err := arenaInvoke(action, `{"sequence":2}`); !errors.Is(err, plugin.ErrRoomClosed) {
			t.Fatalf("closed room accepted arena %s: %v", action, err)
		}
	}
	if err := provision(); !errors.Is(err, plugin.ErrRoomClosed) {
		t.Fatalf("closed room reopened: %v", err)
	}
}
