package plugin_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	brainadmin "brain/internal/admin"
	"brain/internal/database"
	"brain/internal/execution"
	"brain/internal/operator"
	"brain/internal/plugin"
)

type publishedDatabaseExecutor func(context.Context, execution.Request) (execution.Result, error)

func (f publishedDatabaseExecutor) Execute(ctx context.Context, req execution.Request) (execution.Result, error) {
	return f(ctx, req)
}

// Real PostgreSQL RLS and durable authorization with fixture worker replies.
// The Synapse lease and native runtime boundaries have separate tests.
func TestDatabasePublishedFunctionPostgres(t *testing.T) {
	testDatabasePublishedFunction(t, false)
}

func TestDatabasePublishedFunctionRuntime(t *testing.T) {
	if os.Getenv("BRAIN_TEST_DATABASE_RUNTIME") != "1" {
		t.Skip("requires disposable PostgreSQL and native sandbox runtime")
	}
	if os.Getenv("BRAIN_TEST_POSTGRES_DSN") == "" {
		t.Fatal("BRAIN_TEST_POSTGRES_DSN is required for native integration")
	}
	testDatabasePublishedFunction(t, true)
}

func testDatabasePublishedFunction(t *testing.T, native bool) {
	t.Helper()
	dsn := os.Getenv("BRAIN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set BRAIN_TEST_POSTGRES_DSN to an isolated PostgreSQL integration database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cfg := database.PoolConfig{MaxOpen: 4, MaxIdle: 2, MaxLifetime: time.Minute, IdleTimeout: time.Minute}
	admin, err := database.OpenPool(ctx, dsn, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var entropy [12]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(entropy[:])
	projectID, login := "function-"+suffix, "function_login_"+suffix
	quotedLogin, _ := database.QuoteIdentifier(login)
	ns, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := database.QuoteIdentifier(ns.Schema)
	if _, err := admin.ExecContext(ctx, "CREATE ROLE "+quotedLogin+" LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+suffix+"'"); err != nil {
		t.Fatal("create isolated function runtime role failed")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Error("function schema cleanup failed")
		}
		for _, name := range []string{ns.Runtime, ns.Writer, ns.Owner, login} {
			role, _ := database.QuoteIdentifier(name)
			if _, err := admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+role); err != nil {
				t.Error("function role cleanup failed")
			}
		}
	}()
	if err := database.Provision(ctx, admin, projectID, login); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"items", "public_items"} {
		table := database.TableDefinition{Name: name, Columns: []database.ColumnDefinition{
			{Name: "owner", Type: "string"}, {Name: "name", Type: "string"},
		}}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, table); err != nil {
			t.Fatal(err)
		}
		review, err := database.ReviewSchema(ctx, admin, projectID, name)
		if err != nil {
			t.Fatal(err)
		}
		policy := database.ReadExposure{Mode: "public", ReadColumns: []string{"id", "name"}}
		if name == "items" {
			policy = database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "name"},
				Writes: &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"name"}, UpdateColumns: []string{"name"}, AllowDelete: true}}
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: name + "-policy", Version: 1, Table: name, ExpectedFingerprint: review.Fingerprint, ReadExposure: &policy}, "apply"); err != nil {
			t.Fatal(err)
		}
		quoted, _ := database.QuoteIdentifier(name)
		if _, err := admin.ExecContext(ctx, "INSERT INTO "+schema+"."+quoted+" (owner,name) VALUES ($1,$2)", projectID+":bob", "fixture"); err != nil {
			t.Fatal(err)
		}
		if native && name == "items" {
			review, err := database.ReviewSchema(ctx, admin, projectID, name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "items-capture", Version: 2, Table: name, ExpectedFingerprint: review.Fingerprint, Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}}}, "apply"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if native {
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
			t.Fatal(err)
		}
	}
	runtimeURL, err := url.Parse(dsn)
	if err != nil || runtimeURL.Host == "" {
		t.Fatal("integration DSN must be a PostgreSQL URL")
	}
	runtimeURL.User = url.UserPassword(login, suffix)
	pool, err := database.OpenPool(ctx, runtimeURL.String(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	functions, err := plugin.LoadManifest("../../plugins/functions/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, storage := accessRegistry(t, m, auth, functions)
	seedVerifiedSession(t, storage, projectID)
	installAccessTestPlugin(t, r, projectID, accessManifest(t), &contractWorker{ready: true})
	installAccessTestPlugin(t, r, projectID, auth, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		payload, _ := json.Marshal(map[string]string{"userId": projectID + ":alice"})
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}})
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, projectID, "auth-host", "host", auth, identity, "", true)
	if err := r.BindRelationalStorage(store); err != nil {
		t.Fatal(err)
	}
	installAccessTestPlugin(t, r, projectID, m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		var input struct{ Table string }
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			t.Fatal(err)
		}
		payload, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": input.Table})
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}})
	installAccessTestPlugin(t, r, projectID, functions, &contractWorker{ready: true})
	principal := "user:" + projectID + ":alice"
	var ownerReadRevision string
	for _, scope := range []struct{ operation, actor, table, rule string }{
		{"database.published.public.list", "public", "public_items", "public-read"},
		{"database.published.user.list", principal, "items", "owner-read"},
		{"database.published.user.insert", principal, "items", "owner-insert"},
		{"database.published.user.get", principal, "items", "owner-get"},
		{"database.published.user.update", principal, "items", "owner-update"},
		{"database.published.user.delete", principal, "items", "owner-delete"},
	} {
		route, exists := m.Route(scope.operation)
		if !exists {
			t.Fatal("missing route", scope.operation)
		}
		if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, scope.table); err != nil {
			t.Fatal(err)
		}
		revision := createAccessRule(t, r, projectID, scope.rule, scope.actor, m, route, scope.table, true)
		if scope.rule == "owner-read" {
			ownerReadRevision = revision
		}
	}
	publish, _ := functions.Route("functions.publish")
	call, _ := functions.Route("functions.call")
	createAccessRule(t, r, projectID, "function-publish", "operator:root", functions, publish, "sample", true)
	logs, _ := functions.Route("functions.logs")
	createAccessRule(t, r, projectID, "function-logs", "operator:root", functions, logs, "sample", true)
	createAccessRule(t, r, projectID, "public-function", "public", functions, call, "sample", true)
	createAccessRule(t, r, projectID, "owner-function", principal, functions, call, "sample", true)
	config := map[string]interface{}{"publishedReads": true, "publishedWrites": true, "functionWrites": true}
	if native {
		config["publishedSubscriptions"] = true
		config["observationDelivery"] = true
		for _, scope := range []struct{ operation, actor, rule string }{
			{"database.published.user.watch.open", principal, "watch-open"},
			{"database.published.user.watch.poll", principal, "watch-poll"},
			{"database.published.user.watch.close", principal, "watch-close"},
			{"database.changes.list", "host", "watch-capture"},
		} {
			route, exists := m.Route(scope.operation)
			if !exists {
				t.Fatal("missing route", scope.operation)
			}
			if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, "items"); err != nil {
				t.Fatal(err)
			}
			createAccessRule(t, r, projectID, scope.rule, scope.actor, m, route, "items", true)
		}
	}
	if err := r.Configure(projectID, m.ID, m.Version, config); err != nil {
		t.Fatal(err)
	}

	if !native {
		verifyLegacyProjectPolicySeed(t, ctx, store, projectID, m)
		verifyPostgresDatabaseRoutes(t, ctx, store, projectID, m)
		verifyPostgresUserDatabaseRoutes(t, ctx, store, projectID, m, auth)
		verifyPostgresDeclaredModels(t, ctx, admin, store, projectID, m)
		verifyDatabaseCascadeAuthorization(t, ctx, admin, store, projectID, m)
		verifyDatabaseRelationshipsBroker(t, ctx, admin, store, projectID, m)
		verifyPostgresMultiHostObservationDispatcher(t, ctx, admin, store, projectID, m, auth, functions)
		verifyDurableFunctionsDispatcherAndWorkflows(t, ctx, admin, store, projectID, m, auth, functions)
		verifyPostgresCredentialPolicy(t, ctx, admin, store, projectID, m)
		verifyServerCredentialBrokerPostgres(t, ctx, r, store, projectID, m)
		verifyReviewedServerRead(t, ctx, admin, r, store, projectID, m)
		verifyReviewedServerWrites(t, ctx, admin, r, store, projectID, m)
	}
	if native {
		testPublishedDatabaseRuntime(t, ctx, r, storage, projectID, m, ownerReadRevision)
		return
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})
	service := brainadmin.NewLifecycleService(nil, r)
	catalog, err := execution.NewCatalog(16, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	operation := "database.records.list"
	payload := json.RawMessage(`{"table":"public_items"}`)
	failAfterStage := false
	revokeAfterRead := false
	var seen json.RawMessage
	actor := operator.Actor{Kind: operator.ActorOperator, ID: "root"}
	executor := publishedDatabaseExecutor(func(ctx context.Context, req execution.Request) (execution.Result, error) {
		handler := execution.HostHandler(ctx)
		if handler == nil || req.ProjectID != projectID || req.Auth.OriginalCaller != req.Auth.Caller {
			t.Fatal("published host handler lost its original caller")
		}
		raw, err := handler(execution.WithParent(ctx, req), operation, payload)
		if err != nil {
			return execution.Result{}, err
		}
		seen = raw
		if revokeAfterRead {
			if err := service.UpdateFunctionPermissions(actor, projectID, "sample", nil, true); err != nil {
				t.Fatal(err)
			}
		}
		if failAfterStage {
			return execution.Result{ID: req.ID, WorkerID: "test", Status: execution.Failed, Error: &execution.Failure{Code: "function_error"}}, nil
		}
		output, _ := json.Marshal(map[string]json.RawMessage{"result": raw})
		return execution.Result{ID: req.ID, WorkerID: "test", Status: execution.Succeeded, Output: output}, nil
	})
	if err := service.BindFunctionExecution(catalog, executor, execution.Runtime{Kind: execution.UserFunctionRuntimeKind, Profile: "test"}); err != nil {
		t.Fatal(err)
	}
	const source = "export const config = { method: 'POST' }; export default () => []"
	permissions := []string{"database.published.read:public_items", "database.published.read:items", "database.published.insert:items", "database.published.update:items", "database.published.delete:items"}
	if _, err := service.CreateFunctionDraftWithSettings(actor, projectID, "sample", source, 1, false, permissions, "POST"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishFunction(actor, projectID, "sample", "POST"); err != nil {
		t.Fatal(err)
	}
	public := func() (map[string]any, error) {
		return service.PublicInvokeFunctionContext(ctx, projectID, "sample", "POST", nil)
	}
	user := func() (map[string]any, error) {
		return service.PublicInvokeFunctionWithSessionContext(ctx, projectID, "sample", "POST", nil, "valid-session")
	}
	assertRows := func(want int) {
		t.Helper()
		var result struct{ Rows []map[string]json.RawMessage }
		if err := json.Unmarshal(seen, &result); err != nil || len(result.Rows) != want {
			t.Fatalf("unexpected row count: want %d, got %d: %v", want, len(result.Rows), err)
		}
		for _, row := range result.Rows {
			if _, leaked := row["owner"]; leaked {
				t.Fatal("hidden owner leaked")
			}
		}
	}
	if _, err := public(); err != nil {
		t.Fatal(err)
	}
	assertRows(1)
	// A second host can change durable policy without updating the first
	// host's registry. The original host must not return rows using its
	// stale publication gate, even though its local worker is still ready.
	other := plugin.NewRegistry(1)
	for _, manifest := range r.RegisteredManifests() {
		if err := other.Register(manifest); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.BindRegistryStorage(storage); err != nil {
		t.Fatal(err)
	}
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := public(); err == nil {
		t.Fatal("stale host returned rows after durable publication revocation")
	}
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := public(); err != nil {
		t.Fatal(err)
	}
	assertRows(1)
	if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := public(); err == nil {
		t.Fatal("disabled read gate admitted published function")
	}
	if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedReads": true}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []json.RawMessage{
		json.RawMessage(`{"table":"public_items","project_id":"another-project"}`),
		json.RawMessage(`{"table":"public_items","projectId":"another-project"}`),
		json.RawMessage(`{"table":"_brain_schema_registry"}`),
		json.RawMessage(`{"table":"public_items","columns":["owner"]}`),
	} {
		payload = invalid
		if _, err := public(); err == nil {
			t.Fatal("invalid public database request admitted")
		}
	}
	payload = json.RawMessage(`{"table":"items"}`)
	if _, err := public(); err == nil {
		t.Fatal("anonymous caller read owner table")
	}
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	assertRows(0)
	operation, payload = "database.records.insert", json.RawMessage(`{"table":"items","fields":{"name":"owned"},"idempotency_key":"one"}`)
	if _, err := public(); err == nil {
		t.Fatal("anonymous mutation admitted")
	}
	failAfterStage = true
	if _, err := user(); err == nil {
		t.Fatal("failed function committed a stage")
	}
	failAfterStage = false
	revokeAfterRead = true
	if _, err := user(); err == nil {
		t.Fatal("mutation committed after its pinned permission was revoked during execution")
	}
	revokeAfterRead = false
	if err := service.UpdateFunctionPermissions(actor, projectID, "sample", permissions, true); err != nil {
		t.Fatal(err)
	}
	operation, payload = "database.records.list", json.RawMessage(`{"table":"items"}`)
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	assertRows(0)
	operation, payload = "database.records.insert", json.RawMessage(`{"table":"items","fields":{"name":"owned"},"idempotency_key":"one"}`)
	for _, gate := range []string{"publishedWrites", "functionWrites"} {
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{gate: false}); err != nil {
			t.Fatal(err)
		}
		if _, err := user(); err == nil {
			t.Fatalf("disabled %s admitted function mutation", gate)
		}
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{gate: true}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := user()
	if err != nil || result["database_transaction"] == nil {
		t.Fatalf("missing mutation receipt: %v", err)
	}
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	operation, payload = "database.records.list", json.RawMessage(`{"table":"items"}`)
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	assertRows(1)
	var snapshot struct {
		Rows []struct {
			ID      string `json:"id"`
			Version string `json:"_brain_version"`
		}
	}
	if err := json.Unmarshal(seen, &snapshot); err != nil || len(snapshot.Rows) != 1 || snapshot.Rows[0].ID == "" || snapshot.Rows[0].Version != "1" {
		t.Fatal("missing owner record identity", err)
	}
	id := snapshot.Rows[0].ID
	encode := func(fields map[string]any) json.RawMessage {
		t.Helper()
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	operation = "database.records.get"
	payload = encode(map[string]any{"table": "items", "id": id})
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	var record struct {
		Record map[string]any
	}
	if err := json.Unmarshal(seen, &record); err != nil || record.Record["name"] != "owned" || record.Record["owner"] != nil {
		t.Fatal("invalid authorized get", err)
	}
	operation = "database.records.update"
	payload = encode(map[string]any{"table": "items", "id": id, "version": "1", "fields": map[string]string{"name": "updated"}, "idempotency_key": "update"})
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	if _, err := user(); err != nil {
		t.Fatal("update retry failed", err)
	}
	payload = encode(map[string]any{"table": "items", "id": id, "version": "1", "fields": map[string]string{"name": "stale"}, "idempotency_key": "stale"})
	if _, err := user(); err == nil {
		t.Fatal("stale optimistic version admitted")
	}
	operation = "database.records.get"
	payload = encode(map[string]any{"table": "items", "id": id})
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(seen, &record); err != nil || record.Record["name"] != "updated" || record.Record["_brain_version"] != "2" {
		t.Fatal("unexpected post-update record", err)
	}
	operation = "database.records.delete"
	payload = encode(map[string]any{"table": "items", "id": id, "version": "2", "idempotency_key": "delete"})
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	if _, err := user(); err != nil {
		t.Fatal("delete retry failed", err)
	}
	operation, payload = "database.records.list", json.RawMessage(`{"table":"items"}`)
	if _, err := user(); err != nil {
		t.Fatal(err)
	}
	assertRows(0)
	revokeAfterRead = true
	if _, err := user(); err == nil {
		t.Fatal("data returned after a permission was revoked during execution")
	}
	revokeAfterRead = false
	if _, err := user(); err == nil {
		t.Fatal("revoked published permission admitted")
	}
	digest := sha256.Sum256([]byte("valid-session"))
	if err := storage.PutState(projectID, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": projectID, "username": "alice", "expiresAt": int64(1)}); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateFunctionPermissions(actor, projectID, "sample", permissions, true); err != nil {
		t.Fatal(err)
	}
	if _, err := user(); err == nil {
		t.Fatal("expired session admitted")
	}
	records, err := service.ListFunctionLogs(actor, projectID, "sample")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range records {
		for _, step := range entry.Steps {
			if step.Name == "published database bridge" && step.Status == "failed" && step.Reason != "" && step.Error == execution.ErrHostCallDenied.Error() {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("missing sanitized operator database denial diagnostic")
	}

	// Exercise the trusted operator transaction boundary with real PostgreSQL,
	// not only an unreachable connection or a worker approval fixture.
	invokeRoute, _ := functions.Route("functions.invoke")
	transactionRoute, _ := m.Route("database.records.transaction")
	insertRoute, _ := m.Route("database.records.insert")
	createAccessRule(t, r, projectID, "operator-function", "operator:root", functions, invokeRoute, "sample", true)
	createAccessRule(t, r, projectID, "operator-transaction", "operator:root", m, transactionRoute, "", true)
	operatorInsertRevision := createAccessRule(t, r, projectID, "operator-insert", "operator:root", m, insertRoute, "public_items", true)
	if err := r.GrantResource(projectID, m.ID, m.Version, insertRoute.Capability, "public_items"); err != nil {
		t.Fatal(err)
	}
	batch := json.RawMessage(`{"idempotency_key":"operator-batch","operations":[{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator fixture","owner":"operator:root"}}}]}`)
	allow := func(capability string) error {
		if capability != transactionRoute.Capability && capability != insertRoute.Capability {
			t.Fatalf("unexpected transaction capability: %s", capability)
		}
		return nil
	}
	for i := 0; i < 2; i++ {
		response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", batch, allow)
		if err != nil || !response.Success || !json.Valid(response.Payload) {
			t.Fatalf("operator transaction attempt %d: %v", i, err)
		}
	}
	var count int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."public_items" WHERE name=$1`, "operator fixture").Scan(&count); err != nil || count != 1 {
		t.Fatalf("transaction retry committed %d rows: %v", count, err)
	}

	// The fourth parent authorization is inside WithinProject, after the
	// transaction body has run: initial admission, invocation-context
	// construction and post-worker admission precede it. Reject there and
	// verify that neither the row nor its idempotency receipt is committed.
	guardBatch := json.RawMessage(`{"idempotency_key":"operator-final-guard","operations":[{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator final guard","owner":"operator:root"}}}]}`)
	assertReceiptCount := func(key string, want int) {
		t.Helper()
		digest := sha256.Sum256([]byte("sample\x00" + key))
		boundKey := "function-" + hex.EncodeToString(digest[:])
		var receipts int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_idempotency" WHERE actor_id=$1 AND operation=$2 AND resource=$3 AND retry_key=$4`, "operator:root", "records.transaction", "transaction", boundKey).Scan(&receipts); err != nil || receipts != want {
			t.Fatalf("transaction %s stored %d receipts, want %d: %v", key, receipts, want, err)
		}
	}
	assertGuardRows := func(want int) {
		t.Helper()
		var rows int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."public_items" WHERE name=$1`, "operator final guard").Scan(&rows); err != nil || rows != want {
			t.Fatalf("final guard committed %d rows, want %d: %v", rows, want, err)
		}
		assertReceiptCount("operator-final-guard", want)
	}
	for _, denied := range []string{transactionRoute.Capability, insertRoute.Capability} {
		parentChecks := 0
		guardDenied := false
		guard := func(capability string) error {
			if err := allow(capability); err != nil {
				return err
			}
			if capability == transactionRoute.Capability {
				parentChecks++
			}
			if parentChecks == 4 && capability == denied {
				guardDenied = true
				return plugin.ErrGrantDenied
			}
			return nil
		}
		response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", guardBatch, guard)
		if !errors.Is(err, plugin.ErrGrantDenied) || !guardDenied || response.Success || len(response.Payload) != 0 {
			t.Fatalf("final guard did not reject %s: checks=%d denied=%t err=%v", denied, parentChecks, guardDenied, err)
		}
		assertGuardRows(0)
	}
	for i := 0; i < 2; i++ {
		response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", guardBatch, allow)
		if err != nil || !response.Success || !json.Valid(response.Payload) {
			t.Fatalf("retry after final guard rollback %d: %v", i, err)
		}
		assertGuardRows(1)
	}

	// A later child must roll back earlier writes and must not reserve the
	// batch retry key. The second insert deliberately violates NOT NULL.
	partialBatch := json.RawMessage(`{"idempotency_key":"operator-partial","operations":[{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator partial first","owner":"operator:root"}}},{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator partial second"}}}]}`)
	assertPartialRows := func(want int) {
		t.Helper()
		var rows int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."public_items" WHERE name IN ($1,$2)`, "operator partial first", "operator partial second").Scan(&rows); err != nil || rows != want {
			t.Fatalf("partial transaction committed %d rows, want %d: %v", rows, want, err)
		}
	}
	response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", partialBatch, allow)
	if !errors.Is(err, plugin.ErrModelConflict) || response.Success || len(response.Payload) != 0 {
		t.Fatalf("constraint failure did not reject whole batch: %v", err)
	}
	assertPartialRows(0)
	assertReceiptCount("operator-partial", 0)
	fixedBatch := json.RawMessage(`{"idempotency_key":"operator-partial","operations":[{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator partial first","owner":"operator:root"}}},{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator partial second","owner":"operator:root"}}}]}`)
	var savedIDs []string
	for i := 0; i < 2; i++ {
		response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", fixedBatch, allow)
		var receipt struct {
			Results []struct {
				Record struct {
					ID string `json:"id"`
				} `json:"record"`
			} `json:"results"`
		}
		if err != nil || !response.Success || json.Unmarshal(response.Payload, &receipt) != nil || len(receipt.Results) != 2 {
			t.Fatalf("corrected batch attempt %d did not return two records: %v", i, err)
		}
		for j, result := range receipt.Results {
			if result.Record.ID == "" {
				t.Fatal("transaction receipt missing record identity")
			}
			if i == 0 {
				savedIDs = append(savedIDs, result.Record.ID)
			} else if result.Record.ID != savedIDs[j] {
				t.Fatal("replayed receipt changed record identity")
			}
		}
		assertPartialRows(2)
		assertReceiptCount("operator-partial", 1)
	}
	if response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", partialBatch, allow); !errors.Is(err, plugin.ErrModelConflict) || response.Success || len(response.Payload) != 0 {
		t.Fatalf("changed batch replay did not reject conflicting digest: %v", err)
	}
	assertPartialRows(2)
	assertReceiptCount("operator-partial", 1)

	// Exercise the saved function revision and permission guard through the
	// scheduled operator entry point, rather than calling the registry alone.
	operation = "database.records.transaction"
	payload = json.RawMessage(`{"idempotency_key":"operator-draft","operations":[{"operation":"records.insert","payload":{"table":"public_items","fields":{"name":"operator draft","owner":"operator:root"}}}]}`)
	draftPermissions := []string{transactionRoute.Capability, insertRoute.Capability}
	setPermissions := func(permissions []string) {
		t.Helper()
		if err := service.UpdateFunctionPermissions(actor, projectID, "sample", permissions, true); err != nil {
			t.Fatal(err)
		}
	}
	runDraft := func() (map[string]any, error) {
		return service.RunFunctionDraftContext(ctx, actor, projectID, "sample", source, nil)
	}
	assertDraftRows := func(want int) {
		t.Helper()
		var rows int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."public_items" WHERE name=$1`, "operator draft").Scan(&rows); err != nil || rows != want {
			t.Fatalf("operator draft committed %d rows, want %d: %v", rows, want, err)
		}
	}
	setPermissions(draftPermissions[:1])
	if _, err := runDraft(); err == nil {
		t.Fatal("operator draft committed without child permission")
	}
	assertDraftRows(0)
	setPermissions(draftPermissions)
	revokeAfterRead = true
	if _, err := runDraft(); err == nil {
		t.Fatal("operator draft committed after saved permissions were revoked")
	}
	revokeAfterRead = false
	assertDraftRows(0)
	setPermissions(draftPermissions)
	failAfterStage = true
	if _, err := runDraft(); err == nil {
		t.Fatal("failed operator draft committed its staged transaction")
	}
	failAfterStage = false
	assertDraftRows(0)
	if _, err := service.RunFunctionDraftContext(ctx, actor, projectID, "sample", source+"\n// unsaved revision", nil); err == nil {
		t.Fatal("unsaved function revision committed a transaction")
	}
	assertDraftRows(0)
	for i := 0; i < 2; i++ {
		result, err := runDraft()
		if err != nil || result["database_transaction"] == nil {
			t.Fatalf("operator draft transaction attempt %d: %v", i, err)
		}
		assertDraftRows(1)
	}
	setPermissions(draftPermissions[:1])
	if _, err := runDraft(); err == nil {
		t.Fatal("retry exposed a transaction receipt after child permission revocation")
	}
	assertDraftRows(1)

	// A saved receipt is not an authorization credential. Revoke the
	// persisted actor rule and deny a replay even with all function grants.
	revokeAccessRule(t, r, projectID, "operator-insert", operatorInsertRevision)
	if response, err := r.InvokeFunctionTransactionContext(ctx, projectID, "operator:root", "sample", fixedBatch, allow); !errors.Is(err, plugin.ErrActorDenied) || response.Success || len(response.Payload) != 0 {
		t.Fatalf("revoked actor replay exposed a durable receipt: %v", err)
	}
	assertPartialRows(2)
	assertReceiptCount("operator-partial", 1)
}
