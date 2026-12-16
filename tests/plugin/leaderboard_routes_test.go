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

func TestLeaderboardRoutesFenceProjectAndSession(t *testing.T) {
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	leaderboards, err := plugin.LoadManifest("../../plugins/leaderboards/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, storage := accessRegistry(t, auth, leaderboards)
	token := "alice-token"
	digest := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(digest[:])
	session := func(project string, expires time.Time) map[string]any {
		return map[string]any{"projectId": project, "username": "alice", "expiresAt": expires.UnixMilli()}
	}
	authWorker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		payload, _ := json.Marshal(map[string]string{"userId": req.ProjectID + ":alice"})
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}}
	calls := 0
	revokeSession, compete := false, false
	worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		var input struct {
			LeagueID string         `json:"leagueId"`
			Name     string         `json:"name"`
			Score    int            `json:"score"`
			State    map[string]any `json:"_brainLeague"`
		}
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			t.Fatal(err)
		}
		if req.HostContext == nil || input.LeagueID != "gold" {
			t.Fatalf("missing trusted invocation context: %s", req.Payload)
		}
		result := map[string]any{"leagueId": input.LeagueID}
		envelope := map[string]any{"result": result}
		switch req.Operation {
		case "leaderboards.create":
			if input.State != nil || req.HostContext.Auth.Caller.Kind != "operator" {
				t.Fatal("invalid league creation context")
			}
			envelope["state"] = map[string]any{"projectId": req.ProjectID, "leagueId": input.LeagueID, "name": input.Name, "scores": []any{}}
		case "leaderboards.score":
			if input.State["projectId"] != req.ProjectID || req.HostContext.Auth.Caller.ID != req.ProjectID+":alice" {
				t.Fatal("foreign snapshot or caller reached worker")
			}
			if compete {
				if err := storage.PutState(req.ProjectID, "leaderboards", "gold", map[string]any{"projectId": req.ProjectID, "leagueId": "gold", "name": "Competing", "scores": []any{}}); err != nil {
					t.Fatal(err)
				}
			}
			if revokeSession {
				if err := storage.PutState(req.ProjectID, "auth.sessions", key, session(req.ProjectID, time.Now().Add(-time.Hour))); err != nil {
					t.Fatal(err)
				}
			}
			input.State["scores"] = []any{map[string]any{"userId": req.HostContext.Auth.Caller.ID, "score": input.Score}}
			envelope["state"] = input.State
			result["score"] = input.Score
		case "leaderboards.read", "leaderboards.inspect":
			if input.State["projectId"] != req.ProjectID {
				t.Fatal("foreign league snapshot reached read worker")
			}
			result["name"] = input.State["name"]
		default:
			t.Fatalf("unexpected operation: %s", req.Operation)
		}
		payload, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}}
	for _, project := range []string{"alpha", "beta"} {
		if err := storage.PutState(project, "auth.sessions", key, session(project, time.Now().Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		if err := storage.PutState(project, "auth.accounts", "alice", map[string]any{"username": "alice", "userId": project + ":alice", "passwordHash": "$argon2id$fixture"}); err != nil {
			t.Fatal(err)
		}
		installAccessTestPlugin(t, r, project, auth, authWorker)
		installAccessTestPlugin(t, r, project, leaderboards, worker)
		installAccessTestPlugin(t, r, project, accessManifest(t), &contractWorker{ready: true})
		identity, _ := auth.Route("auth.identity")
		createAccessRule(t, r, project, "auth-host", "host", auth, identity, "", true)
		for _, action := range []string{"create", "inspect", "score", "read"} {
			route, exists := leaderboards.Route("leaderboards." + action)
			if !exists {
				t.Fatal("missing route " + action)
			}
			principal := "operator:root"
			if action == "score" || action == "read" {
				principal = "user:" + project + ":alice"
			}
			createAccessRule(t, r, project, "league-"+action, principal, leaderboards, route, "gold", true)
		}
	}
	create := func(project, name string) (plugin.WorkerResponse, error) {
		payload, _ := json.Marshal(map[string]string{"leagueId": "gold", "name": name})
		return r.InvokeAsOperator(plugin.WorkerRequest{Protocol: 1, ProjectID: project, PluginID: leaderboards.ID, Version: leaderboards.Version, Operation: "leaderboards.create", Payload: payload}, "root")
	}
	invoke := func(project, method, path, body, credential string) (plugin.WorkerResponse, error) {
		t.Helper()
		match, exists := r.MatchHTTPRoute(project, method, path)
		if !exists {
			t.Fatalf("missing route %s %s", method, path)
		}
		return r.InvokeHTTPRoute(project, match, []byte(body), credential)
	}
	const scorePath = "/leaderboards/leagues/gold/score"
	const readPath = "/leaderboards/leagues/gold"
	for _, project := range []string{"alpha", "beta"} {
		if response, err := create(project, project+" Gold"); err != nil || !response.Success || strings.Contains(string(response.Payload), "state") {
			t.Fatalf("create %s: %+v %v", project, response, err)
		}
	}
	if _, err := create("alpha", "Duplicate"); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("duplicate league: %v", err)
	}
	before := calls
	for _, body := range []string{
		`{"leagueId":"gold","score":20,"userId":"alpha:bob"}`,
		`{"leagueId":"gold","score":20,"_brainLeague":null}`,
		`{"leagueId":"gold","score":20,"projectId":"beta"}`,
	} {
		if _, err := invoke("alpha", "PUT", scorePath, body, token); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
			t.Fatalf("spoof accepted: %s %v", body, err)
		}
	}
	if _, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":20}`, ""); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("anonymous score accepted: %v", err)
	}
	if calls != before {
		t.Fatal("untrusted request reached league worker")
	}
	if response, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":20}`, token); err != nil || !response.Success || strings.Contains(string(response.Payload), "state") {
		t.Fatalf("score not committed: %+v %v", response, err)
	}
	for _, project := range []string{"alpha", "beta"} {
		response, err := invoke(project, "GET", readPath, `{"leagueId":"gold"}`, token)
		if err != nil || !response.Success || !strings.Contains(string(response.Payload), project+" Gold") {
			t.Fatalf("project standings: %+v %v", response, err)
		}
	}
	state, err := storage.State("beta", "leaderboards", "gold")
	if err != nil || len(state["scores"].([]any)) != 0 {
		t.Fatalf("foreign project score changed: %+v %v", state, err)
	}
	revokeSession = true
	if _, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":99}`, token); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("revoked session committed: %v", err)
	}
	revokeSession = false
	state, err = storage.State("alpha", "leaderboards", "gold")
	if err != nil || state["scores"].([]any)[0].(map[string]any)["score"] != float64(20) {
		t.Fatalf("revoked write changed state: %+v %v", state, err)
	}
	if err := storage.PutState("alpha", "auth.sessions", key, session("alpha", time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	compete = true
	if _, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":100}`, token); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale score write committed: %v", err)
	}
	compete = false
	state, err = storage.State("alpha", "leaderboards", "gold")
	if err != nil || state["name"] != "Competing" {
		t.Fatalf("competing state was overwritten: %+v %v", state, err)
	}
	inventory, err := r.AdminInventoryAsOperator("root", "alpha", leaderboards.ID, leaderboards.Version, "leagues", "", 10)
	if err != nil || len(inventory.Rows) != 1 || inventory.Rows[0].Key != "gold" {
		t.Fatalf("league inventory: %+v %v", inventory, err)
	}
}
