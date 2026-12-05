package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyDatabaseRelationshipsBroker(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("broker_cross_table_relationship_authorization", func(t *testing.T) {
		allow := func() error { return nil }
		parent := database.TableDefinition{
			Name: "broker_rel_boards",
			Columns: []database.ColumnDefinition{
				{Name: "title", Type: "string"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, parent); err != nil {
			t.Fatal(err)
		}
		child := database.TableDefinition{
			Name: "broker_rel_tasks",
			Columns: []database.ColumnDefinition{
				{Name: "board_id", Type: "uuid"},
				{Name: "title", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{
					Name:             "broker_rel_tasks_board_fk",
					Columns:          []string{"board_id"},
					ReferenceTable:   parent.Name,
					ReferenceColumns: []string{"id"},
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, child); err != nil {
			t.Fatal(err)
		}

		// Expose both tables as public for traversal verification.
		pRev, _ := database.ReviewSchema(ctx, admin, projectID, parent.Name)
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "broker-rel-boards-pub", Version: 1, Table: parent.Name, ExpectedFingerprint: pRev.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "public", ReadColumns: []string{"id", "title"}},
		}, "apply"); err != nil {
			t.Fatal(err)
		}
		cRev, _ := database.ReviewSchema(ctx, admin, projectID, child.Name)
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "broker-rel-tasks-pub", Version: 1, Table: child.Name, ExpectedFingerprint: cRev.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode:        "public",
				ReadColumns: []string{"id", "board_id", "title"},
				Relationships: []database.RelationshipExposure{{
					Name: "board", Constraint: "broker_rel_tasks_board_fk", Direction: "outgoing",
					TargetTable: parent.Name, Columns: []string{"board_id"}, TargetColumns: []string{"id"},
					ReadColumns: []string{"id", "title"},
				}},
			},
		}, "apply"); err != nil {
			t.Fatal(err)
		}

		// Seed one board and one task.
		seed := func(kind, payload string) string {
			cmd, _ := database.DecodeCommand(kind, []byte(payload))
			var raw json.RawMessage
			if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				var err error
				raw, err = cmd.Execute(ctx, tx, ns, "operator:root")
				return err
			}, allow); err != nil {
				t.Fatal(err)
			}
			var out struct{ Record struct{ ID string } }
			_ = json.Unmarshal(raw, &out)
			return out.Record.ID
		}
		boardID := seed("records.insert", `{"table":"broker_rel_boards","fields":{"title":"Public Board"},"idempotency_key":"br-board-1"}`)
		seed("records.insert", fmt.Sprintf(`{"table":"broker_rel_tasks","fields":{"board_id":%q,"title":"Public Task"},"idempotency_key":"br-task-1"}`, boardID))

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

		setPolicy := func(grantBoard bool) {
			cur, err := store.LoadProjectPolicy(policyCtx, allow)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			_ = json.Unmarshal(original.Document, &doc)
			doc["active"] = true
			inst := doc["installations"].(map[string]any)[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
			inst["Config"] = map[string]any{"publishedReads": true}
			pubRoute, _ := manifest.Route("database.published.public.list")
			tables := map[string]bool{child.Name: true}
			rules := []any{
				map[string]any{"id": "pub-tasks", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
					"principal": "public", "plugin": manifest.ID, "version": manifest.Version, "operation": pubRoute.Operation, "capability": pubRoute.Capability, "resource": child.Name, "allowed": true,
				}},
			}
			if grantBoard {
				tables[parent.Name] = true
				rules = append(rules, map[string]any{"id": "pub-boards", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab", "state": "active", "fields": map[string]any{
					"principal": "public", "plugin": manifest.ID, "version": manifest.Version, "operation": pubRoute.Operation, "capability": pubRoute.Capability, "resource": parent.Name, "allowed": true,
				}})
			}
			inst["Enabled"] = true
			inst["Draining"] = false
			grants := map[string]any{}
			for _, capName := range manifest.Capabilities {
				grants[capName] = true
			}
			inst["Grants"] = grants
			inst["Resources"] = map[string]any{pubRoute.Capability: tables}
			doc["access_rules"] = rules
			encoded, _ := json.Marshal(doc)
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

		pubCtx := project.WithCaller(ctx, projectID, "public")
		listPayload := json.RawMessage(fmt.Sprintf(`{"table":%q,"columns":["id","title"],"include":[{"name":"board","columns":["id","title"]}]}`, child.Name))

		// Without grant on broker_rel_boards, cross-table traversal must fail closed with ErrGrantDenied.
		setPolicy(false)
		if _, err := newCatalog().InvokePostgresDatabaseRoute(pubCtx, store, "/database/published/public/list", listPayload, allow); !errors.Is(err, plugin.ErrGrantDenied) {
			t.Fatalf("expected ErrGrantDenied without target table grant, got %v", err)
		}

		// With grants on both tables, traversal succeeds and returns nested board.
		setPolicy(true)
		resp, err := newCatalog().InvokePostgresDatabaseRoute(pubCtx, store, "/database/published/public/list", listPayload, allow)
		if err != nil {
			t.Fatalf("authorized cross-table traversal failed: %v", err)
		}
		var page struct{ Rows []map[string]any }
		if err := json.Unmarshal(resp.Payload, &page); err != nil || len(page.Rows) != 1 {
			t.Fatalf("unexpected traversal response: %s %v", string(resp.Payload), err)
		}
		board, ok := page.Rows[0]["board"].(map[string]any)
		if !ok || board["id"] != boardID || board["title"] != "Public Board" {
			t.Fatalf("unexpected nested board in broker response: %#v", page.Rows[0])
		}
	})
}
