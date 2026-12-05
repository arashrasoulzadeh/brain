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

func verifyPostgresDatabaseRoutes(t *testing.T, ctx context.Context, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("postgres_policy_database_routes", func(t *testing.T) {
		allow := func() error { return nil }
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
