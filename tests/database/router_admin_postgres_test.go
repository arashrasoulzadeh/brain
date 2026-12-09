package database_test

import (
	"context"
	"crypto/sha256"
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

func verifyRouterDatabaseAdmin(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string) {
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
		now := time.Now().UTC()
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
		rt := router.New(admin.NewLifecycleServiceWithProjects(sessions, registry, projects), sessions)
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
		if _, err := call(alpha, prefix+"revoke", revokeInput); err != nil {
			t.Fatal(err)
		}
		if rows := list(alpha, 1); !rows[0].Revoked || rows[0].Active {
			t.Fatal("revoked credential remains active")
		}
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
