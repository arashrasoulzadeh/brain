package plugin_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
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
	path := filepath.Join(t.TempDir(), "leaderboards.sqlite")
	r, storage := accessRegistryAtPath(t, path, auth, leaderboards)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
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
	var overridePayload string
	var deleteOnRead bool
	worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls++
		if overridePayload != "" {
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(overridePayload)}
		}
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
			if deleteOnRead {
				if _, err := db.Exec("DELETE FROM plugin_state WHERE project_id=? AND namespace=? AND state_key=?", req.ProjectID, "leaderboards", "gold"); err != nil {
					t.Fatal(err)
				}
			}
			if compete {
				if err := storage.PutState(req.ProjectID, "leaderboards", "gold", map[string]any{"projectId": req.ProjectID, "leagueId": "gold", "name": "Read race", "scores": []any{}}); err != nil {
					t.Fatal(err)
				}
			}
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
	if _, err := invoke("alpha", "GET", readPath, `{"leagueId":"gold"}`, token); !errors.Is(err, plugin.ErrStoredResourceMissing) {
		t.Fatalf("missing league read: %v", err)
	}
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
		`{"leagueId":"gold","score":20,"project_id":"beta"}`,
		`{"leagueId":"gold","score":20,"projectId":null}`,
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
	inspect, err := r.InvokeAsOperator(plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: leaderboards.ID, Version: leaderboards.Version, Operation: "leaderboards.inspect", Payload: []byte(`{"leagueId":"gold","project_id":"alpha"}`)}, "root")
	if err != nil || !inspect.Success || !strings.Contains(string(inspect.Payload), "alpha Gold") {
		t.Fatalf("operator inspection: %+v %v", inspect, err)
	}
	for _, payload := range []string{
		`{"result":null}`,
		`{"result":{"leagueId":"silver"}}`,
		`{"result":{"leagueId":"gold"},"state":{"projectId":"beta","leagueId":"gold"}}`,
		`{"result":{"leagueId":"gold"},"state":{"projectId":"alpha","leagueId":"silver"}}`,
		`{"result":{"leagueId":"gold"},"state":null}`,
	} {
		overridePayload = payload
		if _, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":99}`, token); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
			t.Fatalf("invalid worker output accepted: %s %v", payload, err)
		}
	}
	overridePayload = `{"result":{"leagueId":"gold"},"state":{}}`
	if _, err := invoke("alpha", "GET", readPath, `{"leagueId":"gold"}`, token); !errors.Is(err, plugin.ErrInvalidWorkerRequest) {
		t.Fatalf("read returned state: %v", err)
	}
	overridePayload = ""
	// Alter the access rule from inside the actual score transaction, after
	// admission. The commit-time policy check must roll back both changes.
	for _, mutation := range []string{"state='revoked'", "fields_json='{'"} {
		trigger := `CREATE TRIGGER league_policy_commit AFTER UPDATE OF value_json ON plugin_state
			WHEN NEW.project_id='alpha' AND NEW.namespace='leaderboards' AND NEW.state_key='gold'
			BEGIN UPDATE plugin_model_records SET ` + mutation + `
			WHERE project_id='alpha' AND plugin_id='access-management' AND model_name='rule'
			AND record_id='league-score'; END`
		if _, err := db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if _, err := invoke("alpha", "PUT", scorePath, `{"leagueId":"gold","score":99}`, token); err == nil {
			t.Fatalf("score committed despite transaction-time policy change: %s", mutation)
		}
		if _, err := db.Exec("DROP TRIGGER league_policy_commit"); err != nil {
			t.Fatal(err)
		}
		stored, err := storage.State("alpha", "leaderboards", "gold")
		if err != nil || stored["scores"].([]any)[0].(map[string]any)["score"] != float64(20) {
			t.Fatalf("policy failure did not roll back score: %+v %v", stored, err)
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
	compete = true
	if _, err := invoke("alpha", "GET", readPath, `{"leagueId":"gold"}`, token); !errors.Is(err, plugin.ErrModelConflict) {
		t.Fatalf("stale leaderboard read accepted: %v", err)
	}
	compete = false
	if err := storage.PutState("beta", "leaderboards", "gold", map[string]any{"name": strings.Repeat("x", 512*1024)}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("beta", "GET", readPath, `{"leagueId":"gold"}`, token); !errors.Is(err, plugin.ErrModelSchema) {
		t.Fatalf("oversized snapshot accepted: %v", err)
	}
	inventory, err := r.AdminInventoryAsOperator("root", "alpha", leaderboards.ID, leaderboards.Version, "leagues", "", 10)
	if err != nil || len(inventory.Rows) != 1 || inventory.Rows[0].Key != "gold" {
		t.Fatalf("league inventory: %+v %v", inventory, err)
	}
	deleteOnRead = true
	if _, err := invoke("alpha", "GET", readPath, `{"leagueId":"gold"}`, token); err == nil {
		t.Fatal("deleted snapshot returned stale standings")
	}
	deleteOnRead = false
	if _, err := db.Exec("UPDATE plugin_state SET value_json=? WHERE project_id=? AND namespace=? AND state_key=?", "{", "beta", "leaderboards", "gold"); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("beta", "GET", readPath, `{"leagueId":"gold"}`, token); err == nil {
		t.Fatal("corrupt durable snapshot accepted")
	}
}

func TestLeaderboardStorageRejectsMalformedHostOperations(t *testing.T) {
	// Deliberately omit resource fields on this synthetic manifest. Even a
	// malformed manifest cannot bypass the durable snapshot adapter's checks.
	manifest := plugin.Manifest{
		ID: "leaderboards", Version: "1.0.0", HostAPI: 1,
		Capabilities: []string{"use"},
		Routes: []plugin.Route{
			{Operation: "leaderboards.create", Function: "create", Capability: "use"},
			{Operation: "leaderboards.read", Function: "read", Capability: "use"},
			{Operation: "leaderboards.unknown", Function: "unknown", Capability: "use"},
		},
	}
	r, _ := accessRegistry(t, manifest)
	worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		t.Fatalf("malformed request reached worker: %+v", req)
		return plugin.WorkerResponse{}
	}}
	installAccessTestPlugin(t, r, "alpha", manifest, worker)
	for _, tc := range []struct {
		operation, payload string
		want               error
	}{
		{"leaderboards.create", "null", plugin.ErrInvalidWorkerRequest},
		{"leaderboards.create", `{"leagueId":"!"}`, plugin.ErrInvalidWorkerRequest},
		{"leaderboards.create", `{"leagueId":42}`, plugin.ErrInvalidWorkerRequest},
		{"leaderboards.unknown", `{"leagueId":"gold"}`, plugin.ErrInvalidWorkerRequest},
		{"leaderboards.read", `{"leagueId":"gold"}`, plugin.ErrActorDenied},
	} {
		request := plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: manifest.ID, Version: manifest.Version, Operation: tc.operation, Payload: []byte(tc.payload)}
		if _, err := r.InvokeAsOperator(request, "root"); !errors.Is(err, tc.want) {
			t.Fatalf("%s %s: got %v, want %v", tc.operation, tc.payload, err, tc.want)
		}
	}
	request := plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: manifest.ID, Version: manifest.Version, Operation: "leaderboards.create", Payload: []byte(`{"leagueId":"gold"}`)}
	if _, err := r.Invoke(request); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("implicit host created a league: %v", err)
	}
}

