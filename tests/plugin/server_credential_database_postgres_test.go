package plugin_test

import (
	"context"
	"database/sql"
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

func verifyReviewedServerRead(t *testing.T, ctx context.Context, admin *sql.DB, r *plugin.Registry, store *database.Store, projectID string, m plugin.Manifest) {
	t.Helper()
	t.Run("reviewed_server_read", func(t *testing.T) {
		const name = "server_items"
		if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: name, Columns: []database.ColumnDefinition{
			{Name: "name", Type: "string"}, {Name: "secret", Type: "string"},
		}}); err != nil {
			t.Fatal(err)
		}
		ns, err := database.Names(projectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, _ := database.QuoteIdentifier(ns.Schema)
		if _, err := admin.ExecContext(ctx, "INSERT INTO "+schema+`."server_items" (name,secret) VALUES ('visible','hidden')`); err != nil {
			t.Fatal(err)
		}
		route, _ := m.Route("database.records.list")
		if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, name); err != nil {
			t.Fatal(err)
		}
		createAccessRule(t, r, projectID, "reviewed-server-read", "host", m, route, name, true)
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		_, bearer, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{{Database: "database", Table: name, Operation: "read", ReadColumns: []string{"id", "name"}}}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		body := json.RawMessage(`{"table":"server_items","columns":["name"]}`)
		read := func(want int) {
			t.Helper()
			raw, err := r.ExecuteServerCredentialCommand(ctx, projectID, bearer, "records.list", body)
			var page struct {
				Rows []map[string]json.RawMessage
			}
			if err != nil || json.Unmarshal(raw, &page) != nil || len(page.Rows) != want {
				t.Fatalf("reviewed credential read: want %d rows, got %d, err=%v", want, len(page.Rows), err)
			}
			for _, row := range page.Rows {
				if row["secret"] != nil || string(row["name"]) != `"visible"` {
					t.Fatal("credential projection leaked ungranted column")
				}
			}
		}
		read(0)
		review, err := database.ReviewSchema(ctx, admin, projectID, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "review-server-read", Version: 1, Table: name, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private", ServerReads: true}}, "apply"); err != nil {
			t.Fatal(err)
		}
		read(1)
		if result, err := r.ExecuteServerCredentialCommand(ctx, projectID, bearer, "records.list", json.RawMessage(`{"table":"server_items","columns":["secret"]}`)); !errors.Is(err, plugin.ErrActorDenied) || result != nil {
			t.Fatalf("ungranted column became visible: %v", err)
		}
		// A pooled host principal or application principal alone is not
		// enough to use the reviewed policy. No binding survives the commit.
		for _, actor := range []string{database.ServerCredentialPrincipal, "public", "user:" + projectID + ":alice"} {
			if err := store.WithinProject(project.WithCaller(ctx, projectID, actor), true, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
				var count int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."server_items"`).Scan(&count); err != nil {
					return err
				}
				if count != 0 {
					t.Fatal("unbound principal inherited server credential rows")
				}
				return nil
			}, allow); err != nil {
				t.Fatal(err)
			}
		}
		review, err = database.ReviewSchema(ctx, admin, projectID, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "disable-server-read", Version: 2, Table: name, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private"}}, "apply"); err != nil {
			t.Fatal(err)
		}
		read(0)
	})
}
