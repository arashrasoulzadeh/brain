package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

// Exercise the real host broker and durable PostgreSQL authentication together.
// Public and owner rows exist, but no credential row policy has been reviewed.
func verifyServerCredentialBrokerPostgres(t *testing.T, ctx context.Context, r *plugin.Registry, store *database.Store, projectID string, m plugin.Manifest) {
	t.Helper()
	t.Run("server_credential_broker", func(t *testing.T) {
		read, _ := m.Route("database.records.list")
		insert, _ := m.Route("database.records.insert")
		for _, route := range []plugin.Route{read, insert} {
			if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, "items"); err != nil {
				t.Fatal(err)
			}
		}
		revision := createAccessRule(t, r, projectID, "server-credential-read", "host", m, read, "items", true)
		createAccessRule(t, r, projectID, "server-credential-insert", "host", m, insert, "items", true)
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		guard := func() error { return nil }
		binding, bearer, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{
			{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name"}},
			{Database: "database", Table: "items", Operation: "insert", ReadColumns: []string{"id", database.VersionColumn}, WriteColumns: []string{"name", "owner"}},
		}, time.Hour, guard)
		if err != nil {
			t.Fatal(err)
		}
		payload := json.RawMessage(`{"table":"items","columns":["name"]}`)
		run := func(token string, body json.RawMessage, want error) {
			t.Helper()
			result, err := r.ExecuteServerCredentialCommand(ctx, projectID, token, "records.list", body)
			if !errors.Is(err, want) {
				t.Fatalf("credential read: %v, want %v", err, want)
			}
			if want != nil {
				if result != nil {
					t.Fatal("denied invocation returned data")
				}
				return
			}
			var page struct {
				Table string
				Rows  []json.RawMessage
			}
			if json.Unmarshal(result, &page) != nil || page.Table != "items" || page.Rows == nil || len(page.Rows) != 0 {
				t.Fatal("credential assumed an application row identity")
			}
		}
		run(bearer, payload, nil)
		run(bearer, json.RawMessage(`{"table":"items","columns":["owner"]}`), plugin.ErrActorDenied)
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": false}); err != nil {
			t.Fatal(err)
		}
		run(bearer, payload, plugin.ErrActorDenied)
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": true}); err != nil {
			t.Fatal(err)
		}
		write := json.RawMessage(`{"table":"items","fields":{"name":"forbidden","owner":"not-a-user"},"idempotency_key":"credential-write"}`)
		if result, err := r.ExecuteServerCredentialCommand(ctx, projectID, bearer, "records.insert", write); !errors.Is(err, plugin.ErrActorDenied) || result != nil {
			t.Fatalf("unreviewed row mutation was not denied: %v", err)
		}
		rotated, fresh, err := store.RotateServerCredential(caller, binding, time.Hour, guard)
		if err != nil {
			t.Fatal(err)
		}
		run(bearer, payload, plugin.ErrActorDenied)
		run(fresh, payload, nil)
		if err := store.RevokeServerCredential(caller, rotated.ID, guard); err != nil {
			t.Fatal(err)
		}
		run(fresh, payload, plugin.ErrActorDenied)
		_, another, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name"}}}, time.Hour, guard)
		if err != nil {
			t.Fatal(err)
		}
		revokeAccessRule(t, r, projectID, "server-credential-read", revision)
		run(another, payload, plugin.ErrActorDenied)
	})
}
