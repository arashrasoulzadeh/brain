package database_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterDatabaseAdmin(t *testing.T, ctx context.Context, migration *sql.DB, store *database.Store, alpha, beta string) {
	t.Helper()
	t.Run("router_database_admin", func(t *testing.T) {
		projects := project.NewStore(
			project.Project{ID: alpha, Slug: "alpha", Active: true},
			project.Project{ID: beta, Slug: "beta", Active: true},
		)
		registry := plugin.NewRegistry(1)
		storage, err := plugin.OpenSQLiteStorage(filepath.Join(t.TempDir(), "router.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = storage.Close() })
		if err := registry.BindSQLiteStorage(storage); err != nil {
			t.Fatal(err)
		}
		if err := registry.BindRelationalStorage(store); err != nil {
			t.Fatal(err)
		}
		// Advance the fixture clock to wall time before testing migrations,
		// whose backup and authentication freshness checks use wall time.
		now := time.Now().UTC().Add(-operator.DefaultRecentAuthWindow - time.Second)
		sessions := operator.NewStoreWithClock(func() time.Time { return now })
		digest := func(secret string) string {
			sum := sha256.Sum256([]byte(secret))
			return hex.EncodeToString(sum[:])
		}
		if _, err := sessions.Bootstrap("integration", "fixture-secret", digest); err != nil {
			t.Fatal(err)
		}
		token, err := sessions.AuthenticateSession("integration", "fixture-secret", digest, func() string { return "router-integration-session" })
		if err != nil {
			t.Fatal(err)
		}
		service := admin.NewLifecycleServiceWithProjects(sessions, registry, projects)
		service.BindMigrationPool(migration)
		rt := router.New(service, sessions)
		call := func(pid, name string, input any) (router.Response, error) {
			t.Helper()
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			return rt.Execute(ctx, router.Request{
				Scope: router.ScopeProject, ProjectID: pid, Operation: name,
				Input: raw, Auth: router.Auth{OperatorToken: token}, Confirmed: true,
			})
		}
		issueInput := map[string]any{
			"scope":       []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}},
			"ttl_seconds": 3600,
		}
		const prefix = "project.database.credentials."
		issued, err := call(alpha, prefix+"issue", issueInput)
		if err != nil || !issued.NoStore {
			t.Fatalf("credential issue failed: %v", err)
		}
		data := issued.Data.(map[string]any)
		id, _ := data["id"].(string)
		secret, _ := data["secret"].(string)
		if id == "" || secret == "" || data["generation"] != int64(1) {
			t.Fatal("issuance returned invalid metadata")
		}
		list := func(pid string, want int) []database.ServerCredentialSummary {
			t.Helper()
			res, err := call(pid, prefix+"list", map[string]any{"limit": 100})
			if err != nil {
				t.Fatal(err)
			}
			rows := res.Data.(map[string]any)["credentials"].([]database.ServerCredentialSummary)
			if len(rows) != want {
				t.Fatalf("inventory length = %d, want %d", len(rows), want)
			}
			encoded, err := res.MarshalJSONBytes()
			if err != nil || strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), `"digest"`) || strings.Contains(string(encoded), `"secret"`) {
				t.Fatal("inventory returned secret material or failed to encode")
			}
			return rows
		}
		if rows := list(alpha, 1); rows[0].ID != id || !rows[0].Active {
			t.Fatal("issued credential missing from inventory")
		}
		list(beta, 0)
		p, err := projects.Resolve(alpha)
		if err != nil {
			t.Fatal(err)
		}
		verifyLegacyDatabaseAdminHTTP(t, service, sessions, p, token, id, false)
		rotateInput := map[string]any{"id": id, "generation": 1, "ttl_seconds": 3600}
		revokeInput := map[string]any{"id": id}
		for _, seconds := range []int64{-1, 7776001, 1 << 55, (1 << 55) + 1, 1<<63 - 1} {
			issueInput["ttl_seconds"] = seconds
			rotateInput["ttl_seconds"] = seconds
			for _, tc := range []struct {
				name string
				in   any
			}{{"issue", issueInput}, {"rotate", rotateInput}} {
				res, err := call(alpha, prefix+tc.name, tc.in)
				if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || typed.Code != "bad_request" || res.Data != nil {
					t.Fatalf("invalid lifetime %d accepted for %s: %v", seconds, tc.name, err)
				}
			}
		}
		issueInput["ttl_seconds"] = 3600
		rotateInput["ttl_seconds"] = 3600
		if rows := list(alpha, 1); rows[0].Generation != 1 || !rows[0].Active {
			t.Fatal("invalid lifetime changed the credential inventory")
		}
		now = now.Add(operator.DefaultRecentAuthWindow + time.Second)
		verifyLegacyDatabaseAdminHTTP(t, service, sessions, p, token, id, true)
		for _, tc := range []struct {
			name string
			in   any
		}{{"issue", issueInput}, {"rotate", rotateInput}, {"revoke", revokeInput}} {
			res, err := call(alpha, prefix+tc.name, tc.in)
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusForbidden || typed.Code != "recent_auth_required" || res.Data != nil {
				t.Fatalf("stale session allowed %s: %v", tc.name, err)
			}
		}
		if rows := list(alpha, 1); rows[0].Generation != 1 || !rows[0].Active {
			t.Fatal("denied mutation changed the credential")
		}
		if err := sessions.ReauthenticateSession(token, "fixture-secret", digest); err != nil {
			t.Fatal(err)
		}
		rotated, err := call(alpha, prefix+"rotate", rotateInput)
		if err != nil || !rotated.NoStore {
			t.Fatalf("credential rotation failed: %v", err)
		}
		newSecret, _ := rotated.Data.(map[string]any)["secret"].(string)
		if newSecret == "" || newSecret == secret {
			t.Fatal("rotation did not issue a fresh secret")
		}
		if rows := list(alpha, 1); rows[0].Generation != 2 || !rows[0].Active {
			t.Fatal("rotation did not update inventory")
		}
		// Hold a real relation lock until the admitted mutation reaches SQL,
		// then revoke its session before allowing its transaction to continue.
		rotateInput["generation"] = 2
		for _, tc := range []struct {
			name string
			in   any
		}{{"issue", issueInput}, {"rotate", rotateInput}, {"revoke", revokeInput}} {
			raw, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !t.Run("revoked_at_commit_"+tc.name, func(t *testing.T) {
				verifyRouterAdminRevokedAtCommit(t, ctx, migration, sessions, rt, router.Request{
					Scope: router.ScopeProject, ProjectID: alpha, Operation: prefix + tc.name,
					Input: raw, Auth: router.Auth{OperatorToken: token}, Confirmed: true,
				})
			}) {
				return
			}
			token, err = sessions.AuthenticateSession("integration", "fixture-secret", digest, func() string {
				return "router-integration-session-" + tc.name
			})
			if err != nil {
				t.Fatal(err)
			}
			if rows := list(alpha, 1); rows[0].ID != id || rows[0].Generation != 2 || !rows[0].Active {
				t.Fatalf("revoked %s changed durable credentials", tc.name)
			}
			caller := project.WithCaller(ctx, alpha, database.ServerCredentialPrincipal)
			if binding, err := store.AuthenticateServerCredential(caller, newSecret, func() error { return nil }); err != nil || binding.ID != id || binding.Generation != 2 {
				t.Fatalf("revoked %s invalidated the current credential: %v", tc.name, err)
			}
		}
		if _, err := call(alpha, prefix+"revoke", revokeInput); err != nil {
			t.Fatal(err)
		}
		if rows := list(alpha, 1); !rows[0].Revoked || rows[0].Active {
			t.Fatal("revoked credential remains active")
		}
		verifyRouterDeadLetterJobs(t, ctx, store, alpha, beta, call)
		verifyRouterWorkflowReplay(t, ctx, store, alpha, beta, call)
		verifyRouterWorkflowApprovals(t, ctx, store, alpha, beta, call)
		verifyRouterSchedulesAndTriggers(t, alpha, beta, call)
		verifyRouterWatchManagement(t, ctx, store, alpha, beta, call)
		verifyRouterMigrationIdentity(t, ctx, migration, store, beta, call)
		verifyRouterDatabaseHealth(t, ctx, store, alpha, beta, call)
		verifyRouterDatabaseMalformedInput(t, beta, call)
		for _, name := range []string{
			"project.functions.schedules.list",
			"project.functions.triggers.list",
			"project.workflows.approvals.list",
			"project.database.watches.list",
		} {
			if _, err := call(alpha, name, map[string]any{}); err != nil {
				t.Fatalf("guarded admin read %s failed: %v", name, err)
			}
		}
	})
}

