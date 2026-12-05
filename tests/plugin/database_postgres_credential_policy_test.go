package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresCredentialPolicy(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("postgres_credential_policy", func(t *testing.T) {
		allow := func() error { return nil }
		policy := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		snapshot, err := store.LoadProjectPolicy(policy, allow)
		if err != nil {
			t.Fatal(err)
		}
		// Independent catalog-only brokers share neither registry state nor SQLite.
		catalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, m := range []plugin.Manifest{accessManifest(t), manifest} {
				if err := r.Register(m); err != nil {
					t.Fatal(err)
				}
			}
			return r
		}
		first, second := catalog(), catalog()
		const table = "policy_items"
		if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: table, Columns: []database.ColumnDefinition{{Name: "name", Type: "string"}}}); err != nil {
			t.Fatal(err)
		}
		review, err := database.ReviewSchema(ctx, admin, projectID, table)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "policy-items", Version: 1, Table: table, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private", ServerReads: true, ServerWrites: []string{"insert"}}}, "apply"); err != nil {
			t.Fatal(err)
		}
		credential := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		_, bearer, err := store.IssueServerCredential(credential, []database.ServerCredentialGrant{
			{Database: "database", Table: table, Operation: "read", ReadColumns: []string{"id", "name"}},
			{Database: "database", Table: table, Operation: "insert", ReadColumns: []string{"id", database.VersionColumn}, WriteColumns: []string{"name"}},
		}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		insert := json.RawMessage(`{"table":"policy_items","fields":{"name":"one"},"idempotency_key":"policy-one"}`)
		run := func(r *plugin.Registry, kind string, body json.RawMessage) (json.RawMessage, error) {
			return r.ExecutePostgresServerCredentialCommand(ctx, store, projectID, bearer, kind, body)
		}
		if raw, err := run(first, "records.insert", insert); !errors.Is(err, plugin.ErrProjectInvalid) || raw != nil {
			t.Fatalf("inactive policy admitted: %v", err)
		}
		var document map[string]any
		if err := json.Unmarshal(snapshot.Document, &document); err != nil {
			t.Fatal(err)
		}
		document["active"] = true
		installation := document["installations"].(map[string]any)[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
		installation["Config"] = map[string]any{"publishedReads": true, "publishedWrites": true}
		resources := map[string]any{}
		rules := document["access_rules"].([]any)
		for _, kind := range []string{"list", "insert"} {
			route, exists := manifest.Route("database.records." + kind)
			if !exists {
				t.Fatal("credential route missing")
			}
			resources[route.Capability] = map[string]bool{table: true}
			rules = append(rules, map[string]any{"id": "host-" + kind, "revision": strings.Repeat("a", 32), "state": "active", "fields": map[string]any{
				"principal": "host", "plugin": manifest.ID, "version": manifest.Version, "operation": route.Operation, "capability": route.Capability, "resource": table, "allowed": true,
			}})
		}
		installation["Resources"] = resources
		document["access_rules"] = rules
		save := func() {
			t.Helper()
			encoded, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, encoded, allow)
			if err != nil {
				t.Fatal(err)
			}
		}
		save()
		raw, err := run(first, "records.insert", insert)
		var initial struct{ Record map[string]string }
		if err != nil || json.Unmarshal(raw, &initial) != nil || initial.Record["id"] == "" {
			t.Fatalf("authoritative credential write failed: %v", err)
		}
		replay, err := run(second, "records.insert", insert)
		var repeated struct{ Record map[string]string }
		if err != nil || json.Unmarshal(replay, &repeated) != nil || repeated.Record["id"] != initial.Record["id"] {
			t.Fatalf("independent host replay failed: %v", err)
		}
		read := json.RawMessage(`{"table":"policy_items","columns":["name"]}`)
		page, err := run(second, "records.list", read)
		var rows struct{ Rows []map[string]any }
		if err != nil || json.Unmarshal(page, &rows) != nil || len(rows.Rows) != 1 || rows.Rows[0]["name"] != "one" {
			t.Fatalf("credential read failed: %v", err)
		}
		// A deny rule on the new durable revision must supersede the
		// earlier allow and prevent receipt replay without any SQLite writer.
		route, _ := manifest.Route("database.records.insert")
		document["access_rules"] = append(rules, map[string]any{"id": "deny-host-insert", "revision": strings.Repeat("b", 32), "state": "active", "fields": map[string]any{
			"principal": "host", "plugin": manifest.ID, "version": manifest.Version, "operation": route.Operation, "capability": route.Capability, "resource": "*", "allowed": false,
		}})
		save()
		for _, host := range []*plugin.Registry{first, second} {
			if raw, err := run(host, "records.insert", insert); !errors.Is(err, plugin.ErrActorDenied) || raw != nil {
				t.Fatalf("revoked receipt replay admitted: %v", err)
			}
		}
		ns, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."policy_items"`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("policy replay changed durable effects: %d %v", count, err)
		}
	})
}
