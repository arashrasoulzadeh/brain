package plugin_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

// This test uses real PostgreSQL capture, leases, and the durable SQLite
// watch handoff. Only the isolated worker replies are fixtures; HTTP socket
// transport and production worker execution require separate end-to-end tests.
func TestDatabaseWatchPostgresHandoff(t *testing.T) {
	dsn := os.Getenv("BRAIN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set BRAIN_TEST_POSTGRES_DSN to an isolated PostgreSQL integration database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	projectID, login := "watch-"+suffix, "watch_login_"+suffix
	quotedLogin, _ := database.QuoteIdentifier(login)
	ns, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := database.QuoteIdentifier(ns.Schema)
	if _, err := admin.ExecContext(ctx, "CREATE ROLE "+quotedLogin+" LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+suffix+"'"); err != nil {
		t.Fatal("create isolated watch runtime role failed")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Error("watch schema cleanup failed")
		}
		for _, name := range []string{ns.Runtime, ns.Writer, ns.Owner, login} {
			role, _ := database.QuoteIdentifier(name)
			if _, err := admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+role); err != nil {
				t.Error("watch role cleanup failed")
			}
		}
	}()
	if err := database.Provision(ctx, admin, projectID, login); err != nil {
		t.Fatal(err)
	}
	table := database.TableDefinition{Name: "items", Columns: []database.ColumnDefinition{
		{Name: "owner", Type: "string"}, {Name: "name", Type: "string"},
	}}
	if err := database.ApplyTableDefinition(ctx, admin, projectID, table); err != nil {
		t.Fatal(err)
	}
	migrate := func(def database.MigrationDefinition) {
		t.Helper()
		review, err := database.ReviewSchema(ctx, admin, projectID, table.Name)
		if err != nil {
			t.Fatal(err)
		}
		def.Table, def.ExpectedFingerprint = table.Name, review.Fingerprint
		if _, err := database.ApplyMigration(ctx, admin, projectID, def, "apply"); err != nil {
			t.Fatal(err)
		}
	}
	migrate(database.MigrationDefinition{ID: "watch-policy", Version: 1, ReadExposure: &database.ReadExposure{
		Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", "name"},
	}})
	migrate(database.MigrationDefinition{ID: "watch-capture", Version: 2, Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}}})
	if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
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
	storagePath := filepath.Join(t.TempDir(), "watch.sqlite")
	r, storage := accessRegistryAtPath(t, storagePath, m, auth)
	receipts, err := sql.Open("sqlite", storagePath)
	if err != nil {
		t.Fatal(err)
	}
	defer receipts.Close()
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
		payload, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": "items"})
		return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: payload}
	}})
	t.Run("native_admin_inventory", func(t *testing.T) {
		for _, name := range []string{"items_hidden", "items_next", "items_ungranted"} {
			if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: name, Columns: []database.ColumnDefinition{{Name: "label", Type: "string"}}}); err != nil {
				t.Fatal(err)
			}
		}
		route, _ := m.Route("database.tables.describe")
		revision := createAccessRule(t, r, projectID, "native-inventory-allow", "operator:root", m, route, "*", true)
		createAccessRule(t, r, projectID, "native-inventory-deny", "operator:root", m, route, "items_hidden", false)
		for _, name := range []string{"items", "items_hidden", "items_next"} {
			if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, name); err != nil {
				t.Fatal(err)
			}
		}
		read := func(actor, after, search string) plugin.AdminInventoryPage {
			t.Helper()
			page, err := r.AdminInventorySearchAsOperator(actor, projectID, m.ID, m.Version, "records", after, search, 1)
			if err != nil {
				t.Fatal(err)
			}
			return page
		}
		first := read("root", "", "ITEMS")
		if len(first.Rows) != 1 || first.Rows[0].Key != "items" || first.Next != "items" {
			t.Fatalf("unexpected first inventory page: %+v", first)
		}
		second := read("root", first.Next, "ITEMS")
		if len(second.Rows) != 1 || second.Rows[0].Key != "items_next" || second.Next != "" {
			t.Fatalf("denied or ungranted table leaked: %+v", second)
		}
		if page := read("root", "", "%"); len(page.Rows) != 0 || page.Next != "" {
			t.Fatalf("search wildcard expanded: %+v", page)
		}
		if page := read("other", "", ""); len(page.Rows) != 0 || page.Next != "" {
			t.Fatalf("other operator saw table names: %+v", page)
		}
		revokeAccessRule(t, r, projectID, "native-inventory-allow", revision)
		if page := read("root", "", ""); len(page.Rows) != 0 || page.Next != "" {
			t.Fatalf("revoked operator saw table names: %+v", page)
		}

		// Local projects without Access Management still intersect inventory
		// with exact installation grants, never enumerate via the compatibility API.
		unmanaged, _ := accessRegistry(t, m)
		installAccessTestPlugin(t, unmanaged, projectID, m, &contractWorker{ready: true})
		if err := unmanaged.BindRelationalStorage(store); err != nil {
			t.Fatal(err)
		}
		if err := unmanaged.GrantResource(projectID, m.ID, m.Version, route.Capability, "items_next"); err != nil {
			t.Fatal(err)
		}
		page, err := unmanaged.AdminInventoryAsOperator("root", projectID, m.ID, m.Version, "records", "", 10)
		if err != nil || len(page.Rows) != 1 || page.Rows[0].Key != "items_next" || page.Next != "" {
			t.Fatalf("unmanaged restricted inventory: %+v %v", page, err)
		}
		if _, err := unmanaged.AdminInventory(projectID, m.ID, m.Version, "records", "", 10); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("compatibility inventory admitted: %v", err)
		}
	})
	if err := r.Configure(projectID, m.ID, m.Version, map[string]interface{}{
		"publishedReads": true, "publishedSubscriptions": true, "observationDelivery": true,
	}); err != nil {
		t.Fatal(err)
	}
	principal := "user:" + projectID + ":alice"
	var readRevision string
	for _, operation := range []string{"database.published.user.watch.open", "database.published.user.watch.poll", "database.published.user.watch.close", "database.published.user.list", "database.changes.list"} {
		route, exists := m.Route(operation)
		if !exists {
			t.Fatal("missing route", operation)
		}
		if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, table.Name); err != nil {
			t.Fatal(err)
		}
		actor := principal
		if operation == "database.changes.list" {
			actor = "host"
		}
		revision := createAccessRule(t, r, projectID, strings.ReplaceAll(operation, ".", "-"), actor, m, route, table.Name, true)
		if operation == "database.published.user.list" {
			readRevision = revision
		}
	}
	invoke := func(operation string, payload map[string]string) (plugin.WorkerResponse, error) {
		t.Helper()
		route, _ := m.Route(operation)
		match, found := r.MatchHTTPRoute(projectID, "POST", m.Mount+route.Path)
		if !found {
			t.Fatal("missing mounted route", operation)
		}
		raw, _ := json.Marshal(payload)
		return r.InvokeHTTPRouteContext(ctx, projectID, match, raw, "valid-session")
	}
	type watchReply struct {
		Table    string `json:"table"`
		Ticket   string `json:"ticket"`
		Revision string `json:"revision"`
		Changed  *bool  `json:"changed"`
		Closed   bool   `json:"closed"`
	}
	watch := func(operation string, payload map[string]string) watchReply {
		t.Helper()
		response, err := invoke(operation, payload)
		var result watchReply
		if err != nil || !response.Success || json.Unmarshal(response.Payload, &result) != nil || result.Table != table.Name {
			t.Fatalf("watch operation %s failed: %v", operation, err)
		}
		return result
	}
	open := watch("database.published.user.watch.open", map[string]string{"table": table.Name})
	if len(open.Ticket) != 32 || len(open.Revision) != 32 {
		t.Fatal("missing opaque watch binding")
	}
	poll := func(after string, changed bool) watchReply {
		t.Helper()
		result := watch("database.published.user.watch.poll", map[string]string{"table": table.Name, "ticket": open.Ticket, "after": after})
		if result.Changed == nil || *result.Changed != changed || (result.Revision != after) != changed {
			t.Fatal("incorrect watch invalidation")
		}
		return result
	}
	list := func(want int) {
		t.Helper()
		result, err := invoke("database.published.user.list", map[string]string{"table": table.Name})
		var decoded struct {
			Rows []map[string]json.RawMessage `json:"rows"`
		}
		if err != nil || !result.Success || json.Unmarshal(result.Payload, &decoded) != nil || len(decoded.Rows) != want {
			t.Fatalf("published snapshot did not contain %d rows: %v", want, err)
		}
		for _, row := range decoded.Rows {
			if _, exposed := row["owner"]; exposed {
				t.Fatal("owner identity leaked")
			}
		}
	}
	mutate := func(kind string, payload map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(payload)
		command, err := database.DecodeCommand(kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		var response json.RawMessage
		actor := "operator:integration"
		err = store.WithinProject(project.WithCaller(ctx, projectID, actor), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			var err error
			response, err = command.Execute(ctx, tx, ns, actor)
			return err
		}, func() error { return nil })
		var result map[string]any
		if err != nil || json.Unmarshal(response, &result) != nil {
			t.Fatalf("fixture mutation failed: %v", err)
		}
		return result
	}
	insert := func(owner, key string) string {
		t.Helper()
		result := mutate("records.insert", map[string]any{"table": table.Name, "fields": map[string]string{"owner": owner, "name": key}, "idempotency_key": key})
		return result["record"].(map[string]any)["id"].(string)
	}
	drain := func(want int) {
		t.Helper()
		count, err := r.DrainDatabaseObservations(ctx, projectID, m.Version)
		if err != nil || count != want {
			t.Fatalf("durable handoff count=%d want=%d: %v", count, want, err)
		}
	}
	// A second host can revoke the durable subscription gate while this
	// host still has a ready worker and its old installation in memory.
	// All three watch operations must fail without modifying watch state.
	other := plugin.NewRegistry(1)
	for _, manifest := range r.RegisteredManifests() {
		if err := other.Register(manifest); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.BindRegistryStorage(storage); err != nil {
		t.Fatal(err)
	}
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"publishedSubscriptions": false}); err != nil {
		t.Fatal(err)
	}
	for operation, payload := range map[string]map[string]string{
		"database.published.user.watch.open":  {"table": table.Name},
		"database.published.user.watch.poll":  {"table": table.Name, "ticket": open.Ticket, "after": open.Revision},
		"database.published.user.watch.close": {"table": table.Name, "ticket": open.Ticket},
	} {
		if _, err := invoke(operation, payload); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("stale host admitted %s: %v", operation, err)
		}
	}
	var watchCount int
	if err := receipts.QueryRowContext(ctx, "SELECT count(*) FROM plugin_database_watches WHERE project_id=?", projectID).Scan(&watchCount); err != nil || watchCount != 1 {
		t.Fatalf("revoked watch operation changed allocation: %d %v", watchCount, err)
	}
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"publishedSubscriptions": true}); err != nil {
		t.Fatal(err)
	}
	list(0)
	poll(open.Revision, false)
	insert(projectID+":bob", "hidden")
	drain(1)
	poll(open.Revision, false)
	list(0)
	id := insert(projectID+":alice", "visible")
	// Revoke delivery on another host. The stale host must not even
	// acquire a lease or consume an attempt, much less rotate a watch.
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"observationDelivery": false}); err != nil {
		t.Fatal(err)
	}
	if count, err := r.DrainDatabaseObservations(ctx, projectID, m.Version); count != 0 || !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("stale delivery gate admitted a claim: %d %v", count, err)
	}
	var revokedState string
	var revokedAttempts int
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state,attempts FROM "+schema+`."_brain_outbox"`+" WHERE record_id=$1", id).Scan(&revokedState, &revokedAttempts); err != nil || revokedState != "pending" || revokedAttempts != 0 {
		t.Fatalf("revoked delivery changed event state: %s %d %v", revokedState, revokedAttempts, err)
	}
	if err := other.Configure(projectID, m.ID, m.Version, map[string]any{"observationDelivery": true}); err != nil {
		t.Fatal(err)
	}
	poll(open.Revision, false)
	// Fail the PostgreSQL acknowledgment after the SQLite handoff has
	// committed. This models host loss in that exact cross-store window
	// without sleeping or terminating a worker in the middle of a test.
	outbox := schema + `."_brain_outbox"`
	var sequence int64
	if err := admin.QueryRowContext(ctx, "SELECT sequence FROM "+outbox+" WHERE record_id=$1", id).Scan(&sequence); err != nil {
		t.Fatal(err)
	}
	constraint := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT fixture_reject_finish CHECK (sequence <> %d OR delivery_state <> 'delivered')", outbox, sequence)
	if _, err := admin.ExecContext(ctx, constraint); err != nil {
		t.Fatal(err)
	}
	if count, err := r.DrainDatabaseObservations(ctx, projectID, m.Version); err == nil || count != 0 {
		t.Fatalf("failed acknowledgment was accepted: count=%d err=%v", count, err)
	}
	var state string
	var attempts int
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state,attempts FROM "+outbox+" WHERE sequence=$1", sequence).Scan(&state, &attempts); err != nil || state != "leased" || attempts != 1 {
		t.Fatalf("failed acknowledgment did not preserve the lease: %s %d %v", state, attempts, err)
	}
	var receiptID string
	var reclaimAfter int64
	if err := receipts.QueryRowContext(ctx, "SELECT observation_id,reclaim_after FROM plugin_observation_handoffs WHERE project_id=? AND publisher='database' AND source_sequence=?", projectID, sequence).Scan(&receiptID, &reclaimAfter); err != nil || len(receiptID) != 64 || reclaimAfter != 0 {
		t.Fatalf("committed handoff receipt missing: %q %d %v", receiptID, reclaimAfter, err)
	}
	visible := poll(open.Revision, true)
	// Reclamation must retain and defer a receipt while its upstream
	// event can still be leased, even if a watch already saw the change.
	drain(0)
	if err := receipts.QueryRowContext(ctx, "SELECT reclaim_after FROM plugin_observation_handoffs WHERE project_id=? AND publisher='database' AND observation_id=?", projectID, receiptID).Scan(&reclaimAfter); err != nil || reclaimAfter <= time.Now().UnixMilli() {
		t.Fatalf("nonterminal receipt was not deferred: %d %v", reclaimAfter, err)
	}
	if _, err := admin.ExecContext(ctx, "ALTER TABLE "+outbox+" DROP CONSTRAINT fixture_reject_finish"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET lease_until=pg_catalog.clock_timestamp()-interval '1 second' WHERE sequence=$1", sequence); err != nil {
		t.Fatal(err)
	}
	if _, err := receipts.ExecContext(ctx, "UPDATE plugin_observation_handoffs SET reclaim_after=0 WHERE project_id=? AND publisher='database' AND observation_id=?", projectID, receiptID); err != nil {
		t.Fatal(err)
	}
	// A receipt deletion failure after native acknowledgment must leave
	// the receipt intact without retrying the already terminal event.
	if _, err := receipts.ExecContext(ctx, `CREATE TRIGGER fixture_fail_reclaim BEFORE DELETE ON plugin_observation_handoffs
BEGIN SELECT RAISE(ABORT,'fixture reclaim failure'); END`); err != nil {
		t.Fatal(err)
	}
	if count, err := r.DrainDatabaseObservations(ctx, projectID, m.Version); count != 1 || err == nil {
		t.Fatalf("failed receipt reclaim was acknowledged: %d %v", count, err)
	}
	if err := admin.QueryRowContext(ctx, "SELECT delivery_state,attempts FROM "+outbox+" WHERE sequence=$1", sequence).Scan(&state, &attempts); err != nil || state != "delivered" || attempts != 2 {
		t.Fatalf("expired acknowledgment did not recover: %s %d %v", state, attempts, err)
	}
	var retained int
	if err := receipts.QueryRowContext(ctx, "SELECT count(*) FROM plugin_observation_handoffs WHERE project_id=? AND publisher='database' AND observation_id=?", projectID, receiptID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("failed reclaim lost its durable receipt: %d %v", retained, err)
	}
	if _, err := receipts.ExecContext(ctx, "DROP TRIGGER fixture_fail_reclaim"); err != nil {
		t.Fatal(err)
	}
	drain(0)
	var remaining int
	if err := receipts.QueryRowContext(ctx, "SELECT count(*) FROM plugin_observation_handoffs WHERE project_id=? AND publisher='database' AND observation_id=?", projectID, receiptID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("terminal receipt was not reclaimed: %d %v", remaining, err)
	}
	// The retry must not rotate the already-committed watch generation.
	// A lost poll response must not consume the revision.
	if retry := poll(open.Revision, true); retry.Revision != visible.Revision {
		t.Fatal("poll retry changed revision")
	}
	list(1)
	drain(0)
	poll(visible.Revision, false)
	mutate("records.update", map[string]any{"table": table.Name, "id": id, "version": "1", "fields": map[string]string{"owner": projectID + ":bob"}, "idempotency_key": "transfer"})
	drain(1)
	transferred := poll(visible.Revision, true)
	list(0)
	if closed := watch("database.published.user.watch.close", map[string]string{"table": table.Name, "ticket": open.Ticket}); !closed.Closed {
		t.Fatal("watch was not closed")
	}
	if _, err := invoke("database.published.user.watch.poll", map[string]string{"table": table.Name, "ticket": open.Ticket, "after": transferred.Revision}); err == nil {
		t.Fatal("closed watch still admitted")
	}
	second := watch("database.published.user.watch.open", map[string]string{"table": table.Name})
	digest := sha256.Sum256([]byte("valid-session"))
	if err := storage.PutState(projectID, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": projectID, "username": "alice", "expiresAt": int64(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("database.published.user.watch.poll", map[string]string{"table": table.Name, "ticket": second.Ticket, "after": second.Revision}); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("expired session admitted: %v", err)
	}
	assertUnchanged := func(ticket, revision string) {
		t.Helper()
		digest := sha256.Sum256([]byte(ticket))
		var generation string
		err := receipts.QueryRowContext(ctx, "SELECT generation FROM plugin_database_watches WHERE project_id=? AND ticket_digest=?", projectID, hex.EncodeToString(digest[:])).Scan(&generation)
		if errors.Is(err, sql.ErrNoRows) {
			return // Removing a revoked watch is also safe.
		}
		if err != nil || generation != revision {
			t.Fatalf("revoked watch received an invalidation: %v", err)
		}
	}
	insert(projectID+":alice", "expired-session-change")
	drain(1)
	assertUnchanged(second.Ticket, second.Revision)
	seedVerifiedSession(t, storage, projectID)
	third := watch("database.published.user.watch.open", map[string]string{"table": table.Name})
	revokeAccessRule(t, r, projectID, "database-published-user-list", readRevision)
	if _, err := invoke("database.published.user.watch.poll", map[string]string{"table": table.Name, "ticket": third.Ticket, "after": third.Revision}); !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("revoked published read admitted: %v", err)
	}
	insert(projectID+":alice", "revoked-policy-change")
	drain(1)
	assertUnchanged(third.Ticket, third.Revision)

	// Independent database pools model two Brain hosts using the same
	// project outbox. Test competing leases, revocation and host loss
	// without relying on process-local serialization.
	secondPool, err := database.OpenPool(ctx, runtimeURL.String(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer secondPool.Close()
	secondStore, err := database.NewStore(secondPool, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	insert(projectID+":alice", "concurrent-a")
	insert(projectID+":alice", "concurrent-b")
	verifyConcurrentDatabaseClaims(t, ctx, admin, schema, projectID, store, secondStore)
}

func verifyConcurrentDatabaseClaims(t *testing.T, ctx context.Context, admin *sql.DB, schema, projectID string, first, second *database.Store) {
	t.Helper()
	delivery := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	allow := func() error { return nil }
	type claimResult struct {
		store  *database.Store
		events []database.ChangeLease
		err    error
	}
	start := make(chan struct{})
	results := make(chan claimResult, 2)
	for _, store := range []*database.Store{first, second} {
		go func(store *database.Store) {
			<-start
			events, err := store.ClaimChanges(delivery, 1, time.Minute, allow)
			results <- claimResult{store: store, events: events, err: err}
		}(store)
	}
	close(start)
	a, b := <-results, <-results
	for _, result := range []claimResult{a, b} {
		if result.err != nil || len(result.events) != 1 || result.events[0].Attempt != 1 {
			t.Fatalf("concurrent claim did not return one first-attempt event: %d %v", len(result.events), result.err)
		}
	}
	left, right := a.events[0], b.events[0]
	if left.Sequence == right.Sequence || left.Token == right.Token {
		t.Fatal("independent pools acquired overlapping leases")
	}
	if left.Sequence > right.Sequence {
		a, b = b, a
		left, right = right, left
	}
	outcome := database.DeliveryOutcome{Status: "delivered"}
	revoked := errors.New("delivery grant revoked")
	if err := a.store.FinishChange(delivery, left.Sequence, left.Token, outcome, func() error { return revoked }); !errors.Is(err, revoked) {
		t.Fatalf("revoked lease finish did not roll back: %v", err)
	}
	if err := b.store.FinishChange(delivery, right.Sequence, right.Token, outcome, allow); err != nil {
		t.Fatalf("later sequence could not finish independently: %v", err)
	}
	stableID, err := database.StableChangeID(projectID, left)
	if err != nil {
		t.Fatal(err)
	}
	release := func(context.Context) error {
		t.Error("nonterminal event authorized receipt reclamation")
		return nil
	}
	if err := second.WithTerminalChange(delivery, left.Sequence, stableID, allow, release); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("revoked finish made event terminal: %v", err)
	}
	// Expire the original claim with the database clock to simulate host
	// loss deterministically; the later completed sequence must not hide it.
	if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox" SET lease_until=pg_catalog.clock_timestamp()-interval '1 second' WHERE sequence=$1`, left.Sequence); err != nil {
		t.Fatal(err)
	}
	recovered, err := b.store.ClaimChanges(delivery, 1, time.Minute, allow)
	if err != nil || len(recovered) != 1 {
		t.Fatalf("lost host lease was not recovered: %d %v", len(recovered), err)
	}
	event := recovered[0]
	if event.Sequence != left.Sequence || event.Token == left.Token || event.Attempt != 2 {
		t.Fatal("recovered lease did not fence the old attempt")
	}
	if err := a.store.FinishChange(delivery, left.Sequence, left.Token, outcome, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale host was permitted to acknowledge: %v", err)
	}
	if err := b.store.FinishChange(delivery, event.Sequence, event.Token, outcome, allow); err != nil {
		t.Fatal(err)
	}
	reclaimed := false
	if err := first.WithTerminalChange(delivery, event.Sequence, stableID, allow, func(context.Context) error {
		reclaimed = true
		return nil
	}); err != nil || !reclaimed {
		t.Fatalf("terminal identity did not authorize receipt reclamation: %v", err)
	}
}