func verifyRouterAdminRevokedAtCommit(t *testing.T, ctx context.Context, migration *sql.DB, sessions *operator.Store, rt *router.Router, req router.Request) {
	t.Helper()
	names, err := database.Names(req.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := database.QuoteIdentifier(names.Schema)
	if err != nil {
		t.Fatal(err)
	}
	relation := schema + `."_brain_server_credentials"`
	lock, err := migration.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, "LOCK TABLE "+relation+" IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	type outcome struct {
		response router.Response
		err      error
	}
	done := make(chan outcome, 1)
	go func() {
		response, err := rt.Execute(callCtx, req)
		done <- outcome{response, err}
	}()
	waitCtx, stopWaiting := context.WithTimeout(callCtx, 3*time.Second)
	defer stopWaiting()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := migration.QueryRowContext(waitCtx, `SELECT EXISTS (
			SELECT 1 FROM pg_catalog.pg_locks
			WHERE locktype='relation' AND relation=$1::regclass
			AND mode='RowExclusiveLock' AND NOT granted
		)`, relation).Scan(&blocked)
		if err != nil {
			t.Fatalf("wait for blocked credential mutation: %v", err)
		}
		if blocked {
			break
		}
		select {
		case got := <-done:
			t.Fatalf("credential mutation ended before reaching the lock: %v", got.err)
		case <-waitCtx.Done():
			t.Fatal("credential mutation did not reach PostgreSQL")
		case <-ticker.C:
		}
	}
	if err := sessions.RevokeSession(req.Auth.OperatorToken); err != nil {
		t.Fatal(err)
	}
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if typed, ok := router.AsError(got.err); !ok || typed.Status != http.StatusForbidden || typed.Code != "forbidden" || got.response.Data != nil || len(got.response.RawJSON) != 0 {
			t.Fatalf("revoked session escaped the commit guard: %v", got.err)
		}
	case <-callCtx.Done():
		t.Fatal("credential transaction did not finish")
	}
}
