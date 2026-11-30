package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
	projectpkg "brain/internal/project"

	"github.com/coder/websocket"
)

func TestMatchedGameStorageFencesRevisionAndRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		draw bool
	}{{"win", false}, {"draw", true}} {
		t.Run(tc.name, func(t *testing.T) {
			verifyMatchedGameCompletion(t, tc.draw)
		})
	}
}

func verifyMatchedGameCompletion(t *testing.T, draw bool) {
	t.Helper()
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
	const observationCapability = "observe.games.finished"
	sink, err := plugin.LoadManifest("../../plugins/analytics/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "matched-game.sqlite")
	r, storage := accessRegistryAtPath(t, path, auth, games, rooms, arena, sink)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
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
	terminal := false
	foreignWinner := false
	eventMode := ""
	calls := 0
	delivered := 0
	installAccessTestPlugin(t, r, project, sink, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var event plugin.Observation
		if err := json.Unmarshal(req.Payload, &event); err != nil || event.ProjectID != project || event.PluginID != games.ID || event.Event != "finished" {
			t.Fatalf("invalid completion observation: %+v %v", event, err)
		}
		delivered++
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true}
	}})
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
			// A worker cannot forge or truncate the host-owned command history.
			record["history"] = map[string]any{"fromRevision": 0, "moves": []any{}}
			record["revision"] = float64(1)
			record["game"].(map[string]any)["board"].([]any)[0] = "X"
			record["game"].(map[string]any)["turn"] = players[1]
		}
		if terminal && req.Operation == "games.player.move" {
			record["revision"] = float64(2)
			game := record["game"].(map[string]any)
			game["status"], game["draw"] = "finished", draw
			game["winnerId"] = players[0]
			if draw {
				game["winnerId"] = nil
			}
			if foreignWinner {
				game["winnerId"] = "beta:outsider"
			}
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
		var observations []plugin.ObservationIntent
		if (terminal && req.Operation == "games.player.move" && eventMode != "missing") || eventMode == "early" {
			winnerCount := 1
			if draw {
				winnerCount = 0
			}
			fields := map[string]any{"roomId": roomID, "revision": record["revision"], "winnerCount": winnerCount, "draw": draw}
			if eventMode == "forged" {
				fields["roomId"] = "other-room"
			}
			payload, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			intent := plugin.ObservationIntent{Event: "finished", Payload: payload}
			observations = append(observations, intent)
			if eventMode == "duplicate" {
				observations = append(observations, intent)
			}
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: encoded, Observations: observations}
	}})
	installAccessTestPlugin(t, r, project, accessManifest(t), &contractWorker{ready: true})
	createAccessRule(t, r, project, "game-observer", "plugin:"+games.ID+"@"+games.Version, sink, plugin.Route{Operation: "@observe/games/finished", Capability: observationCapability}, "games.finished", true)
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, project, "auth-host", "host", auth, identity, "", true)
	for _, action := range []string{"start", "move", "snapshot", "connect", "watch"} {
		route, ok := games.Route("games.player." + action)
		if !ok || route.Auth != "user" {
			t.Fatalf("missing game route %s", action)
		}
		if (action == "move" || action == "snapshot" || action == "watch") && route.WebSocketAdmission != "games.player.connect" {
			t.Fatalf("missing socket admission for %s", action)
		}
		createAccessRule(t, r, project, "game-"+action, "user:alpha:alice", games, route, roomID, true)
	}
	var lastResponse []byte
	invoke := func(action, body string) error {
		t.Helper()
		route, ok := r.MatchHTTPRoute(project, "POST", "/games/tic-tac-toe/"+roomID+"/"+action)
		if !ok {
			t.Fatalf("missing game HTTP route %s", action)
		}
		response, err := r.InvokeHTTPRoute(project, route, []byte(body), "valid-session")
		if err == nil {
			if !response.Success {
				t.Fatalf("worker failure: %+v", response)
			}
			lastResponse = response.Payload
		}
		return err
	}
	assertHistory := func(raw []byte, from int, revisions, cells []int) {
		t.Helper()
		var result struct {
			History struct {
				FromRevision int `json:"fromRevision"`
				Moves        []struct {
					Revision int    `json:"revision"`
					PlayerID string `json:"playerId"`
					Cell     int    `json:"cell"`
				} `json:"moves"`
			} `json:"history"`
		}
		if err := json.Unmarshal(raw, &result); err != nil || result.History.FromRevision != from || result.History.Moves == nil || len(result.History.Moves) != len(revisions) {
			t.Fatalf("invalid history: %s %v", raw, err)
		}
		for i, move := range result.History.Moves {
			if move.Revision != revisions[i] || move.Cell != cells[i] || move.PlayerID != players[0] {
				t.Fatalf("invalid committed command: %+v", move)
			}
		}
	}
	if err := invoke("connect", `{"roomId":"match-1"}`); !errors.Is(err, plugin.ErrStoredResourceMissing) {
		t.Fatalf("uninitialized game admitted socket: %v", err)
	}
	if err := invoke("start", `{"roomId":"match-1","players":["forged"],"history":{"fromRevision":9,"moves":[]}}`); err != nil {
		t.Fatal(err)
	}
	assertHistory(lastResponse, 0, nil, nil)
	if err := invoke("connect", `{"roomId":"match-1"}`); err != nil || string(lastResponse) != `{"admitted":true}` {
		t.Fatalf("socket admission: %s %v", lastResponse, err)
	}
	const move = `{"roomId":"match-1","cell":0,"expectedRevision":0}`
	eventMode = "early"
	if err := invoke("move", move); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("nonterminal observation accepted: %v", err)
	}
	eventMode = ""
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
	assertHistory(lastResponse, 0, []int{0}, []int{0})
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
	assertHistory(lastResponse, 0, []int{0}, []int{0})
	// Simulate a pre-history game in the draw fixture. Snapshot recovery
	// preserves the current board and reports the missing prefix explicitly.
	if draw {
		delete(state, "history")
		put("games.tic-tac-toe", state)
		if err := invoke("snapshot", `{"roomId":"match-1"}`); err != nil {
			t.Fatal(err)
		}
		assertHistory(lastResponse, 1, nil, nil)
	}
	arenaState, err := storage.State(project, "arena", roomID)
	if err != nil || arenaState["gameMode"] != "tic-tac-toe" || arenaState["state"] != "active" {
		t.Fatalf("game ownership missing: %+v %v", arenaState, err)
	}
	resultRoute, _ := arena.Route("arena.result")
	createAccessRule(t, r, project, "operator-result", "operator:root", arena, resultRoute, roomID, true)
	if _, err := r.InvokeAsOperator(plugin.WorkerRequest{Protocol: 1, ProjectID: project, PluginID: arena.ID, Version: arena.Version, Operation: "arena.result", Payload: []byte(`{"roomId":"match-1","winnerIds":["alpha:bob"],"completedAt":"2026-01-01T00:00:00Z"}`)}, "root"); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("operator overwrote game-owned result: %v", err)
	}
	terminal = true
	const finalMove = `{"roomId":"match-1","cell":1,"expectedRevision":1}`
	for _, mode := range []string{"missing", "forged", "duplicate"} {
		eventMode = mode
		if err := invoke("move", finalMove); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
			t.Fatalf("%s completion observation accepted: %v", mode, err)
		}
	}
	eventMode = ""
	foreignWinner = true
	if err := invoke("move", finalMove); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("foreign winner committed: %v", err)
	}
	foreignWinner = false
	closeRoom = true
	if err := invoke("move", finalMove); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale final move committed: %v", err)
	}
	closeRoom = false
	room["closed"] = false
	put("rooms", room)
	after, err := storage.State(project, "arena", roomID)
	if err != nil || after["state"] != "active" || after["result"] != nil {
		t.Fatalf("partial arena completion: %+v %v", after, err)
	}
	if n, err := r.DrainObservations(time.Now().Add(time.Second), 10); err != nil || n != 0 {
		t.Fatalf("rejected moves queued observations: %d %v", n, err)
	}
	if _, err := db.Exec("CREATE TRIGGER reject_game_completion BEFORE INSERT ON plugin_observation_queue BEGIN SELECT RAISE(ABORT,'test queue failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := invoke("move", finalMove); err == nil {
		t.Fatal("terminal move committed despite broken outbox")
	}
	state, err = storage.State(project, "games.tic-tac-toe", roomID)
	if err != nil || state["revision"] != float64(1) {
		t.Fatalf("game escaped rollback: %+v %v", state, err)
	}
	after, err = storage.State(project, "arena", roomID)
	if err != nil || after["state"] != "active" || after["result"] != nil {
		t.Fatalf("arena escaped rollback: %+v %v", after, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_game_completion"); err != nil {
		t.Fatal(err)
	}
	if err := invoke("move", finalMove); err != nil {
		t.Fatal(err)
	}
	after, err = storage.State(project, "arena", roomID)
	if err != nil || after["state"] != "finished" {
		t.Fatalf("arena not finished: %+v %v", after, err)
	}
	result := after["result"].(map[string]any)
	winners := result["winnerIds"].([]any)
	if draw {
		if result["draw"] != true || len(winners) != 0 {
			t.Fatalf("invalid draw: %+v", result)
		}
	} else if result["draw"] != nil || len(winners) != 1 || winners[0] != players[0] {
		t.Fatalf("invalid win: %+v", result)
	}
	if err := invoke("snapshot", `{"roomId":"match-1"}`); err != nil {
		t.Fatal(err)
	}
	if draw {
		assertHistory(lastResponse, 1, []int{1}, []int{1})
	} else {
		assertHistory(lastResponse, 0, []int{0, 1}, []int{0, 1})
	}
	if err := invoke("move", finalMove); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("terminal move admitted: %v", err)
	}
	if n, err := r.DrainObservations(time.Now().Add(time.Second), 10); err != nil || n != 1 || delivered != 1 {
		t.Fatalf("completion delivery: %d, calls=%d, %v", n, delivered, err)
	}
	receipts, err := storage.ObservationReceipts(project, sink.ID, 10)
	if err != nil || len(receipts) != 1 || receipts[0].Event != "finished" {
		t.Fatalf("completion receipts: %+v %v", receipts, err)
	}
	var fields map[string]any
	if err := json.Unmarshal(receipts[0].Payload, &fields); err != nil || fields["roomId"] != roomID || fields["revision"] != float64(2) || fields["draw"] != draw || fields["winnerCount"] != float64(len(winners)) {
		t.Fatalf("completion receipt payload: %+v %v", fields, err)
	}
	history, err := storage.State(project, "analytics", "events")
	if err != nil {
		t.Fatal(err)
	}
	events, ok := history["events"].([]any)
	if !ok || len(events) != 1 {
		t.Fatalf("completion not captured in analytics history: %+v", history)
	}
	captured, ok := events[0].(map[string]any)
	if !ok || captured["name"] != "games.finished" || captured["observationId"] != receipts[0].ID || captured["projectId"] != project {
		t.Fatalf("invalid analytics event: %+v", captured)
	}
	if n, err := r.DrainObservations(time.Now().Add(2*time.Second), 10); err != nil || n != 0 || delivered != 1 {
		t.Fatalf("completion replayed after acknowledgment: %d, calls=%d, %v", n, delivered, err)
	}
	// The production ticket and socket transport can recover a terminal game
	// with a new connection, without changing its durable result.
	assertMatchedGameSocketSnapshot(t, r, project, roomID, lastResponse, false)
	assertMatchedGameSocketSnapshot(t, r, project, roomID, lastResponse, true)
}

func assertMatchedGameSocketSnapshot(t *testing.T, r *plugin.Registry, projectID, roomID string, expected []byte, watch bool) {
	t.Helper()
	gateway := plugin.NewWebSocketGateway(r)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := projectpkg.WithProject(req.Context(), projectpkg.Project{ID: projectID, Active: true})
		gateway.ServeHTTP(w, req.WithContext(ctx))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	action := "snapshot"
	if watch {
		action = "watch"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/"+projectID+"/ws", strings.NewReader(`{"path":"/games/tic-tac-toe/`+roomID+`/`+action+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("Origin", server.URL)
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var ticket struct{ Ticket string }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&ticket) != nil || ticket.Ticket == "" {
		t.Fatalf("game snapshot ticket denied: %d", resp.StatusCode)
	}
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/"+projectID+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{server.URL}}, Subprotocols: []string{"brain.v1", "ticket." + ticket.Ticket},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if !watch {
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	kind, data, err := conn.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(data) != string(expected) {
		t.Fatalf("socket snapshot mismatch: %s %v", data, err)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"roomId":"other-room"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("socket accepted resource override: %v", err)
	}
}
