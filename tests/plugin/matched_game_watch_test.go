package plugin_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"brain/internal/plugin"
	"brain/internal/project"

	"github.com/coder/websocket"
)

func TestMatchedGameWatchDeliversCommittedRevisionToTwoSessions(t *testing.T) {
	manifests := map[string]plugin.Manifest{}
	for _, id := range []string{"auth", "rooms", "arena", "games"} {
		m, err := plugin.LoadManifest("../../plugins/" + id + "/plugin.yaml")
		if err != nil {
			t.Fatal(err)
		}
		manifests[id] = m
	}
	const projectID = "alpha"
	const roomID = "match-1"
	r, storage := accessRegistry(t, manifests["auth"], manifests["rooms"], manifests["arena"], manifests["games"])
	seedVerifiedSession(t, storage, projectID)
	digest := sha256.Sum256([]byte("bob-token"))
	if err := storage.PutState(projectID, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": projectID, "username": "bob", "expiresAt": time.Now().Add(time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := storage.PutState(projectID, "auth.accounts", "bob", map[string]any{"username": "bob", "userId": "alpha:bob", "passwordHash": "$argon2id$fixture"}); err != nil {
		t.Fatal(err)
	}
	players := []string{"alpha:alice", "alpha:bob"}
	for namespace, state := range map[string]map[string]any{
		"rooms": {"id": roomID, "matchId": roomID, "members": players, "maxPlayers": 2, "closed": false},
		"arena": {"matchId": roomID, "state": "active", "players": players, "sequences": map[string]any{}},
	} {
		if err := storage.PutState(projectID, namespace, roomID, state); err != nil {
			t.Fatal(err)
		}
	}
	installAccessTestPlugin(t, r, projectID, manifests["auth"], &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var input struct{ Token string }
		_ = json.Unmarshal(req.Payload, &input)
		user := "alpha:alice"
		if input.Token == "bob-token" {
			user = "alpha:bob"
		} else if input.Token != "valid-session" {
			return plugin.WorkerResponse{Protocol: req.Protocol, ErrorCode: "invalid session"}
		}
		payload, _ := json.Marshal(map[string]string{"userId": user})
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}})
	for _, id := range []string{"rooms", "arena"} {
		installAccessTestPlugin(t, r, projectID, manifests[id], &contractWorker{ready: true})
	}
	games := manifests["games"]
	// The production Games worker's board rules are covered separately.
	// This fixture verifies real socket transport and durable host fencing.
	installAccessTestPlugin(t, r, projectID, games, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var input struct {
			Game json.RawMessage `json:"_brainGame"`
			Cell int             `json:"cell"`
		}
		if json.Unmarshal(req.Payload, &input) != nil {
			return plugin.WorkerResponse{Protocol: req.Protocol, ErrorCode: "bad input"}
		}
		var record map[string]any
		if string(input.Game) == "null" {
			record = map[string]any{"projectId": projectID, "roomId": roomID, "pluginVersion": req.Version, "players": players, "revision": 0, "game": map[string]any{"board": make([]any, 9), "turn": players[0], "status": "active", "winnerId": nil, "draw": false}}
		} else if json.Unmarshal(input.Game, &record) != nil {
			return plugin.WorkerResponse{Protocol: req.Protocol, ErrorCode: "bad game"}
		}
		if req.Operation == "games.player.move" {
			game := record["game"].(map[string]any)
			board := game["board"].([]any)
			actor := req.HostContext.Auth.Caller.ID
			if game["turn"] != actor || input.Cell < 0 || input.Cell > 8 || board[input.Cell] != nil {
				return plugin.WorkerResponse{Protocol: req.Protocol, ErrorCode: "invalid move"}
			}
			if actor == players[0] {
				board[input.Cell], game["turn"] = "X", players[1]
			} else {
				board[input.Cell], game["turn"] = "O", players[0]
			}
			record["revision"] = record["revision"].(float64) + 1
		}
		payload, _ := json.Marshal(record)
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}})
	installAccessTestPlugin(t, r, projectID, accessManifest(t), &contractWorker{ready: true})
	auth := manifests["auth"]
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, projectID, "auth-host", "host", auth, identity, "", true)
	var bobWatchRevision string
	for _, player := range []string{"alice", "bob"} {
		for _, action := range []string{"start", "move", "connect", "watch"} {
			route, ok := games.Route("games.player." + action)
			if !ok {
				t.Fatalf("missing route %s", action)
			}
			revision := createAccessRule(t, r, projectID, player+"-"+action, "user:alpha:"+player, games, route, roomID, true)
			if player == "bob" && action == "watch" {
				bobWatchRevision = revision
			}
		}
	}
	invoke := func(action, token, body string) plugin.WorkerResponse {
		t.Helper()
		route, ok := r.MatchHTTPRoute(projectID, http.MethodPost, "/games/tic-tac-toe/"+roomID+"/"+action)
		if !ok {
			t.Fatalf("missing game route %s", action)
		}
		response, err := r.InvokeHTTPRoute(projectID, route, []byte(body), token)
		if err != nil || !response.Success {
			t.Fatalf("game invocation %s: %+v %v", action, response, err)
		}
		return response
	}
	invoke("start", "valid-session", `{"roomId":"match-1"}`)
	gateway := plugin.NewWebSocketGateway(r)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := project.WithProject(req.Context(), project.Project{ID: projectID, Active: true})
		gateway.ServeHTTP(w, req.WithContext(ctx))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	watch := func(token string) *websocket.Conn {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/alpha/ws", strings.NewReader(`{"path":"/games/tic-tac-toe/match-1/watch"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", server.URL)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var ticket struct{ Ticket string }
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&ticket) != nil || ticket.Ticket == "" {
			t.Fatalf("watch ticket denied: %d", resp.StatusCode)
		}
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/alpha/ws", &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{server.URL}}, Subprotocols: []string{"brain.v1", "ticket." + ticket.Ticket},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		return conn
	}
	read := func(conn *websocket.Conn, revision int, expected []byte) {
		t.Helper()
		readCtx, done := context.WithTimeout(ctx, 4*time.Second)
		defer done()
		kind, data, err := conn.Read(readCtx)
		var view struct{ Revision int }
		if err != nil || kind != websocket.MessageText || json.Unmarshal(data, &view) != nil || view.Revision != revision ||
			(expected != nil && string(data) != string(expected)) {
			t.Fatalf("watch revision %d: %s %v", revision, data, err)
		}
	}
	alice, bob := watch("valid-session"), watch("bob-token")
	read(alice, 0, nil)
	read(bob, 0, nil)
	first := invoke("move", "valid-session", `{"roomId":"match-1","cell":0,"expectedRevision":0}`)
	read(alice, 1, first.Payload)
	read(bob, 1, first.Payload)
	revokeAccessRule(t, r, projectID, "bob-watch", bobWatchRevision)
	second := invoke("move", "bob-token", `{"roomId":"match-1","cell":4,"expectedRevision":1}`)
	read(alice, 2, second.Payload)
	if _, _, err := bob.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("revoked watcher received a new snapshot: %v", err)
	}
	if err := alice.CloseNow(); err != nil {
		t.Fatal(err)
	}
	reconnected := watch("valid-session")
	read(reconnected, 2, second.Payload)
	_ = reconnected.CloseNow()
}
