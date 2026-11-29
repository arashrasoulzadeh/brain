package plugin_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
)

func TestDatabaseTransactionRequiresEachChildGrant(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := accessRegistry(t, m)
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	// sql.Open does not connect. Any admitted command is deliberately unable
	// to reach a real database; the authorization tests must deny earlier.
	pool, err := sql.Open("postgres", "postgres://127.0.0.1:1/denied?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := database.NewStore(pool, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.BindRelationalStorage(store); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	installAccessTestPlugin(t, r, "alpha", m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		calls.Add(1)
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: []byte(`{"approved":true,"operation":"database.records.transaction","table":""}`)}
	}})
	transaction, _ := m.Route("database.records.transaction")
	insert, _ := m.Route("database.records.insert")
	get, _ := m.Route("database.records.get")
	createAccessRule(t, r, "alpha", "batch-parent", "operator:root", m, transaction, "", true)
	createAccessRule(t, r, "alpha", "batch-insert", "operator:root", m, insert, "items", true)
	request := plugin.WorkerRequest{Protocol: 1, ProjectID: "alpha", PluginID: m.ID, Version: m.Version, Operation: transaction.Operation, Payload: []byte(`{"idempotency_key":"batch","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"first"}}},{"operation":"records.get","payload":{"table":"private_items","id":"00000000-0000-4000-8000-000000000001"}}]}`)}
	if _, err := r.InvokeAsOperator(request, "root"); !errors.Is(err, plugin.ErrActorDenied) || calls.Load() != 0 {
		t.Fatalf("batch parent permission bypassed child permission: %v, dispatched=%d", err, calls.Load())
	}
	createAccessRule(t, r, "alpha", "batch-get", "operator:root", m, get, "private_items", true)
	if err := r.GrantResource("alpha", m.ID, m.Version, get.Capability, "items"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.InvokeAsOperator(request, "root"); !errors.Is(err, plugin.ErrGrantDenied) || calls.Load() != 0 {
		t.Fatalf("batch child bypassed installation resource grant: %v, dispatched=%d", err, calls.Load())
	}
}

func TestDatabaseFunctionReadsRemainExplicitlyReadOnly(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"database.records.get", "database.records.list", "database.records.aggregate"} {
		route, exists := m.Route(op)
		if !exists || !route.FunctionRead {
			t.Fatalf("missing reviewed read route %s", op)
		}
	}
	for _, op := range []string{"database.records.insert", "database.records.transaction", "database.records.upsert"} {
		copyManifest := m
		copyManifest.Routes = append([]plugin.Route(nil), m.Routes...)
		for i := range copyManifest.Routes {
			if copyManifest.Routes[i].Operation == op {
				copyManifest.Routes[i].FunctionRead = true
			}
		}
		if err := plugin.ValidateManifestContract(copyManifest); err == nil {
			t.Fatalf("manifest accepted writable function read %s", op)
		}
	}
	r, _ := accessRegistry(t, m)
	if _, err := r.InvokeFunctionRead("alpha", "public", "database.records.get", json.RawMessage(`{"table":"items"}`), func(string) error { return nil }); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("public function assumed operator identity: %v", err)
	}
}

func TestRelationalDatabaseAdminManifestInventory(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	page, ok := m.AdminPageSpec("records")
	if !ok || page.LegacyRoute != "relational-database" || page.Inventory == nil ||
		page.Inventory.Kind != "table_names" || page.Inventory.SelectField != "table" ||
		page.Inventory.Capability != "database.schema.read" || page.Inventory.Operation != "database.tables.describe" {
		t.Fatalf("missing relational workspace contract: %+v", page)
	}
	for _, action := range page.Actions {
		if action.Operation == "database.tables.describe" && (action.Result == nil || action.Result.Type != "tabs") {
			t.Fatal("schema inspection must expose structured columns, indexes and constraints")
		}
	}
	for _, operation := range []string{"database.tables.list", "database.records.insert", "database.published.user.list"} {
		copyManifest, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
		if err != nil {
			t.Fatal(err)
		}
		copyManifest.Admin.Pages[0].Inventory.Operation = operation
		if err := plugin.ValidateManifestContract(copyManifest); err == nil {
			t.Fatalf("accepted unsafe inventory policy route: %s", operation)
		}
	}

	r, _ := accessRegistry(t, m)
	installAccessTestPlugin(t, r, "alpha", m, &contractWorker{ready: true})
	if err := r.BindRelationalStorage(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AdminInventoryAsOperator("root", "alpha", m.ID, m.Version, page.ID, "", 10); !errors.Is(err, plugin.ErrAdminInventoryUnavailable) {
		t.Fatalf("missing PostgreSQL must not fall back to SQLite inventory: %v", err)
	}
}
