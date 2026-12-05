package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresDeclaredModels(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, dbManifest plugin.Manifest) {
	t.Helper()
	t.Run("postgres_declared_models", func(t *testing.T) {
		allow := func() error { return nil }
		policy := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		original, err := store.LoadProjectPolicy(policy, allow)
		if err != nil {
			t.Fatal(err)
		}
		m := plugin.Manifest{ID: "modeltest", Version: "1", HostAPI: 1, Mount: "/modeltest", Capabilities: []string{"items"},
			Models: map[string]plugin.ModelSpec{"item": {Version: 1, Fields: map[string]string{"name": "string"}, Initial: "draft", Transitions: map[string]plugin.ModelTransition{"publish": {From: "draft", To: "published"}}}}}
		for _, action := range []string{"create", "read", "list", "update", "delete", "transition"} {
			route := &plugin.ModelRoute{Name: "item", Action: action}
			if action == "transition" {
				route.Transition = "publish"
			}
			m.Routes = append(m.Routes, plugin.Route{Operation: action, Function: action, Capability: "items", Helper: "host.model", Model: route, Method: "POST", Path: "/" + action, Auth: "operator"})
		}
		catalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, manifest := range []plugin.Manifest{accessManifest(t), dbManifest, m} {
				if err := r.Register(manifest); err != nil {
					t.Fatal(err)
				}
			}
			return r
		}
		first, second := catalog(), catalog()
		var document map[string]any
		if err := json.Unmarshal(original.Document, &document); err != nil {
			t.Fatal(err)
		}
		document["active"] = true
		document["installations"].(map[string]any)[projectID+":"+m.ID+"@"+m.Version] = plugin.Installation{ProjectID: projectID, PluginID: m.ID, Version: m.Version, Enabled: true, Grants: map[string]bool{"items": true}}
		document["readiness"].(map[string]any)[m.ID+"@"+m.Version] = true
		rules := document["access_rules"].([]any)
		for _, route := range m.Routes {
			rules = append(rules, map[string]any{"id": "model-" + route.Operation, "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "state": "active", "fields": map[string]any{
				"principal": "operator:root", "plugin": m.ID, "version": m.Version, "operation": route.Operation, "capability": route.Capability, "resource": "item", "allowed": true,
			}})
		}
		document["access_rules"] = rules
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
				t.Errorf("restore fixture policy: %v", err)
			}
		}()
		operator := project.WithCaller(ctx, projectID, "operator:root")
		request := func(operation, payload string) plugin.WorkerRequest {
			return plugin.WorkerRequest{Protocol: 1, ProjectID: projectID, PluginID: m.ID, Version: m.Version, Operation: operation, Payload: []byte(payload)}
		}
		run := func(r *plugin.Registry, operation, payload string) (plugin.WorkerResponse, error) {
			return r.InvokePostgresDeclaredModel(operator, store, request(operation, payload), allow)
		}
		if _, err := first.InvokePostgresDeclaredModel(project.WithCaller(ctx, projectID, "public"), store, request("list", "{}"), allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("anonymous model access: %v", err)
		}
		if _, err := run(first, "list", "{}"); !errors.Is(err, plugin.ErrModelSchema) {
			t.Fatalf("unseeded model treated as empty: %v", err)
		}
		path := filepath.Join(t.TempDir(), "models.sqlite")
		projects, err := project.NewSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		defer projects.Close()
		if err := projects.Create(projectID); err != nil {
			t.Fatal(err)
		}
		legacy := plugin.NewRegistry(1)
		if err := legacy.Register(m); err != nil {
			t.Fatal(err)
		}
		storage, err := plugin.OpenSQLiteStorage(path)
		if err != nil {
			t.Fatal(err)
		}
		defer storage.Close()
		if err := legacy.BindSQLiteStorage(storage); err != nil {
			t.Fatal(err)
		}
		installAccessTestPlugin(t, legacy, projectID, m, &contractWorker{ready: true})
		if _, err := legacy.InvokeAsOperator(request("create", `{"id":"legacy","fields":{"name":"imported"}}`), "root"); err != nil {
			t.Fatal(err)
		}
		source, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		seed := func(r *plugin.Registry) (plugin.DeclaredModelSeedResult, error) {
			return r.SeedLegacyDeclaredModel(operator, source, store, snapshot.Revision, m.ID, m.Version, "item", allow)
		}
		imported, err := seed(first)
		if err != nil || imported.Records != 1 || imported.Reused || len(imported.SHA256) != 64 {
			t.Fatalf("model seed: %+v %v", imported, err)
		}
		repeatedSeed, err := seed(second)
		if err != nil || !repeatedSeed.Reused || repeatedSeed.SHA256 != imported.SHA256 {
			t.Fatalf("model seed retry: %+v %v", repeatedSeed, err)
		}
		importedRecord, err := run(second, "read", `{"id":"legacy"}`)
		var importedView struct {
			Revision string
			Fields   map[string]any
		}
		if err != nil || json.Unmarshal(importedRecord.Payload, &importedView) != nil || importedView.Fields["name"] != "imported" {
			t.Fatalf("imported model read: %v", err)
		}
		if _, err := run(first, "delete", `{"id":"legacy","revision":"`+importedView.Revision+`"}`); err != nil {
			t.Fatal(err)
		}
		if _, err := seed(second); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("model import overwrote a changed destination: %v", err)
		}
		calls := 0
		if _, err := first.InvokePostgresDeclaredModel(operator, store, request("create", `{"id":"one","fields":{"name":"denied"}}`), func() error {
			calls++
			if calls >= 5 {
				return plugin.ErrActorDenied
			}
			return nil
		}); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("failed commit guard: %v", err)
		}
		created, err := run(first, "create", `{"id":"one","fields":{"name":"first"}}`)
		var record struct {
			Revision string
			State    string
			Fields   map[string]any
		}
		if err != nil || json.Unmarshal(created.Payload, &record) != nil || record.State != "draft" || record.Revision == "" {
			t.Fatalf("model create after rollback: %v", err)
		}
		if _, err := run(second, "create", `{"id":"one","fields":{"name":"duplicate"}}`); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("duplicate model ID admitted: %v", err)
		}
		read, err := run(second, "read", `{"id":"one"}`)
		var copyRecord struct{ Revision string }
		if err != nil || json.Unmarshal(read.Payload, &copyRecord) != nil || copyRecord.Revision != record.Revision {
			t.Fatalf("independent host model read: %v", err)
		}
		old := record.Revision
		published, err := run(second, "transition", `{"id":"one","revision":"`+old+`"}`)
		if err != nil || json.Unmarshal(published.Payload, &record) != nil || record.State != "published" || record.Revision == old {
			t.Fatalf("model transition: %v", err)
		}
		if _, err := run(first, "delete", `{"id":"one","revision":"`+old+`"}`); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale model delete admitted: %v", err)
		}
		updated, err := run(first, "update", `{"id":"one","revision":"`+record.Revision+`","fields":{"name":"updated"}}`)
		if err != nil || json.Unmarshal(updated.Payload, &record) != nil || record.Fields["name"] != "updated" {
			t.Fatalf("model update: %v", err)
		}
		page, err := run(second, "list", "{}")
		var rows []json.RawMessage
		if err != nil || json.Unmarshal(page.Payload, &rows) != nil || len(rows) != 1 {
			t.Fatalf("model list: %v", err)
		}
		// Native RLS must hide host model rows from ordinary application
		// transactions and from a different declared model scope.
		hidden := func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			schema, _ := database.QuoteIdentifier(ns.Schema)
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_model_records"`).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return errors.New("model rows escaped host scope")
			}
			return nil
		}
		if err := store.WithinProject(operator, true, hidden, allow); err != nil {
			t.Fatal(err)
		}
		if err := store.WithinProjectModel(operator, snapshot, m.ID, "other", func(database.ProjectPolicySnapshot) error { return nil }, func(ctx context.Context, tx *sql.Tx, table string) error {
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return errors.New("model scope crossed")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		// A manifest schema-version mismatch fails closed, not a silent
		// migration. Version changes require a separate reviewed migration.
		ns, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_model_records" SET schema_version=2 WHERE plugin_id=$1`, m.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := run(first, "read", `{"id":"one"}`); !errors.Is(err, plugin.ErrModelSchema) {
			t.Fatalf("unmigrated schema admitted: %v", err)
		}
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_model_records" SET schema_version=1 WHERE plugin_id=$1`, m.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := run(second, "delete", `{"id":"one","revision":"`+record.Revision+`"}`); err != nil {
			t.Fatalf("model delete: %v", err)
		}
		if _, err := run(first, "read", `{"id":"one"}`); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("deleted model visible: %v", err)
		}
	})
}
