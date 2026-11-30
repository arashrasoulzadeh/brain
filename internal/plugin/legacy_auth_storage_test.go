package plugin

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDurableAuthStorageRedactsAndRevokes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.sqlite")
	storage, err := OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	planner := legacyStoragePlanner{storage: storage}
	plan := func(project, operation, payload string) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
		return planner.prepareAuthStorage(WorkerRequest{Protocol: 1, ProjectID: project, PluginID: "auth", Version: "0.1.0", Operation: operation, Payload: []byte(payload)})
	}
	execute := func(project, operation, payload, output string) WorkerResponse {
		t.Helper()
		_, commit, err := plan(project, operation, payload)
		if err != nil || commit == nil {
			t.Fatalf("%s plan: %v", operation, err)
		}
		response := WorkerResponse{Protocol: 1, Success: true, Payload: []byte(output)}
		if err := commit(&response, nil); err != nil {
			t.Fatalf("%s commit: %v", operation, err)
		}
		return response
	}
	const hash = "$argon2id$fixture-hash"
	const signupPayload = `{"username":"alice","password":"fixture-password"}`
	const signupResult = `{"result":{"username":"alice","userId":"alpha:alice"},"passwordHash":"$argon2id$fixture-hash"}`
	_, invalidCommit, err := plan("alpha", "auth.signup", signupPayload)
	if err != nil {
		t.Fatal(err)
	}
	invalid := WorkerResponse{Success: true, Payload: []byte(`{"result":{"username":"alice","userId":"beta:alice"},"passwordHash":"$argon2id$fixture-hash"}`)}
	if err := invalidCommit(&invalid, nil); !errors.Is(err, ErrInvalidWorkerRequest) {
		t.Fatalf("cross-project signup result accepted: %v", err)
	}
	if record, err := storage.State("alpha", authAccountsNamespace, "alice"); err != nil || record != nil {
		t.Fatalf("invalid result persisted: %+v %v", record, err)
	}
	signup := execute("alpha", "auth.signup", signupPayload, signupResult)
	if strings.Contains(string(signup.Payload), hash) || strings.Contains(string(signup.Payload), "password") {
		t.Fatalf("signup exposed a credential: %s", signup.Payload)
	}
	if _, _, err := plan("alpha", "auth.signup", signupPayload); !errors.Is(err, errAuthCredentials) {
		t.Fatalf("duplicate signup admitted: %v", err)
	}
	if _, _, err := plan("beta", "auth.signin", signupPayload); !errors.Is(err, errAuthCredentials) {
		t.Fatalf("foreign account admitted: %v", err)
	}
	const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	expires := time.Now().Add(time.Hour).UnixMilli()
	result, _ := json.Marshal(map[string]any{"result": map[string]string{"token": token, "username": "alice"}, "expiresAt": expires})
	execute("alpha", "auth.signin", signupPayload, string(result))
	if raw, err := storage.State("alpha", authSessionsNamespace, token); err != nil || raw != nil {
		t.Fatalf("raw token stored: %+v %v", raw, err)
	}
	session, err := storage.State("alpha", authSessionsNamespace, authTokenDigest(token))
	if err != nil || session == nil || session["username"] != "alice" {
		t.Fatalf("digest record: %+v %v", session, err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	storage, err = OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	planner.storage = storage
	payload, _ := json.Marshal(map[string]string{"token": token})
	identity := execute("alpha", "auth.identity", string(payload), `{"userId":"alpha:alice"}`)
	if string(identity.Payload) != `{"userId":"alpha:alice"}` {
		t.Fatalf("identity: %s", identity.Payload)
	}
	resumed := execute("alpha", "auth.resume", string(payload), `{"userId":"alpha:alice"}`)
	if string(resumed.Payload) != `{"userId":"alpha:alice"}` {
		t.Fatalf("resume: %s", resumed.Payload)
	}
	if _, _, err := plan("beta", "auth.resume", string(payload)); !errors.Is(err, errAuthSession) {
		t.Fatalf("foreign resume admitted: %v", err)
	}
	if _, _, err := plan("alpha", "auth.resume", `{"token":"wrong","userId":"alpha:alice"}`); !errors.Is(err, ErrInvalidWorkerRequest) {
		t.Fatalf("caller identity admitted: %v", err)
	}
	prepared, commit, err := plan("alpha", "auth.admin.accounts", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prepared.Payload), hash) || strings.Contains(string(prepared.Payload), authTokenDigest(token)) {
		t.Fatalf("credential in admin worker snapshot: %s", prepared.Payload)
	}
	page := WorkerResponse{Success: true, Payload: []byte("{}")}
	if err := commit(&page, nil); err != nil {
		t.Fatal(err)
	}
	var listing authAccountPage
	if err := json.Unmarshal(page.Payload, &listing); err != nil || len(listing.Rows) != 1 || listing.Rows[0].Username != "alice" || listing.Rows[0].ActiveSessions != 1 {
		t.Fatalf("account page: %s %v", page.Payload, err)
	}
	if _, _, err := plan("beta", "auth.identity", string(payload)); !errors.Is(err, errAuthSession) {
		t.Fatalf("foreign session admitted: %v", err)
	}
	revoked := execute("alpha", "auth.admin.sessions.revoke", `{"username":"alice"}`, "{}")
	if string(revoked.Payload) != `{"revoked":1,"username":"alice"}` {
		t.Fatalf("revocation count: %s", revoked.Payload)
	}
	if _, _, err := plan("alpha", "auth.session", string(payload)); !errors.Is(err, errAuthSession) {
		t.Fatalf("revoked session admitted: %v", err)
	}
	if _, _, err := plan("alpha", "auth.resume", string(payload)); !errors.Is(err, errAuthSession) {
		t.Fatalf("revoked resume admitted: %v", err)
	}
	forged := WorkerRequest{ProjectID: "alpha", PluginID: "auth", Payload: []byte(`{"_brainAuth":{}}`)}
	if err := validatePayloadProject(forged); !errors.Is(err, ErrInvalidWorkerRequest) {
		t.Fatalf("forged credential state admitted: %v", err)
	}
}

