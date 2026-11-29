package plugin_test

import (
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/plugin"
)

func TestMatchedGameStorageFencesRevisionAndRoom(t *testing.T) {
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	games, err := plugin.LoadManifest("../../plugins/games/plugin.yaml")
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
	const roomID = "match-1"
	r, storage := accessRegistry(t, auth, games, rooms, arena)
	seedVerifiedSession(t, storage, project)
	players := []string{"alpha:alice", "alpha:bob"}
	room := map[string]any{"id": roomID, "matchId": roomID, "members": players, "maxPlayers": 2, "closed": false}
	put := func(namespace string, state map[string]any) {
		t.Helper()
		if err := storage.PutState(project, namespace, roomID, state); err != nil {
			t.Fatal(err)
		}
	}
	put("rooms", room)
	put("arena", map[string]any{"matchId": roomID, "state": "active", "players": players, "sequences": map[string]any{}})
	installAccessTestPlugin(t, r, project, auth, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"userId":"alpha:alice"}`)}
	}})
	installAccessTestPlugin(t, r, project, rooms, &contractWorker{ready: true})
	installAccessTestPlugin(t, r, project, arena, &contractWorker{ready: true})
	closeRoom := false
	badRevision := false
	calls := 0
	installAccessTestPlugin(t, r, project, games, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		var input struct {
			RoomID string
			Game   json.RawMessage `json:"_brainGame"`
		}
		if err := json.Unmarshal(req.Payload, &input); err != nil || input.RoomID != roomID {
			t.Fatalf("bad prepared request: %s %v", req.Payload, err)
		}
		record := map[string]any{}
		if string(input.Game) == "null" {
			record = map[string]any{"projectId": project, "roomId": roomID, "pluginVersion": req.Version, "players": players, "revision": 0, "game": map[string]any{"board": []any{nil, nil, nil, nil, nil, nil, nil, nil, nil}, "status": "active", "turn": players[0], "winnerId": nil, "draw": false}}
		} else if err := json.Unmarshal(input.Game, &record); err != nil {
			t.Fatal(err)
		}
		if req.Operation == "games.player.move" {
			record["revision"] = float64(1)
			record["game"].(map[string]any)["board"].([]any)[0] = "X"
			record["game"].(map[string]any)["turn"] = players[1]
		}
		if badRevision {
			record["revision"] = 9
		}
		if closeRoom {
			room["closed"] = true
			put("rooms", room)
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: encoded}
	}})
	installAccessTestPlugin(t, r, project, accessManifest(t), &contractWorker{ready: true})
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, project, "auth-host", "host", auth, identity, "", true)
	for _, action := range []string{"start", "move", "snapshot"} {
		route, ok := games.Route("games.player." + action)
		if !ok || route.Auth != "user" {
			t.Fatalf("missing game route %s", action)
		}
		createAccessRule(t, r, project, "game-"+action, "user:alpha:alice", games, route, roomID, true)
	}
	invoke := func(action, body string) error {
		t.Helper()
		route, ok := r.MatchHTTPRoute(project, "POST", "/games/tic-tac-toe/"+roomID+"/"+action)
		if !ok {
			t.Fatalf("missing game HTTP route %s", action)
		}
		response, err := r.InvokeHTTPRoute(project, route, []byte(body), "valid-session")
		if err == nil && !response.Success {
			t.Fatalf("worker failure: %+v", response)
		}
		return err
	}
	if err := invoke("start", `{"roomId":"match-1","players":["forged"]}`); err != nil {
		t.Fatal(err)
	}
	const move = `{"roomId":"match-1","cell":0,"expectedRevision":0}`
	badRevision = true
	if err := invoke("move", move); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("forged revision committed: %v", err)
	}
	badRevision = false
	closeRoom = true
	if err := invoke("move", move); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale room accepted move: %v", err)
	}
	closeRoom = false
	room["closed"] = false
	put("rooms", room)
	if err := invoke("move", move); err != nil {
		t.Fatal(err)
	}
	before := calls
	if err := invoke("move", move); !errors.Is(err, plugin.ErrModelConflict) || calls != before {
		t.Fatalf("stale revision reached worker: %v", err)
	}
	if err := invoke("snapshot", `{"roomId":"match-1"}`); err != nil {
		t.Fatal(err)
	}
	if err := invoke("start", `{"roomId":"match-1"}`); err != nil {
		t.Fatal(err)
	}
	state, err := storage.State(project, "games.tic-tac-toe", roomID)
	if err != nil || state["revision"] != float64(1) {
		t.Fatalf("incorrect durable revision: %+v %v", state, err)
	}
}
