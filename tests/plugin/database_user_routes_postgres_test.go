package plugin_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresUserDatabaseRoutes(t *testing.T, ctx context.Context, store *database.Store, projectID string, manifest, auth plugin.Manifest) {
	t.Helper()
	t.Run("postgres_policy_user_routes", func(t *testing.T) {
		allow := func() error { return nil }
		policy := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		operatorContext := project.WithCaller(ctx, projectID, "operator:root")
		original, err := store.LoadProjectPolicy(policy, allow)
		if err != nil {
			t.Fatal(err)
		}
		var document map[string]any
		if err := json.Unmarshal(original.Document, &document); err != nil {
			t.Fatal(err)
		}
		document["active"] = true
		installations := document["installations"].(map[string]any)
		readiness := document["readiness"].(map[string]any)
		identity, _ := auth.Route("auth.identity")
		authGrants := make(map[string]bool, len(auth.Capabilities))
		for _, capability := range auth.Capabilities {
			authGrants[capability] = true
		}
		installations[projectID+":"+auth.ID+"@"+auth.Version] = plugin.Installation{
			ProjectID: projectID, PluginID: auth.ID, Version: auth.Version, Enabled: true, Grants: authGrants,
		}
		readiness[auth.ID+"@"+auth.Version] = true
		installation := installations[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
		installation["Config"] = map[string]any{"publishedReads": true, "publishedWrites": true}
		resources := map[string]any{}
		rules := document["access_rules"].([]any)
		addRule := func(id, principal string, m plugin.Manifest, route plugin.Route, resource string) {
			rules = append(rules, map[string]any{"id": id, "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
				"principal": principal, "plugin": m.ID, "version": m.Version, "operation": route.Operation, "capability": route.Capability, "resource": resource, "allowed": true,
			}})
		}
		addRule("native-auth-identity", "host", auth, identity, "")
		revokeRoute, _ := auth.Route("auth.admin.sessions.revoke")
		addRule("native-auth-revoke", "operator:root", auth, revokeRoute, "alice")
		for _, action := range []string{"list", "insert"} {
			route, exists := manifest.Route("database.published.user." + action)
			if !exists {
				t.Fatal("missing user route")
			}
			resources[route.Capability] = map[string]bool{"items": true}
			addRule("native-user-"+action, "user:"+projectID+":alice", manifest, route, "items")
		}
		installation["Resources"], document["access_rules"] = resources, rules
		encoded, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := store.ReplaceProjectPolicy(policy, original.Revision, encoded, allow)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := store.ReplaceProjectPolicy(policy, snapshot.Revision, original.Document, allow); err != nil {
				t.Errorf("restore policy fixture: %v", err)
			}
		}()
		const token = "native-fixture-session-token"
		digest := sha256.Sum256([]byte(token))
		digestText := hex.EncodeToString(digest[:])
		path := filepath.Join(t.TempDir(), "sessions.sqlite")
		projects, err := project.NewSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		defer projects.Close()
		for _, id := range []string{projectID, "foreign"} {
			if err := projects.Create(id); err != nil {
				t.Fatal(err)
			}
		}
		legacy, err := plugin.OpenSQLiteStorage(path)
		if err != nil {
			t.Fatal(err)
		}
		defer legacy.Close()
		if err := legacy.PutState(projectID, "auth.accounts", "alice", map[string]any{"username": "alice", "userId": projectID + ":alice", "passwordHash": "$argon2id$fixture"}); err != nil {
			t.Fatal(err)
		}
		expires := time.Now().Add(time.Hour).UnixMilli()
		if err := legacy.PutState(projectID, "auth.sessions", digestText, map[string]any{"projectId": projectID, "username": "alice", "expiresAt": expires}); err != nil {
			t.Fatal(err)
		}
		guestDigest := sha256.Sum256([]byte("guest-token"))
		if err := legacy.PutState(projectID, "auth.sessions", hex.EncodeToString(guestDigest[:]), map[string]any{"projectId": projectID, "username": "guest-visitor", "expiresAt": expires}); err != nil {
			t.Fatal(err)
		}
		seedVerifiedSession(t, legacy, "foreign")
		source, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		seed := func(guard func() error) (database.ProjectSessionSeedResult, error) {
			return plugin.SeedLegacyProjectSessions(operatorContext, source, store, snapshot.Revision, guard)
		}
		// Reject an otherwise valid digest with a mismatched project in the
		// stored session, without initializing the target.
		if err := legacy.PutState(projectID, "auth.sessions", digestText, map[string]any{"projectId": "foreign", "username": "alice", "expiresAt": expires}); err != nil {
			t.Fatal(err)
		}
		if _, err := seed(allow); !errors.Is(err, plugin.ErrModelSchema) {
			t.Fatalf("cross-project session source admitted: %v", err)
		}
		if err := legacy.PutState(projectID, "auth.sessions", digestText, map[string]any{"projectId": projectID, "username": "alice", "expiresAt": expires}); err != nil {
			t.Fatal(err)
		}
		checks := 0
		if _, err := seed(func() error {
			checks++
			if checks == 4 {
				return legacy.PutState(projectID, "auth.accounts", "alice", map[string]any{"username": "alice", "userId": projectID + ":alice", "passwordHash": "$argon2id$fixture", "suspended": true})
			}
			return nil
		}); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("changed source committed: %v", err)
		}
		if err := legacy.PutState(projectID, "auth.accounts", "alice", map[string]any{"username": "alice", "userId": projectID + ":alice", "passwordHash": "$argon2id$fixture"}); err != nil {
			t.Fatal(err)
		}
		imported, err := seed(allow)
		if err != nil || imported.Reused || imported.Accounts != 2 || imported.Sessions != 2 || len(imported.SHA256) != 64 {
			t.Fatalf("legacy session seed: %+v %v", imported, err)
		}
		repeatedSeed, err := seed(allow)
		if err != nil || !repeatedSeed.Reused || repeatedSeed.SHA256 != imported.SHA256 {
			t.Fatalf("legacy session retry: %+v %v", repeatedSeed, err)
		}
		revokeDuringWorker := false
		var firstRestriction func() (plugin.PostgresSessionRestrictionResult, error)
		workerCalls := 0
		catalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, m := range []plugin.Manifest{accessManifest(t), manifest, auth} {
				if err := r.Register(m); err != nil {
					t.Fatal(err)
				}
			}
			installAccessTestPlugin(t, r, projectID, manifest, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				workerCalls++
				var input struct{ Table string }
				if json.Unmarshal(req.Payload, &input) != nil || req.HostContext == nil || !req.HostContext.ProjectVerified {
					t.Fatal("user worker approval lost verified context")
				}
				wire, _ := json.Marshal(req)
				host, _ := json.Marshal(req.HostContext)
				if bytes.Contains(wire, []byte(token)) || bytes.Contains(wire, []byte(digestText)) ||
					bytes.Contains(host, []byte(token)) || bytes.Contains(host, []byte(digestText)) {
					t.Fatal("session credential leaked to worker")
				}
				if revokeDuringWorker {
					if _, err := firstRestriction(); err != nil {
						t.Fatal(err)
					}
				}
				body, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": input.Table})
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: body}
			}})
			return r
		}
		first, second := catalog(), catalog()
		operators := &operator.Store{}
		digestOperator := func(value string) string { return value }
		if _, err := operators.Bootstrap("root", "secret", digestOperator); err != nil {
			t.Fatal(err)
		}
		operatorToken, err := operators.AuthenticateSession("root", "secret", digestOperator, func() string { return "native-session-management" })
		if err != nil {
			t.Fatal(err)
		}
		actor, ok := operators.ValidateSession(operatorToken)
		if !ok {
			t.Fatal("operator session missing")
		}
		service := admin.NewLifecycleService(operators, first)
		firstRestriction = func() (plugin.PostgresSessionRestrictionResult, error) {
			return service.RestrictPostgresAccessSessions(ctx, actor, store, projectID, snapshot.Revision, "auth.admin.sessions.revoke", "alice")
		}
		if _, err := service.RestrictPostgresAccessSessions(ctx, operator.Actor{ID: "root", Kind: operator.ActorOperator}, store, projectID, snapshot.Revision, "auth.admin.sessions.revoke", "alice"); !errors.Is(err, operator.ErrOperatorRequired) {
			t.Fatalf("forged operator admitted: %v", err)
		}
		if _, err := service.RestrictPostgresAccessSessions(ctx, actor, store, projectID, snapshot.Revision, "auth.admin.sessions.revoke", "guest-visitor"); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("ungranted user revocation admitted: %v", err)
		}
		if _, err := service.RestrictPostgresAccessSessions(ctx, actor, store, projectID, original.Revision, "auth.admin.sessions.revoke", "alice"); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale policy revocation admitted: %v", err)
		}
		const listPath = "/database/published/user/list"
		const insertPath = "/database/published/user/insert"
		list := json.RawMessage(`{"table":"items"}`)
		insert := json.RawMessage(`{"table":"items","fields":{"name":"native-user"},"idempotency_key":"native-user-insert"}`)
		if _, err := first.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, "bad-token", listPath, list); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("unknown token admitted: %v", err)
		}
		if _, err := first.InvokePostgresDatabaseRoute(project.WithCaller(ctx, projectID, "user:"+projectID+":alice"), store, listPath, list, allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("unbound user principal admitted: %v", err)
		}
		if workerCalls != 0 {
			t.Fatal("unauthenticated request reached worker")
		}
		result, err := first.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, token, listPath, list)
		var page struct{ Rows []json.RawMessage }
		if err != nil || json.Unmarshal(result.Payload, &page) != nil || len(page.Rows) != 0 {
			t.Fatalf("owner isolation failed: %v", err)
		}
		created, err := first.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, token, insertPath, insert)
		var record struct{ Record map[string]any }
		if err != nil || json.Unmarshal(created.Payload, &record) != nil || record.Record["id"] == nil {
			t.Fatalf("native owner insert: %v", err)
		}
		replay, err := second.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, token, insertPath, insert)
		var repeated struct{ Record map[string]any }
		if err != nil || json.Unmarshal(replay.Payload, &repeated) != nil || repeated.Record["id"] != record.Record["id"] {
			t.Fatalf("native owner replay: %v", err)
		}
		revokeDuringWorker = true
		if response, err := second.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, token, listPath, list); !errors.Is(err, plugin.ErrActorDenied) || response.Payload != nil {
			t.Fatalf("revoked session released rows: %v", err)
		}
		revokeDuringWorker = false
		if _, err := seed(allow); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("legacy seed restored revoked authority: %v", err)
		}
		if response, err := first.InvokePostgresDatabaseRouteWithSession(ctx, store, projectID, token, insertPath, insert); !errors.Is(err, plugin.ErrActorDenied) || response.Payload != nil {
			t.Fatalf("revoked session replay admitted: %v", err)
		}
		if err := store.WithinProject(operatorContext, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			schema, _ := database.QuoteIdentifier(ns.Schema)
			_, err := tx.ExecContext(ctx, "DELETE FROM "+schema+`."items" WHERE id=$1::uuid`, record.Record["id"])
			return err
		}, allow); err != nil {
			t.Fatal(err)
		}
	})
}