func TestGuestRefreshSurvivesExpiryAndRevocationFencesCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "refresh.sqlite")
	storage, err := OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	planner := legacyStoragePlanner{storage: storage}
	plan := func(project, operation, payload string) (func(*WorkerResponse, []observationDelivery) error, error) {
		_, commit, err := planner.prepareAuthStorage(WorkerRequest{Protocol: 1, ProjectID: project, PluginID: "auth", Version: "0.1.0", Operation: operation, Payload: []byte(payload)})
		return commit, err
	}
	commitResponse := func(commit func(*WorkerResponse, []observationDelivery) error, value any) error {
		payload, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return commit(&WorkerResponse{Success: true, Payload: payload}, nil)
	}
	const username = "guest-0123456789abcdef"
	access := strings.Repeat("a", 64)
	refresh := strings.Repeat("b", 64)
	next := strings.Repeat("c", 64)
	now := time.Now()
	refreshExpiry := now.Add(30 * time.Hour).UnixMilli()
	create, err := plan("alpha", "auth.guest", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if err := commitResponse(create, map[string]any{"result": map[string]any{"token": access, "username": username, "userId": "alpha:" + username, "guest": true, "refreshToken": refresh}, "expiresAt": now.Add(time.Hour).UnixMilli(), "refreshExpiresAt": refreshExpiry}); err != nil {
		t.Fatal(err)
	}
	if err := storage.PutState("alpha", authSessionsNamespace, authTokenDigest(access), map[string]any{"projectId": "alpha", "username": username, "expiresAt": now.Add(-time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	storage, err = OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	planner.storage = storage
	input := `{"refreshToken":"` + refresh + `"}`
	if _, err := plan("beta", "auth.refresh", input); !errors.Is(err, errAuthSession) {
		t.Fatalf("cross-project recovery: %v", err)
	}
	if _, err := plan("alpha", "auth.resume", `{"token":"` + refresh + `"}`); !errors.Is(err, errAuthSession) {
		t.Fatalf("recovery credential admitted as access token: %v", err)
	}
	page, err := storage.authAccountPage("alpha", "", time.Now().UnixMilli())
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Username != username || page.Rows[0].ActiveSessions != 0 {
		t.Fatalf("recoverable guest missing: %+v %v", page, err)
	}
	renew, err := plan("alpha", "auth.refresh", input)
	if err != nil {
		t.Fatal(err)
	}
	output := map[string]any{"result": map[string]any{"token": next, "username": username, "userId": "alpha:" + username, "guest": true}, "expiresAt": now.Add(time.Hour).UnixMilli()}
	if err := commitResponse(renew, output); err != nil {
		t.Fatal(err)
	}
	if _, err := plan("alpha", "auth.resume", `{"token":"` + next + `"}`); err != nil {
		t.Fatal(err)
	}
	stale, err := plan("alpha", "auth.refresh", input)
	if err != nil {
		t.Fatal(err)
	}
	revoke, err := plan("alpha", "auth.admin.sessions.revoke", `{"username":"` + username + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := commitResponse(revoke, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := commitResponse(stale, output); !errors.Is(err, errAuthSession) {
		t.Fatalf("revoked recovery committed: %v", err)
	}
	if _, err := plan("alpha", "auth.refresh", input); !errors.Is(err, errAuthSession) {
		t.Fatalf("revoked recovery admitted: %v", err)
	}
}
