package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyDatabaseCascadeAuthorization(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("cascade_broker_authorization_and_atomicity", func(t *testing.T) {
		parent := database.TableDefinition{
			Name: "broker_cascade_parents",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "string"},
				{Name: "code", Type: "string"},
			},
			UniqueConstraints: []database.UniqueDefinition{
				{Name: "broker_cascade_parents_uq", Columns: []string{"tenant", "code"}},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, parent); err != nil {
			t.Fatal(err)
		}
		child := database.TableDefinition{
			Name: "broker_cascade_children",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "string"},
				{Name: "parent_code", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{
					Name:             "broker_cascade_children_fk",
					Columns:          []string{"tenant", "parent_code"},
					ReferenceTable:   parent.Name,
					ReferenceColumns: []string{"tenant", "code"},
					OnDelete:         "cascade",
					OnUpdate:         "cascade",
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, child); err != nil {
			t.Fatal(err)
		}

		// Seed one parent and one child directly under operator context.
		allow := func() error { return nil }
		seed := func(kind, payload string) map[string]any {
			cmd, err := database.DecodeCommand(kind, []byte(payload))
			if err != nil {
				t.Fatal(err)
			}
			var raw json.RawMessage
			if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				var err error
				raw, err = cmd.Execute(ctx, tx, ns, "operator:root")
				return err
			}, allow); err != nil {
				t.Fatal(err)
			}
			var out map[string]any
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			return out
		}
		parentRec := seed("records.insert", `{"table":"broker_cascade_parents","fields":{"tenant":"t1","code":"k1"},"idempotency_key":"seed-parent"}`)["record"].(map[string]any)
		parentID := parentRec["id"].(string)
		childRec := seed("records.insert", `{"table":"broker_cascade_children","fields":{"tenant":"t1","parent_code":"k1"},"idempotency_key":"seed-child"}`)["record"].(map[string]any)
		childID := childRec["id"].(string)

		// Configure PostgreSQL policy with delete on parent ONLY (missing child delete grant).
		policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		original, err := store.LoadProjectPolicy(policyCtx, allow)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			cur, err := store.LoadProjectPolicy(policyCtx, allow)
			if err == nil {
				_, _ = store.ReplaceProjectPolicy(policyCtx, cur.Revision, original.Document, allow)
			}
		}()

		setPolicy := func(grantChildDelete bool, denyChildDelete bool) {
			cur, err := store.LoadProjectPolicy(policyCtx, allow)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(original.Document, &doc); err != nil {
				t.Fatal(err)
			}
			doc["active"] = true
			inst := doc["installations"].(map[string]any)[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
			delRoute, _ := manifest.Route("database.records.delete")
			getRoute, _ := manifest.Route("database.records.get")
			delTables := map[string]bool{parent.Name: true}
			if grantChildDelete {
				delTables[child.Name] = true
			}
			grants, _ := inst["Grants"].(map[string]any)
			if grants == nil {
				grants = map[string]any{}
			}
			grants[delRoute.Capability] = true
			grants[getRoute.Capability] = true
			inst["Grants"] = grants
			inst["Resources"] = map[string]any{
				delRoute.Capability: delTables,
				getRoute.Capability: map[string]bool{parent.Name: true, child.Name: true},
			}
			rules := []any{
				map[string]any{"id": "allow-parent-del", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
					"principal": "operator:root", "plugin": manifest.ID, "version": manifest.Version, "operation": delRoute.Operation, "capability": delRoute.Capability, "resource": parent.Name, "allowed": true,
				}},
				map[string]any{"id": "allow-parent-get", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab", "state": "active", "fields": map[string]any{
					"principal": "operator:root", "plugin": manifest.ID, "version": manifest.Version, "operation": getRoute.Operation, "capability": getRoute.Capability, "resource": parent.Name, "allowed": true,
				}},
				map[string]any{"id": "allow-child-get", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaac", "state": "active", "fields": map[string]any{
					"principal": "operator:root", "plugin": manifest.ID, "version": manifest.Version, "operation": getRoute.Operation, "capability": getRoute.Capability, "resource": child.Name, "allowed": true,
				}},
			}
			if grantChildDelete {
				rules = append(rules, map[string]any{"id": "allow-child-del", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaad", "state": "active", "fields": map[string]any{
					"principal": "operator:root", "plugin": manifest.ID, "version": manifest.Version, "operation": delRoute.Operation, "capability": delRoute.Capability, "resource": child.Name, "allowed": true,
				}})
			}
			if denyChildDelete {
				rules = append(rules, map[string]any{"id": "deny-child-del", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaae", "state": "active", "fields": map[string]any{
					"principal": "operator:root", "plugin": manifest.ID, "version": manifest.Version, "operation": delRoute.Operation, "capability": delRoute.Capability, "resource": child.Name, "allowed": false,
				}})
			}
			doc["access_rules"] = rules
			encoded, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.ReplaceProjectPolicy(policyCtx, cur.Revision, encoded, allow); err != nil {
				t.Fatal(err)
			}
		}

		newCatalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, m := range []plugin.Manifest{accessManifest(t), manifest} {
				if err := r.Register(m); err != nil {
					t.Fatal(err)
				}
			}
			installAccessTestPlugin(t, r, projectID, manifest, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				var in struct{ Table string }
				_ = json.Unmarshal(req.Payload, &in)
				p, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": in.Table})
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: p}
			}})
			return r
		}

		delPayload := json.RawMessage(fmt.Sprintf(`{"table":%q,"id":%q,"version":"1","idempotency_key":"broker-cascade-del"}`, parent.Name, parentID))
		getChildPayload := json.RawMessage(fmt.Sprintf(`{"table":%q,"id":%q}`, child.Name, childID))
		opCtx := project.WithCaller(ctx, projectID, "operator:root")
		const deletePath = "/database/records/delete"
		const getPath = "/database/records/get"

		// 1. Missing child delete grant must deny and leave both rows intact.
		setPolicy(false, false)
		if _, err := newCatalog().InvokePostgresDatabaseRoute(opCtx, store, deletePath, delPayload, allow); !errors.Is(err, plugin.ErrGrantDenied) {
			t.Fatalf("expected ErrGrantDenied without child delete grant, got %v", err)
		}
		if _, err := newCatalog().InvokePostgresDatabaseRoute(opCtx, store, getPath, getChildPayload, allow); err != nil {
			t.Fatalf("denied cascade deleted child row: %v", err)
		}

		// 2. Explicit child delete deny rule must deny and roll back atomically.
		setPolicy(true, true)
		if _, err := newCatalog().InvokePostgresDatabaseRoute(opCtx, store, deletePath, delPayload, allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("expected ErrActorDenied with child deny rule, got %v", err)
		}

		// 3. Server credential with delete grant on parent ONLY must deny cascade delete.
		credCtx := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		binding, _, err := store.IssueServerCredential(credCtx, []database.ServerCredentialGrant{
			{Database: "database", Table: parent.Name, Operation: "delete"},
		}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.WriteCompiledServerCredentialCommand(credCtx, binding, "records.delete", delPayload, allow); !errors.Is(err, database.ErrServerCredential) {
			t.Fatalf("server credential without child grant performed cascade delete: %v", err)
		}

		// 4. Operator with both parent and child delete grants succeeds and removes both rows atomically.
		setPolicy(true, false)
		if _, err := newCatalog().InvokePostgresDatabaseRoute(opCtx, store, deletePath, delPayload, allow); err != nil {
			t.Fatalf("authorized cascade delete failed: %v", err)
		}
		if _, err := newCatalog().InvokePostgresDatabaseRoute(opCtx, store, getPath, getChildPayload, allow); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("expected child row deleted after authorized cascade, got %v", err)
		}
	})
}
