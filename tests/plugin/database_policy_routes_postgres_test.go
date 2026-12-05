package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresDatabaseRoutes(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("postgres_policy_database_routes", func(t *testing.T) {
		allow := func() error { return nil }
		source := database.TableDefinition{Name: "native_relation_source", Columns: []database.ColumnDefinition{{Name: "owner", Type: "string"}}}
		target := database.TableDefinition{Name: "native_relation_target", Columns: []database.ColumnDefinition{{Name: "source_id", Type: "uuid"}, {Name: "owner", Type: "string"}},
			ForeignKeys: []database.ForeignKeyDefinition{{Name: "native_relation_fk", Columns: []string{"source_id"}, ReferenceTable: source.Name, ReferenceColumns: []string{"id"}}}}
		for _, definition := range []database.TableDefinition{source, target} {
			if err := database.ApplyTableDefinition(ctx, admin, projectID, definition); err != nil {
				t.Fatal(err)
			}
			review, err := database.ReviewSchema(ctx, admin, projectID, definition.Name)
			if err != nil {
				t.Fatal(err)
			}
			columns := []string{"id"}
			if definition.Name == target.Name {
				columns = append(columns, "source_id")
			}
			if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: definition.Name + "-public", Version: 1, Table: definition.Name, ExpectedFingerprint: review.Fingerprint,
				ReadExposure: &database.ReadExposure{Mode: "public", ReadColumns: columns, FilterColumns: columns}}, "apply"); err != nil {
				t.Fatal(err)
			}
		}
		var sourceID string
		if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			schema, _ := database.QuoteIdentifier(ns.Schema)
			if err := tx.QueryRowContext(ctx, "INSERT INTO "+schema+`."native_relation_source" (owner) VALUES ('alice') RETURNING id`).Scan(&sourceID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO "+schema+`."native_relation_target" (source_id,owner) VALUES ($1,'alice')`, sourceID)
			return err
		}, allow); err != nil {
			t.Fatal(err)
		}
		policy := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		original, err := store.LoadProjectPolicy(policy, allow)
		if err != nil {
			t.Fatal(err)
		}
		var document map[string]any
		if err := json.Unmarshal(original.Document, &document); err != nil {
			t.Fatal(err)
		}
		document["active"] = true
		installation := document["installations"].(map[string]any)[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
		installation["Config"] = map[string]any{"publishedReads": true}
		resources := map[string]any{}
		rules := document["access_rules"].([]any)
		for _, scope := range []struct{ operation, principal, id string }{
			{"database.published.public.list", "public", "native-public-list"},
			{"database.records.insert", "operator:root", "native-operator-insert"},
		} {
			route, exists := manifest.Route(scope.operation)
			if !exists {
				t.Fatal("missing route", scope.operation)
			}
			resources[route.Capability] = map[string]bool{"public_items": true}
			rules = append(rules, map[string]any{"id": scope.id, "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
				"principal": scope.principal, "plugin": manifest.ID, "version": manifest.Version, "operation": route.Operation, "capability": route.Capability, "resource": "public_items", "allowed": true,
			}})
		}
		readRoute, _ := manifest.Route("database.published.public.list")
		resources[readRoute.Capability] = map[string]bool{"public_items": true, source.Name: true, target.Name: true}
		rules = append(rules, map[string]any{"id": "native-related-list", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
			"principal": "public", "plugin": manifest.ID, "version": manifest.Version, "operation": readRoute.Operation, "capability": readRoute.Capability, "resource": target.Name, "allowed": true,
		}})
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
		revokeDuringWorker := false
		workerCalls := 0
		catalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, m := range []plugin.Manifest{accessManifest(t), manifest} {
				if err := r.Register(m); err != nil {
					t.Fatal(err)
				}
			}
			installAccessTestPlugin(t, r, projectID, manifest, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				workerCalls++
				var input struct{ Table string }
				if json.Unmarshal(req.Payload, &input) != nil || req.HostContext == nil || !req.HostContext.ProjectVerified {
					t.Fatal("worker approval lost verified context")
				}
				if revokeDuringWorker {
					installation["Config"] = map[string]any{"publishedReads": false}
					changed, err := json.Marshal(document)
					if err != nil {
						t.Fatal(err)
					}
					snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, changed, allow)
					if err != nil {
						t.Fatal(err)
					}
				}
				body, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": input.Table})
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: body}
			}})
			return r
		}
		first, second := catalog(), catalog()
		public := project.WithCaller(ctx, projectID, "public")
		operator := project.WithCaller(ctx, projectID, "operator:root")
		list := json.RawMessage(`{"table":"public_items","columns":["name"]}`)
		insert := json.RawMessage(`{"table":"public_items","fields":{"name":"native-policy","owner":"fixture"},"idempotency_key":"native-policy-insert"}`)
		const readPath = "/database/published/public/list"
		const insertPath = "/database/records/insert"
		if _, err := first.InvokePostgresDatabaseRoute(public, store, insertPath, insert, allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("anonymous operator route admitted: %v", err)
		}
		if workerCalls != 0 {
			t.Fatal("unauthorized request reached worker")
		}
		result, err := first.InvokePostgresDatabaseRoute(public, store, readPath, list, allow)
		var page struct{ Rows []map[string]any }
		if err != nil || json.Unmarshal(result.Payload, &page) != nil || len(page.Rows) != 1 || page.Rows[0]["name"] != "fixture" {
			t.Fatalf("native public read: %v", err)
		}
		// A target list grant alone is not enough to traverse a source.
		related, _ := json.Marshal(map[string]any{"table": target.Name, "related_to": map[string]string{
			"source_table": source.Name, "source_id": sourceID, "constraint": "native_relation_fk", "direction": "reverse",
		}})
		beforeCalls := workerCalls
		if response, err := first.InvokePostgresDatabaseRoute(public, store, readPath, related, allow); err == nil || response.Payload != nil || workerCalls != beforeCalls {
			t.Fatalf("ungranted source reached worker or SQL: %v", err)
		}
		getRoute, _ := manifest.Route("database.published.public.get")
		rules = append(rules, map[string]any{"id": "native-related-source", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
			"principal": "public", "plugin": manifest.ID, "version": manifest.Version, "operation": getRoute.Operation, "capability": getRoute.Capability, "resource": source.Name, "allowed": true,
		}})
		document["access_rules"] = rules
		encoded, err = json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, encoded, allow)
		if err != nil {
			t.Fatal(err)
		}
		result, err = first.InvokePostgresDatabaseRoute(public, store, readPath, related, allow)
		if err != nil || json.Unmarshal(result.Payload, &page) != nil || len(page.Rows) != 1 || page.Rows[0]["source_id"] != sourceID || page.Rows[0]["owner"] != nil {
			t.Fatalf("related public read: %s %v", result.Payload, err)
		}
		// Revocation after worker approval must deny the relationship result.
		revokeDuringWorker = true
		if response, err := second.InvokePostgresDatabaseRoute(public, store, readPath, related, allow); !errors.Is(err, plugin.ErrActorDenied) || response.Payload != nil {
			t.Fatalf("revoked relationship read: %v", err)
		}
		revokeDuringWorker = false
		snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, encoded, allow)
		if err != nil {
			t.Fatal(err)
		}
		revokeDuringWorker = true
		if response, err := second.InvokePostgresDatabaseRoute(public, store, readPath, list, allow); !errors.Is(err, plugin.ErrActorDenied) || response.Payload != nil {
			t.Fatalf("revoked policy returned worker result: %v", err)
		}
		revokeDuringWorker = false
		if _, err := first.InvokePostgresDatabaseRoute(public, store, readPath, list, allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("disabled publication gate admitted: %v", err)
		}
		snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, encoded, allow)
		if err != nil {
			t.Fatal(err)
		}
		// Abort specifically at SQL commit, after worker approval and the
		// native transaction has performed the proposed effect.
		checks := 0
		if _, err := first.InvokePostgresDatabaseRoute(operator, store, insertPath, insert, func() error {
			checks++
			if checks >= 6 {
				return plugin.ErrActorDenied
			}
			return nil
		}); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("revoked final operator authority admitted: %v", err)
		}
		created, err := first.InvokePostgresDatabaseRoute(operator, store, insertPath, insert, allow)
		var record struct{ Record map[string]any }
		if err != nil || json.Unmarshal(created.Payload, &record) != nil || record.Record["id"] == nil {
			t.Fatalf("native operator write: %v", err)
		}
		replay, err := second.InvokePostgresDatabaseRoute(operator, store, insertPath, insert, allow)
		var repeated struct{ Record map[string]any }
		if err != nil || json.Unmarshal(replay.Payload, &repeated) != nil || repeated.Record["id"] != record.Record["id"] {
			t.Fatalf("native operator replay: %v", err)
		}
		// Remove the fixture so the subsequent existing published-function
		// tests retain their original table contents and assertions.
		if err := store.WithinProject(operator, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			schema, _ := database.QuoteIdentifier(ns.Schema)
			_, err := tx.ExecContext(ctx, "DELETE FROM "+schema+`."public_items" WHERE id=$1::uuid`, record.Record["id"])
			return err
		}, allow); err != nil {
			t.Fatal(err)
		}
	})
}