func TestLeaderboardStorageTransactionFailures(t *testing.T) {
	manifest, err := plugin.LoadManifest("../../plugins/leaderboards/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing storage", "begin failure", "commit failure"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "leaderboards.sqlite") + "?_pragma=foreign_keys%3DON"
			r, storage := accessRegistryAtPath(t, path, manifest)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if name == "commit failure" {
				// A deferred foreign key violation allows the snapshot INSERT
				// to succeed but fails COMMIT, without a mocked SQL driver.
				for _, statement := range []string{
					"CREATE TABLE league_parent(id INTEGER PRIMARY KEY)",
					"CREATE TABLE league_child(parent_id INTEGER REFERENCES league_parent(id) DEFERRABLE INITIALLY DEFERRED)",
					`CREATE TRIGGER league_commit_failure AFTER INSERT ON plugin_state
						WHEN NEW.project_id='alpha' AND NEW.namespace='leaderboards'
						BEGIN INSERT INTO league_child(parent_id) VALUES(1); END`,
				} {
					if _, err := db.Exec(statement); err != nil {
						t.Fatal(err)
					}
				}
			}
			calls := 0
			worker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				calls++
				if name == "begin failure" {
					if err := storage.Close(); err != nil {
						t.Fatal(err)
					}
				}
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"state":{"projectId":"alpha","leagueId":"gold","name":"Gold","scores":[]},"result":{"leagueId":"gold","name":"Gold","totalPlayers":0}}`)}
			}}
			installAccessTestPlugin(t, r, "alpha", manifest, worker)
			if name == "missing storage" {
				if err := r.BindSQLiteStorage(nil); err != nil {
					t.Fatal(err)
				}
			}
			request := plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: manifest.ID, Version: manifest.Version, Operation: "leaderboards.create", Payload: []byte(`{"leagueId":"gold","name":"Gold"}`)}
			response, err := r.InvokeAsOperator(request, "root")
			if err == nil || response.Success {
				t.Fatalf("storage failure exposed successful creation: %+v %v", response, err)
			}
			if name == "missing storage" {
				if !errors.Is(err, plugin.ErrStoredResourceMissing) || calls != 0 {
					t.Fatalf("missing storage did not fail before execution: %d %v", calls, err)
				}
			} else if calls != 1 {
				t.Fatalf("transaction failure did not reach worker: %d", calls)
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM plugin_state WHERE project_id='alpha' AND namespace='leaderboards'").Scan(&count); err != nil || count != 0 {
				t.Fatalf("failed transaction persisted a league: %d %v", count, err)
			}
		})
	}
}
