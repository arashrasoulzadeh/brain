package database_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"

	_ "modernc.org/sqlite"
)

func TestPostgresNativeRecords(t *testing.T) {
	dsn := os.Getenv("BRAIN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set BRAIN_TEST_POSTGRES_DSN to an isolated PostgreSQL integration database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	config := database.PoolConfig{MaxOpen: 4, MaxIdle: 2, MaxLifetime: time.Minute, IdleTimeout: time.Minute}
	admin, err := database.OpenPool(ctx, dsn, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var entropy [12]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(entropy[:])
	login := "test_login_" + suffix
	alpha, beta := "test_alpha_"+suffix, "test_beta_"+suffix
	quotedLogin, _ := database.QuoteIdentifier(login)
	if _, err := admin.ExecContext(ctx, "CREATE ROLE "+quotedLogin+" LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+suffix+"'"); err != nil {
		t.Fatal("create test runtime role failed")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, id := range []string{alpha, beta} {
			names, _ := database.Names(id)
			schema, _ := database.QuoteIdentifier(names.Schema)
			_, _ = admin.ExecContext(cleanup, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
			for _, name := range []string{names.Runtime, names.Writer, names.Owner} {
				role, _ := database.QuoteIdentifier(name)
				_, _ = admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+role)
			}
		}
		_, _ = admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+quotedLogin)
	}()

	for _, id := range []string{alpha, beta} {
		if err := database.Provision(ctx, admin, id, login); err != nil {
			t.Fatalf("provision %s: %v", id, err)
		}
		if err := database.ApplyTableDefinition(ctx, admin, id, database.TableDefinition{Name: "items", Columns: []database.ColumnDefinition{
			{Name: "name", Type: "string"}, {Name: "amount", Type: "decimal"},
			{Name: "rank", Type: "integer", Nullable: true},
		}}); err != nil {
			t.Fatalf("create table: %v", err)
		}
	}
	runtimeURL, err := url.Parse(dsn)
	if err != nil || runtimeURL.Host == "" {
		t.Fatal("integration DSN must be a PostgreSQL URL")
	}
	runtimeURL.User = url.UserPassword(login, suffix)
	runtimePool, err := database.OpenPool(ctx, runtimeURL.String(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer runtimePool.Close()
	store, err := database.NewStore(runtimePool, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	verifyRouterDatabaseAdmin(t, ctx, admin, store, alpha, beta)
	verifyProjectPolicy(t, ctx, admin, *runtimeURL, config, store, alpha, beta)
	verifyServerCredentials(t, ctx, admin, store, alpha, beta)
	verifyServerCredentialIsolation(t, ctx, admin, *runtimeURL, config, alpha)
	verifyServerCredentialCrossHostReplay(t, ctx, *runtimeURL, config, store, alpha)
	actor := "operator:integration"
	run := func(id, principal, kind, payload string, guard func() error) (map[string]interface{}, error) {
		command, err := database.DecodeCommand(kind, []byte(payload))
		if err != nil {
			return nil, err
		}
		var result json.RawMessage
		err = store.WithinProject(project.WithCaller(ctx, id, principal), !command.IsWrite(), func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			var err error
			result, err = command.Execute(ctx, tx, ns, principal)
			return err
		}, guard)
		if err != nil {
			return nil, err
		}
		var decoded map[string]interface{}
		err = json.Unmarshal(result, &decoded)
		return decoded, err
	}
	allow := func() error { return nil }
	// Delivery is intentionally dormant until an authorized host consumer
	// exists. Enable it directly only in this isolated integration database.
	deliveryNames, _ := database.Names(alpha)
	deliverySchema, _ := database.QuoteIdentifier(deliveryNames.Schema)
	if _, err := admin.ExecContext(ctx, "UPDATE "+deliverySchema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	payload := `{"table":"items","fields":{"name":"first","amount":"12345678901234567890.123456"},"idempotency_key":"create-1"}`
	first, err := run(alpha, actor, "records.insert", payload, allow)
	if err != nil {
		t.Fatal(err)
	}
	record, ok := first["record"].(map[string]interface{})
	if !ok || record[database.VersionColumn] != "1" {
		t.Fatalf("unexpected insert response: %#v", first)
	}
	id, ok := record["id"].(string)
	if !ok {
		t.Fatal("stable ID missing")
	}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, database.TableDefinition{
		Name: "item_details",
		Columns: []database.ColumnDefinition{
			{Name: "item_id", Type: "uuid"},
			{Name: "code", Type: "string"},
		},
		Indexes: []database.IndexDefinition{
			{Name: "item_details_item_code_idx", Columns: []string{"item_id", "code"}},
		},
		UniqueConstraints: []database.UniqueDefinition{
			{Name: "item_details_code_key", Columns: []string{"code"}},
		},
		ForeignKeys: []database.ForeignKeyDefinition{
			{Name: "item_details_item_fk", Columns: []string{"item_id"}, ReferenceTable: "items", ReferenceColumns: []string{"id"}},
		},
	}); err != nil {
		t.Fatalf("create indexed relationship: %v", err)
	}
	detail := fmt.Sprintf(`{"table":"item_details","fields":{"item_id":%q,"code":"unique"},"idempotency_key":"detail-1"}`, id)
	if _, err := run(alpha, actor, "records.insert", detail, allow); err != nil {
		t.Fatalf("valid foreign key rejected: %v", err)
	}
	duplicate := fmt.Sprintf(`{"table":"item_details","fields":{"item_id":%q,"code":"unique"},"idempotency_key":"detail-2"}`, id)
	if _, err := run(alpha, actor, "records.insert", duplicate, allow); err == nil {
		t.Fatal("native unique constraint accepted duplicate")
	}
	if _, err := run(alpha, actor, "records.insert", `{"table":"item_details","fields":{"item_id":"00000000-0000-4000-8000-000000000099","code":"orphan"},"idempotency_key":"detail-3"}`, allow); err == nil {
		t.Fatal("native foreign key accepted an orphan")
	}
	parentDelete := fmt.Sprintf(`{"table":"items","id":%q,"version":"1","idempotency_key":"parent-delete"}`, id)
	if _, err := run(alpha, actor, "records.delete", parentDelete, allow); err == nil {
		t.Fatal("foreign key allowed deleting referenced parent")
	}
	replay, err := run(alpha, actor, "records.insert", payload, allow)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("retry was not stable: %#v %v", replay, err)
	}
	_, err = run(alpha, actor, "records.insert", `{"table":"items","fields":{"name":"different","amount":"1"},"idempotency_key":"create-1"}`, allow)
	if !errors.Is(err, database.ErrIdempotency) {
		t.Fatalf("changed retry payload: %v", err)
	}
	update := fmt.Sprintf(`{"table":"items","id":%q,"version":"1","fields":{"name":"updated"},"idempotency_key":"update-1"}`, id)
	updated, err := run(alpha, actor, "records.update", update, allow)
	if err != nil || updated["record"].(map[string]interface{})[database.VersionColumn] != "2" {
		t.Fatalf("update failed: %#v %v", updated, err)
	}
	stale := fmt.Sprintf(`{"table":"items","id":%q,"version":"1","fields":{"name":"stale"},"idempotency_key":"update-2"}`, id)
	if _, err := run(alpha, actor, "records.update", stale, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("stale update accepted: %v", err)
	}
	list := `{"table":"items","limit":25}`
	for _, entry := range []struct{ projectID, actor string }{{beta, actor}} {
		result, err := run(entry.projectID, entry.actor, "records.list", list, allow)
		if err != nil || len(result["rows"].([]interface{})) != 0 {
			t.Fatalf("cross-project or RLS leak: %#v %v", result, err)
		}
	}
	if _, err := run(alpha, "user:untrusted", "records.list", list, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator command accepted a user principal: %v", err)
	}
	denied := errors.New("grant revoked")
	if _, err := run(alpha, actor, "records.insert", `{"table":"items","fields":{"name":"rollback","amount":"2"},"idempotency_key":"rollback"}`, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("commit guard not enforced: %v", err)
	}
	result, err := run(alpha, actor, "records.list", list, allow)
	if err != nil || len(result["rows"].([]interface{})) != 1 {
		t.Fatalf("rollback or replay leaked writes: %#v %v", result, err)
	}
	row := result["rows"].([]interface{})[0].(map[string]interface{})
	if row["amount"] != "12345678901234567890.123456" {
		t.Fatalf("decimal was not lossless: %#v", row)
	}
	filterCases := []struct {
		name    string
		filters string
		want    int
	}{
		{"membership", `[{"column":"name","operator":"in","value":["missing","updated"]}]`, 1},
		{"not in", `[{"column":"name","operator":"not_in","value":["updated"]}]`, 0},
		{"lossless decimal range", `[{"column":"amount","operator":"between","value":["12345678901234567890.123455","12345678901234567890.123457"]}]`, 1},
		{"literal contains", `[{"column":"name","operator":"contains","value":"dat"}]`, 1},
		{"no wildcard expansion", `[{"column":"name","operator":"contains","value":"%"}]`, 0},
		{"prefix", `[{"column":"name","operator":"starts_with","value":"up"}]`, 1},
		{"suffix", `[{"column":"name","operator":"ends_with","value":"ted"}]`, 1},
		{"combined filters", `[{"column":"name","operator":"in","value":["updated"]},{"column":"name","operator":"ends_with","value":"other"}]`, 0},
		{"nested OR", `[{"or":[{"column":"name","operator":"eq","value":"missing"},{"and":[{"column":"name","operator":"eq","value":"updated"},{"column":"amount","operator":"gt","value":"100"}]}]}]`, 1},
		{"nested AND", `[{"or":[{"column":"name","operator":"eq","value":"missing"},{"and":[{"column":"name","operator":"eq","value":"updated"},{"column":"amount","operator":"lt","value":"100"}]}]}]`, 0},
	}
	for _, entry := range filterCases {
		payload := fmt.Sprintf(`{"table":"items","filters":%s}`, entry.filters)
		result, err := run(alpha, actor, "records.list", payload, allow)
		if err != nil || len(result["rows"].([]interface{})) != entry.want {
			t.Fatalf("%s: unexpected filter result %#v %v", entry.name, result, err)
		}
	}
	for _, filters := range []string{
		`[{"column":"amount","operator":"in","value":[123]}]`,
		`[{"column":"amount","operator":"contains","value":"123"}]`,
		`[{"column":"name","operator":"not_in","value":[null]}]`,
		`[{"column":"missing","operator":"in","value":["updated"]}]`,
		`[{"or":[{"column":"name","operator":"eq","value":"updated"},{"column":"hidden","operator":"eq","value":"x"}]}]`,
		`[{"and":[]}]`,
		`[{"or":[{"column":"name","operator":"eq","value":"updated","sql":"true"}]}]`,
	} {
		payload := fmt.Sprintf(`{"table":"items","filters":%s}`, filters)
		if _, err := run(alpha, actor, "records.list", payload, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("unsafe filter accepted: %s: %v", filters, err)
		}
	}
	t.Run("operator_command_boundaries", func(t *testing.T) {
		// Native inventory pagination must not expose internal relations.
		firstPage, err := run(alpha, actor, "tables.list", `{"limit":1}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		tables, ok := firstPage["tables"].([]interface{})
		cursor, cursorOK := firstPage["next_cursor"].(string)
		if !ok || len(tables) != 1 || !cursorOK || cursor != tables[0] || cursor != "item_details" {
			t.Fatalf("unexpected first inventory page: %#v", firstPage)
		}
		nextPage, err := run(alpha, actor, "tables.list", fmt.Sprintf(`{"limit":1,"after":%q}`, cursor), allow)
		if err != nil {
			t.Fatal(err)
		}
		tables, ok = nextPage["tables"].([]interface{})
		if !ok || len(tables) != 1 || tables[0] != "items" || nextPage["next_cursor"] != nil {
			t.Fatalf("unexpected next inventory page: %#v", nextPage)
		}
		// Reject typed errors in the native execution path, after decoding.
		for _, tc := range []struct {
			kind    string
			payload string
		}{
			{"changes.list", `{"table":"items","after":"-1"}`},
			{"changes.list", `{"table":"items","after":"9223372036854775808"}`},
			{"records.list", `{"table":"items","after":"invalid-uuid"}`},
			{"records.list", `{"table":"items","filters":[{"column":"rank","operator":"is_null","value":1}]}`},
			{"records.list", `{"table":"items","filters":[{"column":"rank","operator":"unsupported","value":1}]}`},
			{"records.list", `{"table":"items","filters":[{"column":"rank","operator":"eq","value":"1"}]}`},
			{"records.list", `{"table":"items","filters":[{"column":"rank","operator":"between","value":[1]}]}`},
			{"records.aggregate", `{"table":"items","metrics":[{"function":"count"}],"filters":[{"and":[]}]}`},
			{"records.aggregate", `{"table":"items","metrics":[{"function":"count"}],"filters":[{"column":"hidden","operator":"eq","value":1}]}`},
			{"records.insert", `{"table":"items","fields":{"name":"invalid","amount":42},"idempotency_key":"invalid-typed-write"}`},
			{"records.update", fmt.Sprintf(`{"table":"items","id":%q,"version":"2","fields":{},"idempotency_key":"empty-update"}`, id)},
		} {
			if result, err := run(alpha, actor, tc.kind, tc.payload, allow); result != nil || !errors.Is(err, database.ErrQuery) {
				t.Fatalf("unsafe native command admitted: %s %s: %#v %v", tc.kind, tc.payload, result, err)
			}
		}
		// A normal ID cursor must continue strictly beyond the supplied ID.
		after, err := run(alpha, actor, "records.list", fmt.Sprintf(`{"table":"items","after":%q}`, id), allow)
		if err != nil || len(after["rows"].([]interface{})) != 0 {
			t.Fatalf("record cursor repeated the boundary: %#v %v", after, err)
		}
		changes, err := run(alpha, actor, "changes.list", `{"table":"items","limit":1}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		events, ok := changes["rows"].([]interface{})
		sequence, sequenceOK := changes["next_cursor"].(string)
		if !ok || len(events) != 1 || !sequenceOK || sequence == "" {
			t.Fatalf("change cursor missing: %#v", changes)
		}
		next, err := run(alpha, actor, "changes.list", fmt.Sprintf(`{"table":"items","limit":1,"after":%q}`, sequence), allow)
		if err != nil {
			t.Fatal(err)
		}
		events, ok = next["rows"].([]interface{})
		if !ok || len(events) != 1 || events[0].(map[string]interface{})["sequence"] == sequence || next["next_cursor"] != nil {
			t.Fatalf("change cursor repeated or skipped a boundary: %#v", next)
		}
	})
	changes, err := run(alpha, actor, "changes.list", list, allow)
	if err != nil || len(changes["rows"].([]interface{})) != 2 {
		t.Fatalf("outbox not atomic: %#v %v", changes, err)
	}
	for _, payload := range []string{
		`{"table":"items","fields":{"name":"a","amount":"10","rank":1},"idempotency_key":"sort-a"}`,
		`{"table":"items","fields":{"name":"b","amount":"10","rank":1},"idempotency_key":"sort-b"}`,
		`{"table":"items","fields":{"name":"c","amount":"20","rank":1},"idempotency_key":"sort-c"}`,
		`{"table":"items","fields":{"name":"d","amount":"1"},"idempotency_key":"sort-d"}`,
	} {
		if _, err := run(alpha, actor, "records.insert", payload, allow); err != nil {
			t.Fatal(err)
		}
	}
	order := `[{"column":"rank","direction":"asc"},{"column":"amount","direction":"desc"}]`
	var sortedNames, sortedIDs []string
	var cursor, firstCursor string
	for page := 0; page < 6; page++ {
		payload := fmt.Sprintf(`{"table":"items","columns":["name"],"order_by":%s,"limit":1,"after":%q}`, order, cursor)
		result, err := run(alpha, actor, "records.list", payload, allow)
		if err != nil {
			t.Fatal(err)
		}
		rows := result["rows"].([]interface{})
		if len(rows) != 1 {
			t.Fatalf("unexpected sorted page: %#v", result)
		}
		row := rows[0].(map[string]interface{})
		if len(row) != 2 {
			t.Fatalf("sort columns leaked into projection: %#v", row)
		}
		sortedNames = append(sortedNames, row["name"].(string))
		sortedIDs = append(sortedIDs, row["id"].(string))
		cursor, _ = result["next_cursor"].(string)
		if page == 0 {
			firstCursor = cursor
		}
		if cursor == "" {
			break
		}
	}
	if len(sortedNames) != 5 || sortedNames[0] != "c" || sortedNames[3] != "updated" || sortedNames[4] != "d" ||
		!((sortedNames[1] == "a" && sortedNames[2] == "b") || (sortedNames[1] == "b" && sortedNames[2] == "a")) ||
		sortedIDs[1] >= sortedIDs[2] {
		t.Fatalf("unstable composite pagination: %v %v", sortedNames, sortedIDs)
	}
	for _, payload := range []string{
		fmt.Sprintf(`{"table":"items","order_by":[{"column":"rank","direction":"desc"}],"after":%q}`, firstCursor),
		fmt.Sprintf(`{"table":"items","order_by":%s,"filters":[{"column":"name","operator":"eq","value":"a"}],"after":%q}`, order, firstCursor),
		`{"table":"items","order_by":[{"column":"rank","direction":"asc"}],"after":"bad-cursor"}`,
		`{"table":"items","order_by":[{"column":"hidden","direction":"asc"}]}`,
	} {
		if _, err := run(alpha, actor, "records.list", payload, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid sort cursor or order accepted: %s: %v", payload, err)
		}
	}
	aggregate, err := run(alpha, actor, "records.aggregate", `{"table":"items","metrics":[{"function":"count"},{"function":"count","column":"rank"},{"function":"sum","column":"amount"}],"max_rows":5}`, allow)
	if err != nil || aggregate["matched"] != "5" || aggregate["limit_exceeded"] != false {
		t.Fatalf("aggregate failed: %#v %v", aggregate, err)
	}
	metrics := aggregate["metrics"].([]interface{})
	if metrics[0].(map[string]interface{})["value"] != "5" ||
		metrics[1].(map[string]interface{})["value"] != "3" ||
		metrics[2].(map[string]interface{})["value"] != "12345678901234567931.123456" {
		t.Fatalf("aggregate lost precision or counted NULL: %#v", metrics)
	}
	limited, err := run(alpha, actor, "records.aggregate", `{"table":"items","metrics":[{"function":"sum","column":"amount"}],"max_rows":2}`, allow)
	if err != nil || limited["limit_exceeded"] != true || limited["metrics"] != nil || limited["matched"] != nil {
		t.Fatalf("aggregate returned partial results: %#v %v", limited, err)
	}
	filtered, err := run(alpha, actor, "records.aggregate", `{"table":"items","filters":[{"column":"rank","operator":"eq","value":1}],"metrics":[{"function":"sum","column":"amount"},{"function":"min","column":"amount"},{"function":"max","column":"amount"}]}`, allow)
	if err != nil || filtered["matched"] != "3" {
		t.Fatalf("filtered aggregate failed: %#v %v", filtered, err)
	}
	filteredMetrics := filtered["metrics"].([]interface{})
	if filteredMetrics[0].(map[string]interface{})["value"] != "40" ||
		filteredMetrics[1].(map[string]interface{})["value"] != "10" ||
		filteredMetrics[2].(map[string]interface{})["value"] != "20" {
		t.Fatalf("filtered aggregate values: %#v", filteredMetrics)
	}
	for _, payload := range []string{
		`{"table":"items","metrics":[{"function":"count","column":"hidden"}]}`,
		`{"table":"items","metrics":[{"function":"sum","column":"name"}]}`,
		`{"table":"items","metrics":[{"function":"count"}],"max_rows":1000001}`,
		`{"table":"items","metrics":[{"function":"count"}],"max_rows":null}`,
	} {
		if _, err := run(alpha, actor, "records.aggregate", payload, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("unsafe aggregate accepted: %s: %v", payload, err)
		}
	}
	bulkPayload := `{"table":"items","rows":[{"fields":{"name":"bulk-a","amount":"5"}},{"fields":{"id":"00000000-0000-4000-8000-000000000001","name":"bulk-b","amount":"6","rank":2}}],"idempotency_key":"bulk-create"}`
	bulkInserted, err := run(alpha, actor, "records.bulk_insert", bulkPayload, allow)
	if err != nil {
		t.Fatal(err)
	}
	bulkRows := bulkInserted["rows"].([]interface{})
	if len(bulkRows) != 2 || bulkRows[1].(map[string]interface{})["id"] != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("bulk insert order: %#v", bulkInserted)
	}
	bulkA := bulkRows[0].(map[string]interface{})["id"].(string)
	bulkB := bulkRows[1].(map[string]interface{})["id"].(string)
	if replay, err := run(alpha, actor, "records.bulk_insert", bulkPayload, allow); err != nil || !reflect.DeepEqual(replay, bulkInserted) {
		t.Fatalf("bulk idempotency failed: %#v %v", replay, err)
	}
	bulkUpdate := fmt.Sprintf(`{"table":"items","rows":[{"id":%q,"version":"1","fields":{"name":"bulk-updated"}},{"id":%q,"version":"1","fields":{"amount":"7"}}],"idempotency_key":"bulk-update"}`, bulkA, bulkB)
	bulkUpdated, err := run(alpha, actor, "records.bulk_update", bulkUpdate, allow)
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range bulkUpdated["rows"].([]interface{}) {
		row := value.(map[string]interface{})
		if row[database.VersionColumn] != "2" || row["id"] != []string{bulkA, bulkB}[i] {
			t.Fatalf("bulk update versions or ordering: %#v", bulkUpdated)
		}
	}
	staleBulk := fmt.Sprintf(`{"table":"items","rows":[{"id":%q,"version":"2","fields":{"name":"should-rollback"}},{"id":%q,"version":"1","fields":{"name":"stale"}}],"idempotency_key":"bulk-stale"}`, bulkA, bulkB)
	if _, err := run(alpha, actor, "records.bulk_update", staleBulk, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("stale bulk update accepted: %v", err)
	}
	getBulkA := fmt.Sprintf(`{"table":"items","id":%q}`, bulkA)
	bulkRecord, err := run(alpha, actor, "records.get", getBulkA, allow)
	if err != nil || bulkRecord["record"].(map[string]interface{})["name"] != "bulk-updated" || bulkRecord["record"].(map[string]interface{})[database.VersionColumn] != "2" {
		t.Fatalf("stale bulk update did not roll back: %#v %v", bulkRecord, err)
	}
	staleDelete := fmt.Sprintf(`{"table":"items","rows":[{"id":%q,"version":"2"},{"id":%q,"version":"1"}],"idempotency_key":"bulk-stale-delete"}`, bulkA, bulkB)
	if _, err := run(alpha, actor, "records.bulk_delete", staleDelete, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("stale bulk delete accepted: %v", err)
	}
	if _, err := run(alpha, actor, "records.get", getBulkA, allow); err != nil {
		t.Fatalf("stale bulk delete did not roll back: %v", err)
	}
	deleteBulk := fmt.Sprintf(`{"table":"items","rows":[{"id":%q,"version":"2"},{"id":%q,"version":"2"}],"idempotency_key":"bulk-delete"}`, bulkA, bulkB)
	if _, err := run(beta, actor, "records.bulk_delete", deleteBulk, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("cross-project bulk delete accepted: %v", err)
	}
	if _, err := run(alpha, actor, "records.bulk_delete", deleteBulk, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("bulk commit guard not enforced: %v", err)
	}
	if _, err := run(alpha, actor, "records.get", getBulkA, allow); err != nil {
		t.Fatalf("denied bulk delete did not roll back: %v", err)
	}
	bulkDeleted, err := run(alpha, actor, "records.bulk_delete", deleteBulk, allow)
	if err != nil || len(bulkDeleted["rows"].([]interface{})) != 2 {
		t.Fatalf("bulk delete failed: %#v %v", bulkDeleted, err)
	}
	if _, err := run(alpha, actor, "records.get", getBulkA, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("bulk delete did not remove record: %v", err)
	}
	if _, err := run(alpha, "user:untrusted", "records.bulk_insert", bulkPayload, allow); err == nil {
		t.Fatal("RLS allowed untrusted bulk insert")
	}
	allChanges, err := run(alpha, actor, "changes.list", list, allow)
	if err != nil || len(allChanges["rows"].([]interface{})) != 12 {
		t.Fatalf("bulk outbox atomicity: %#v %v", allChanges, err)
	}
	upsertID := "00000000-0000-4000-8000-000000000051"
	upsertPayload := fmt.Sprintf(`{"table":"items","id":%q,"version":"0","fields":{"name":"upsert","amount":"5"},"idempotency_key":"upsert-create"}`, upsertID)
	upserted, err := run(alpha, actor, "records.upsert", upsertPayload, allow)
	if err != nil || upserted["record"].(map[string]interface{})[database.VersionColumn] != "1" {
		t.Fatalf("upsert creation: %#v %v", upserted, err)
	}
	upsertUpdate := fmt.Sprintf(`{"table":"items","id":%q,"version":"1","fields":{"name":"updated-upsert","amount":"6"},"idempotency_key":"upsert-update"}`, upsertID)
	upserted, err = run(alpha, actor, "records.upsert", upsertUpdate, allow)
	if err != nil || upserted["record"].(map[string]interface{})[database.VersionColumn] != "2" {
		t.Fatalf("upsert update: %#v %v", upserted, err)
	}
	if replay, err := run(alpha, actor, "records.upsert", upsertUpdate, allow); err != nil || !reflect.DeepEqual(upserted, replay) {
		t.Fatalf("upsert replay: %#v %v", replay, err)
	}
	staleUpsert := fmt.Sprintf(`{"table":"items","id":%q,"version":"1","fields":{"name":"stale","amount":"7"},"idempotency_key":"upsert-stale"}`, upsertID)
	if _, err := run(alpha, actor, "records.upsert", staleUpsert, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("stale upsert accepted: %v", err)
	}
	review, err := database.ReviewSchema(ctx, admin, alpha, "items")
	if err != nil || review.Version != 0 {
		t.Fatalf("review schema: %#v %v", review, err)
	}
	migration := database.MigrationDefinition{ID: "items-note", Version: 1, Table: "items", ExpectedFingerprint: review.Fingerprint, Steps: []database.MigrationStep{
		{Kind: "add_column", Column: &database.ColumnDefinition{Name: "note", Type: "string", Nullable: true}},
		{Kind: "add_index", Index: &database.IndexDefinition{Name: "items_note_idx", Columns: []string{"note"}}},
	}}
	if preview, err := database.ApplyMigration(ctx, admin, alpha, migration, "preview"); err != nil || len(preview.Statements) != 2 {
		t.Fatalf("migration preview: %#v %v", preview, err)
	}
	if dry, err := database.ApplyMigration(ctx, admin, alpha, migration, "dry-run"); err != nil || !dry.DryRun {
		t.Fatalf("migration dry run: %#v %v", dry, err)
	}
	if after, err := database.ReviewSchema(ctx, admin, alpha, "items"); err != nil || after.Version != review.Version || after.Fingerprint != review.Fingerprint {
		t.Fatalf("dry run persisted state: %#v %v", after, err)
	}
	applied, err := database.ApplyMigration(ctx, admin, alpha, migration, "apply")
	if err != nil || applied.Version != 1 || applied.Fingerprint == review.Fingerprint {
		t.Fatalf("apply migration: %#v %v", applied, err)
	}
	if replay, err := database.ApplyMigration(ctx, admin, alpha, migration, "apply"); err != nil || !replay.Replayed || replay.Fingerprint != applied.Fingerprint {
		t.Fatalf("migration replay: %#v %v", replay, err)
	}
	migration.Steps = []database.MigrationStep{{Kind: "rename_column", Name: "note", NewName: "changed"}}
	if _, err := database.ApplyMigration(ctx, admin, alpha, migration, "apply"); !errors.Is(err, database.ErrMigrationConflict) {
		t.Fatalf("changed migration replay accepted: %v", err)
	}
	namesForDrift, _ := database.Names(alpha)
	schemaForDrift, _ := database.QuoteIdentifier(namesForDrift.Schema)
	if _, err := admin.ExecContext(ctx, "ALTER TABLE "+schemaForDrift+`."items" ADD COLUMN drift TEXT`); err != nil {
		t.Fatal(err)
	}
	if _, err := run(alpha, actor, "records.list", list, allow); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("schema drift accepted: %v", err)
	}
	if _, err := admin.ExecContext(ctx, "ALTER TABLE "+schemaForDrift+`."items" DROP COLUMN drift`); err != nil {
		t.Fatal(err)
	}
	if _, err := run(alpha, actor, "records.list", list, allow); err != nil {
		t.Fatalf("restored schema not available: %v", err)
	}
	deliveryCtx := project.WithCaller(ctx, alpha, database.DeliveryPrincipal)
	if _, err := store.ClaimChanges(project.WithCaller(ctx, alpha, actor), 1, time.Minute, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator reached delivery claim: %v", err)
	}
	t.Run("ordered_change_claim", func(t *testing.T) {
		verifyOrderedChangeClaim(t, ctx, admin, store, alpha)
	})
	// Separate connection pools model independent hosts contending for
	// the same durable queue; start both claim transactions together.
	secondHostPool, err := database.OpenPool(ctx, runtimeURL.String(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer secondHostPool.Close()
	secondHost, err := database.NewStore(secondHostPool, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	type claimResult struct {
		leases []database.ChangeLease
		err    error
	}
	startClaims := make(chan struct{})
	claims := make(chan claimResult, 2)
	for _, host := range []*database.Store{store, secondHost} {
		go func(host *database.Store) {
			<-startClaims
			leases, err := host.ClaimChanges(deliveryCtx, 1, time.Minute, allow)
			claims <- claimResult{leases: leases, err: err}
		}(host)
	}
	close(startClaims)
	firstClaim, secondClaim := <-claims, <-claims
	firstLease, secondLease := firstClaim.leases, secondClaim.leases
	if firstClaim.err != nil || secondClaim.err != nil || len(firstLease) != 1 || len(secondLease) != 1 ||
		firstLease[0].Attempt != 1 || secondLease[0].Attempt != 1 || firstLease[0].Sequence == secondLease[0].Sequence ||
		firstLease[0].Token == secondLease[0].Token {
		t.Fatalf("concurrent claims overlapped or failed: %#v %#v", firstClaim, secondClaim)
	}
	if firstLease[0].Sequence > secondLease[0].Sequence {
		firstLease, secondLease = secondLease, firstLease
	}
	if leases, err := secondHost.ClaimChanges(project.WithCaller(ctx, beta, database.DeliveryPrincipal), 1, time.Minute, allow); err != nil || len(leases) != 0 {
		t.Fatalf("cross-project delivery: %#v %v", leases, err)
	}
	lease := firstLease[0]
	if _, err := secondHost.RenewChangeLease(project.WithCaller(ctx, alpha, actor), lease.Sequence, lease.Token, 2*time.Minute, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("operator reached lease renewal: %v", err)
	}
	if _, err := secondHost.RenewChangeLease(project.WithCaller(ctx, beta, database.DeliveryPrincipal), lease.Sequence, lease.Token, 2*time.Minute, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("cross-project lease renewal: %v", err)
	}
	deniedRenewal := errors.New("renewal revoked")
	if _, err := secondHost.RenewChangeLease(deliveryCtx, lease.Sequence, lease.Token, 3*time.Minute, func() error { return deniedRenewal }); !errors.Is(err, deniedRenewal) {
		t.Fatalf("revoked renewal: %v", err)
	}
	var unchanged time.Time
	if err := admin.QueryRowContext(ctx, "SELECT lease_until FROM "+schemaForDrift+".\"_brain_outbox\" WHERE sequence=$1", lease.Sequence).Scan(&unchanged); err != nil || !unchanged.Equal(lease.LeaseUntil) {
		t.Fatalf("denied renewal changed lease: %v %v", unchanged, err)
	}
	renewed, err := secondHost.RenewChangeLease(deliveryCtx, lease.Sequence, lease.Token, 2*time.Minute, allow)
	if err != nil || !renewed.After(lease.LeaseUntil) {
		t.Fatalf("renewal did not extend lease: %v %v", renewed, err)
	}
	var attemptsAfterRenewal int
	if err := admin.QueryRowContext(ctx, "SELECT attempts FROM "+schemaForDrift+".\"_brain_outbox\" WHERE sequence=$1", lease.Sequence).Scan(&attemptsAfterRenewal); err != nil || attemptsAfterRenewal != lease.Attempt {
		t.Fatalf("renewal consumed an attempt: %d %v", attemptsAfterRenewal, err)
	}
	unchanged, err = secondHost.RenewChangeLease(deliveryCtx, lease.Sequence, lease.Token, time.Second, allow)
	if err != nil || !unchanged.Equal(renewed) {
		t.Fatalf("renewal shortened lease: %v %v", unchanged, err)
	}
	delivered := database.DeliveryOutcome{Status: "delivered"}
	if err := store.FinishChange(deliveryCtx, secondLease[0].Sequence, secondLease[0].Token, delivered, allow); err != nil {
		t.Fatalf("finish lease: %v", err)
	}
	if err := store.FinishChange(deliveryCtx, secondLease[0].Sequence, secondLease[0].Token, delivered, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("duplicate acknowledgement: %v", err)
	}
	outbox := schemaForDrift + `."_brain_outbox"`
	if _, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET lease_until=pg_catalog.clock_timestamp()-interval '1 second' WHERE sequence=$1", firstLease[0].Sequence); err != nil {
		t.Fatal(err)
	}
	if _, err := secondHost.RenewChangeLease(deliveryCtx, lease.Sequence, lease.Token, time.Minute, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("expired lease was revived: %v", err)
	}
	recovered, err := secondHost.ClaimChanges(deliveryCtx, 1, time.Minute, allow)
	if err != nil || len(recovered) != 1 || recovered[0].Sequence != firstLease[0].Sequence || recovered[0].Attempt != 2 || recovered[0].Token == firstLease[0].Token {
		t.Fatalf("expired lease recovery: %#v %v", recovered, err)
	}
	if _, err := store.RenewChangeLease(deliveryCtx, lease.Sequence, lease.Token, time.Minute, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale worker renewed replacement lease: %v", err)
	}
	if err := store.FinishChange(deliveryCtx, firstLease[0].Sequence, firstLease[0].Token, delivered, allow); !errors.Is(err, database.ErrDeliveryLease) {
		t.Fatalf("stale worker completed a replacement lease: %v", err)
	}
	if err := store.FinishChange(deliveryCtx, recovered[0].Sequence, recovered[0].Token, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET next_attempt_at=pg_catalog.clock_timestamp()-interval '1 second' WHERE sequence=$1", recovered[0].Sequence); err != nil {
		t.Fatal(err)
	}
	retry, err := store.ClaimChanges(deliveryCtx, 1, time.Minute, allow)
	if err != nil || len(retry) != 1 || retry[0].Sequence != recovered[0].Sequence || retry[0].Attempt != 3 {
		t.Fatalf("retry claim: %#v %v", retry, err)
	}
	if err := store.FinishChange(deliveryCtx, retry[0].Sequence, retry[0].Token, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+outbox+" SET finished_at=pg_catalog.clock_timestamp()-interval '8 days' WHERE sequence IN ($1,$2)", retry[0].Sequence, secondLease[0].Sequence); err != nil {
		t.Fatal(err)
	}
	if count, err := store.PurgeDelivered(deliveryCtx, 7, 100, func() error { return denied }); !errors.Is(err, denied) || count != 0 {
		t.Fatalf("revoked purge escaped: %d %v", count, err)
	}
	var retained int
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+outbox+" WHERE sequence IN ($1,$2)", retry[0].Sequence, secondLease[0].Sequence).Scan(&retained); err != nil || retained != 2 {
		t.Fatalf("denied purge removed retained events: %d %v", retained, err)
	}
	if count, err := store.PurgeDelivered(deliveryCtx, 7, 100, allow); err != nil || count != 1 {
		t.Fatalf("retention removed incorrect rows: %d %v", count, err)
	}
	t.Run("outbox_final_attempt_rollback", func(t *testing.T) {
		verifyFinalChangeAttempts(t, ctx, admin, store, alpha)
	})
	// Capacity pressure must reject the entire originating write, not just
	// the capture event. Use a disposable budget override rather than 10k writes.
	budgetTable := schemaForDrift + `."_brain_outbox_budget"`
	var originalOutstanding int
	if err := admin.QueryRowContext(ctx, "SELECT outstanding FROM "+budgetTable+" WHERE singleton").Scan(&originalOutstanding); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+budgetTable+" SET outstanding=10000 WHERE singleton"); err != nil {
		t.Fatal(err)
	}
	_, pressureErr := run(alpha, actor, "records.insert", `{"table":"items","fields":{"name":"queue-full","amount":"1"},"idempotency_key":"queue-full"}`, allow)
	if _, err := admin.ExecContext(ctx, "UPDATE "+budgetTable+" SET outstanding=$1 WHERE singleton", originalOutstanding); err != nil {
		t.Fatal(err)
	}
	if pressureErr == nil {
		t.Fatal("queue capacity did not reject mutation")
	}
	if filtered, err := run(alpha, actor, "records.list", `{"table":"items","filters":[{"column":"name","operator":"eq","value":"queue-full"}]}`, allow); err != nil || len(filtered["rows"].([]interface{})) != 0 {
		t.Fatalf("capacity rejection leaked a record: %#v %v", filtered, err)
	}
	var outstanding, pending int
	if err := admin.QueryRowContext(ctx, "SELECT outstanding FROM "+schemaForDrift+`."_brain_outbox_budget" WHERE singleton`).Scan(&outstanding); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+outbox+" WHERE delivery_state IN ('pending','leased')").Scan(&pending); err != nil || pending != outstanding {
		t.Fatalf("delivery budget mismatch: pending=%d outstanding=%d err=%v", pending, outstanding, err)
	}
	// With delivery dormant, beta keeps history without reserving queue slots.
	if _, err := run(beta, actor, "records.insert", `{"table":"items","fields":{"name":"historical-only","amount":"1"},"idempotency_key":"history-only"}`, allow); err != nil {
		t.Fatalf("disabled delivery blocked normal writes: %v", err)
	}
	if leases, err := store.ClaimChanges(project.WithCaller(ctx, beta, database.DeliveryPrincipal), 1, time.Minute, allow); err != nil || len(leases) != 0 {
		t.Fatalf("dormant delivery emitted historical events: %#v %v", leases, err)
	}
	// A temporary SQLite snapshot tests interruption, durable resume, exact
	// mapping, duplicate identities and source changes without production data.
	legacySource, err := sql.Open("sqlite", t.TempDir()+"/legacy.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer legacySource.Close()
	if _, err := legacySource.ExecContext(ctx, "CREATE TABLE plugin_table_rows (project_id TEXT,table_name TEXT,rows_json TEXT,PRIMARY KEY(project_id,table_name))"); err != nil {
		t.Fatal(err)
	}
	var legacyRows []string
	for i := 0; i < 205; i++ {
		legacyRows = append(legacyRows, fmt.Sprintf(`{"old_id":"legacy-%d","label":"value-%d","price":12345678901234567890.123456}`, i, i))
	}
	legacyJSON := "[" + strings.Join(legacyRows, ",") + "]"
	if _, err := legacySource.ExecContext(ctx, "INSERT INTO plugin_table_rows VALUES(?,?,?),(?,?,?)", alpha, "legacy-items", legacyJSON, alpha, "duplicates", `[{"old_id":"same"},{"old_id":"same"}]`); err != nil {
		t.Fatal(err)
	}
	page, err := database.LegacyInventory(ctx, legacySource, alpha, "", 1)
	if err != nil || len(page.Tables) != 1 || page.Tables[0].Table != "duplicates" || page.Next != "duplicates" {
		t.Fatalf("inventory: %#v %v", page, err)
	}
	targetDefinition := database.TableDefinition{Name: "imported", Columns: []database.ColumnDefinition{
		{Name: "legacy_index", Type: "bigint"},
		{Name: "legacy_payload", Type: "string"},
		{Name: "legacy_sha256", Type: "string"},
		{Name: "name", Type: "string", Nullable: true},
		{Name: "amount", Type: "decimal", Nullable: true},
	}, Indexes: []database.IndexDefinition{{Name: "imported_legacy_idx", Columns: []string{"legacy_index"}, Unique: true}}}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, targetDefinition); err != nil {
		t.Fatal(err)
	}
	mapping := database.ImportMapping{IdentityMode: "field", IdentityField: "old_id", Fields: []database.ImportFieldMapping{{Source: "label", Target: "name"}, {Source: "price", Target: "amount"}}}
	interrupted := errors.New("stop after checkpoint")
	partial, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "legacy-items", "imported", mapping, func(progress database.ImportProgress) error { return interrupted })
	if !errors.Is(err, interrupted) || partial.NextIndex != 100 || partial.Verified {
		t.Fatalf("checkpoint interruption: %#v %v", partial, err)
	}
	if _, err := run(alpha, actor, "records.list", `{"table":"imported"}`, allow); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("incomplete import exposed: %v", err)
	}
	verified, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "legacy-items", "imported", mapping, nil)
	if err != nil || !verified.Verified || verified.NextIndex != 205 {
		t.Fatalf("resumable import: %#v %v", verified, err)
	}
	imported, err := run(alpha, actor, "records.list", `{"table":"imported","filters":[{"column":"legacy_index","operator":"eq","value":"204"}]}`, allow)
	if err != nil || len(imported["rows"].([]interface{})) != 1 {
		t.Fatalf("verified import not readable: %#v %v", imported, err)
	}
	importedRow := imported["rows"].([]interface{})[0].(map[string]interface{})
	if importedRow["amount"] != "12345678901234567890.123456" || importedRow["name"] != "value-204" || importedRow["legacy_payload"] != legacyRows[204] {
		t.Fatalf("lossy imported values: %#v", importedRow)
	}
	if repeated, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "legacy-items", "imported", mapping, nil); err != nil || !repeated.Verified || repeated.NextIndex != 205 {
		t.Fatalf("resumable import replay: %#v %v", repeated, err)
	}
	if _, err := legacySource.ExecContext(ctx, "UPDATE plugin_table_rows SET rows_json=? WHERE project_id=? AND table_name=?", legacyJSON+" ", alpha, "legacy-items"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "legacy-items", "imported", mapping, nil); !errors.Is(err, database.ErrSnapshotConflict) {
		t.Fatalf("changed source accepted: %v", err)
	}
	targetDefinition.Name = "duplicate_import"
	targetDefinition.Indexes = nil
	if err := database.ApplyTableDefinition(ctx, admin, alpha, targetDefinition); err != nil {
		t.Fatal(err)
	}
	if duplicate, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "duplicates", "duplicate_import", mapping, nil); err == nil || duplicate.Verified || duplicate.NextIndex != 0 {
		t.Fatalf("duplicate source identity accepted: %#v %v", duplicate, err)
	}
	// An ambiguous nested row must not advance a resumable checkpoint or
	// become visible through the native record API. Keep the frozen source.
	targetDefinition.Name = "ambiguous_import"
	if err := database.ApplyTableDefinition(ctx, admin, alpha, targetDefinition); err != nil {
		t.Fatal(err)
	}
	const ambiguous = `[{"old_id":"valid","label":"first"},{"old_id":"bad","label":"second","metadata":{"value":1,"value":2}}]`
	if _, err := legacySource.ExecContext(ctx, "INSERT INTO plugin_table_rows VALUES(?,?,?)", alpha, "ambiguous-rows", ambiguous); err != nil {
		t.Fatal(err)
	}
	if progress, err := database.ImportLegacyResumable(ctx, legacySource, store, alpha, "ambiguous-rows", "ambiguous_import", mapping, nil); !errors.Is(err, database.ErrQuery) || progress.Verified || progress.NextIndex != 0 {
		t.Fatalf("ambiguous import advanced: %#v %v", progress, err)
	}
	if _, err := run(alpha, actor, "records.list", `{"table":"ambiguous_import"}`, allow); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("failed import exposed: %v", err)
	}
	var retainedSource string
	if err := legacySource.QueryRowContext(ctx, "SELECT rows_json FROM plugin_table_rows WHERE project_id=? AND table_name=?", alpha, "ambiguous-rows").Scan(&retainedSource); err != nil || retainedSource != ambiguous {
		t.Fatalf("ambiguous source modified: %v", err)
	}
	verifyBoundedLegacySnapshot(t, ctx, admin, store, legacySource, beta, alpha)
	mixed := `{"idempotency_key":"mixed-atomic","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"id":"00000000-0000-4000-8000-000000001001","name":"mixed","amount":"2"}}},{"operation":"records.get","payload":{"table":"items","id":"00000000-0000-4000-8000-000000001001"}}]}`
	mixedResult, err := run(alpha, actor, "records.transaction", mixed, allow)
	if err != nil || len(mixedResult["results"].([]interface{})) != 2 {
		t.Fatalf("mixed transaction: %#v %v", mixedResult, err)
	}
	if replayed, err := run(alpha, actor, "records.transaction", mixed, allow); err != nil || !reflect.DeepEqual(mixedResult, replayed) {
		t.Fatalf("mixed replay: %#v %v", replayed, err)
	}
	failedMixed := `{"idempotency_key":"mixed-rollback","operations":[{"operation":"records.insert","payload":{"table":"items","fields":{"name":"must-rollback","amount":"2"}}},{"operation":"records.delete","payload":{"table":"items","id":"00000000-0000-4000-8000-000000001001","version":"999"}}]}`
	if _, err := run(alpha, actor, "records.transaction", failedMixed, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("mixed rollback: %v", err)
	}
	if leaked, err := run(alpha, actor, "records.list", `{"table":"items","filters":[{"column":"name","operator":"eq","value":"must-rollback"}]}`, allow); err != nil || len(leaked["rows"].([]interface{})) != 0 {
		t.Fatalf("partial transaction leaked: %#v %v", leaked, err)
	}
	verifyPublishedReads(t, ctx, admin, store, alpha, beta, run)
	verifyOwnerWrites(t, ctx, admin, store, alpha, beta, run)
	verifyScopedCapture(t, ctx, admin, store, beta, alpha, run)
	verifyAdvancedSchema(t, ctx, admin, alpha, run)
	verifyCompositeCascades(t, ctx, admin, store, alpha, run)
	verifyRelationshipsAndOwnerWrites(t, ctx, admin, store, alpha)
	verifyDestructiveMigrations(t, ctx, admin, store, alpha)
	verifyPostgresWatchStore(t, ctx, admin, *runtimeURL, config, store, alpha)
	verifyPrincipalMatrixAndPoolIsolation(t, ctx, admin, *runtimeURL, alpha, beta)
	verifyDeclaredModelMigrationAndObservationReclaim(t, ctx, admin, store, alpha)
	verifyDurableFunctionsAndWorkflows(t, ctx, admin, store, alpha, beta)
	var current string
	if err := runtimePool.QueryRowContext(ctx, "SELECT current_user").Scan(&current); err != nil || current != login {
		t.Fatalf("transaction role leaked into pool: %q %v", current, err)
	}
	other, _ := database.Names(beta)
	schema, _ := database.QuoteIdentifier(other.Schema)
	err = store.WithinProject(project.WithCaller(ctx, alpha, actor), true, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
		_, err := tx.ExecContext(ctx, "SELECT id FROM "+schema+`."items"`)
		return err
	}, allow)
	if err == nil {
		t.Fatal("project runtime role read another project schema")
	}
	names, _ := database.Names(alpha)
	apiRole, _ := database.QuoteIdentifier(names.Runtime)
	ownerRole, _ := database.QuoteIdentifier(names.Owner)
	writerRole, _ := database.QuoteIdentifier(names.Writer)
	projectSchema, _ := database.QuoteIdentifier(names.Schema)
	assertUnsafeRole := func() {
		t.Helper()
		called := false
		err := store.WithinProject(project.WithCaller(ctx, alpha, actor), true, func(context.Context, *sql.Tx, database.Namespace) error {
			called = true
			return nil
		}, allow)
		if !errors.Is(err, database.ErrUnsafeRole) || called {
			t.Fatalf("unsafe role configuration reached application SQL: called=%v err=%v", called, err)
		}
	}
	for _, change := range []struct{ grant, revoke string }{
		{"GRANT " + writerRole + " TO " + apiRole, "REVOKE " + writerRole + " FROM " + apiRole},
		{"GRANT " + ownerRole + " TO " + quotedLogin, "REVOKE " + ownerRole + " FROM " + quotedLogin},
		{"GRANT " + apiRole + " TO " + writerRole, "REVOKE " + apiRole + " FROM " + writerRole},
		{"GRANT CREATE ON SCHEMA " + projectSchema + " TO " + apiRole, "REVOKE CREATE ON SCHEMA " + projectSchema + " FROM " + apiRole},
		{"GRANT USAGE ON SCHEMA " + projectSchema + " TO " + quotedLogin, "REVOKE USAGE ON SCHEMA " + projectSchema + " FROM " + quotedLogin},
		{"GRANT USAGE ON SCHEMA " + schema + " TO " + apiRole, "REVOKE USAGE ON SCHEMA " + schema + " FROM " + apiRole},
		{"GRANT " + apiRole + " TO " + quotedLogin + " WITH INHERIT TRUE", "GRANT " + apiRole + " TO " + quotedLogin + " WITH INHERIT FALSE"},
	} {
		if _, err := admin.ExecContext(ctx, change.grant); err != nil {
			t.Fatal(err)
		}
		assertUnsafeRole()
		if _, err := admin.ExecContext(ctx, change.revoke); err != nil {
			t.Fatal(err)
		}
		if _, err := run(alpha, actor, "records.list", list, allow); err != nil {
			t.Fatalf("safe role restoration failed: %v", err)
		}
	}
	// Configuration drift after admission must reject the transaction too.
	err = store.WithinProject(project.WithCaller(ctx, alpha, actor), true, func(ctx context.Context, tx *sql.Tx, _ database.Namespace) error {
		_, err := admin.ExecContext(ctx, "GRANT CREATE ON SCHEMA "+projectSchema+" TO "+apiRole)
		return err
	}, allow)
	if _, revokeErr := admin.ExecContext(ctx, "REVOKE CREATE ON SCHEMA "+projectSchema+" FROM "+apiRole); revokeErr != nil {
		t.Fatal(revokeErr)
	}
	if !errors.Is(err, database.ErrUnsafeRole) {
		t.Fatalf("role drift after admission did not fail commit: %v", err)
	}
	// Use the second isolated project after its delivery tests have restored
	// the default outbox state. Neither failure may reach commit authorization.
	const boundedID = "00000000-0000-4000-8000-000000001779"
	largeName := strings.Repeat("x", 24*1024)
	insertChild := fmt.Sprintf(`{"operation":"records.insert","payload":{"table":"items","fields":{"id":%q,"name":%q,"amount":"1"}}}`, boundedID, largeName)
	getChild := fmt.Sprintf(`{"operation":"records.get","payload":{"table":"items","id":%q}}`, boundedID)
	guardCalled := false
	batchGuard := func() error {
		guardCalled = true
		return nil
	}
	missingTable := fmt.Sprintf(`{"idempotency_key":"batch-missing-table","operations":[%s,{"operation":"records.get","payload":{"table":"missing_batch_table","id":%q}}]}`, insertChild, boundedID)
	if result, err := run(beta, actor, "records.transaction", missingTable, batchGuard); !errors.Is(err, database.ErrSchemaDrift) || result != nil || guardCalled {
		t.Fatalf("missing child table did not fail before commit: result=%v guard=%v err=%v", result != nil, guardCalled, err)
	}
	if _, err := run(beta, actor, "records.insert", `{"table":"missing_batch_table","fields":{"name":"absent"},"idempotency_key":"missing-table"}`, batchGuard); !errors.Is(err, database.ErrSchemaDrift) || guardCalled {
		t.Fatalf("missing write table reached commit: guard=%v err=%v", guardCalled, err)
	}
	// Each individual response fits the row budget, but eight 24 KiB
	// results exceed the transaction-wide 190 KiB response ceiling.
	oversized := fmt.Sprintf(`{"idempotency_key":"batch-result-boundary","operations":[%s%s]}`, insertChild, strings.Repeat(","+getChild, 8))
	if result, err := run(beta, actor, "records.transaction", oversized, batchGuard); !errors.Is(err, database.ErrQuery) || result != nil || guardCalled {
		t.Fatalf("oversized batch response did not roll back: result=%v guard=%v err=%v", result != nil, guardCalled, err)
	}
	readBounded := fmt.Sprintf(`{"table":"items","id":%q}`, boundedID)
	if result, err := run(beta, actor, "records.get", readBounded, allow); !errors.Is(err, database.ErrConflict) || result != nil {
		t.Fatalf("failed transaction leaked its inserted row: result=%v err=%v", result != nil, err)
	}
	// Reuse the failed transaction's key with a smaller response. A
	// prematurely committed retry receipt would reject this changed digest.
	smaller := fmt.Sprintf(`{"idempotency_key":"batch-result-boundary","operations":[%s,%s]}`, insertChild, getChild)
	bounded, err := run(beta, actor, "records.transaction", smaller, batchGuard)
	if err != nil || !guardCalled || len(bounded["results"].([]interface{})) != 2 {
		t.Fatalf("bounded batch retry failed: guard=%v err=%v", guardCalled, err)
	}
	if replayed, err := run(beta, actor, "records.transaction", smaller, allow); err != nil || !reflect.DeepEqual(bounded, replayed) {
		t.Fatalf("bounded batch replay failed: %v", err)
	}
	// The reserved writer has no table access, even if it supplies an
	// operator-looking custom session setting.
	writerTx, err := admin.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writerTx.Rollback()
	if _, err := writerTx.ExecContext(ctx, "SET LOCAL ROLE "+writerRole); err != nil {
		t.Fatal(err)
	}
	if _, err := writerTx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id','operator:forged',true)"); err != nil {
		t.Fatal(err)
	}
	if _, err := writerTx.ExecContext(ctx, "SELECT id FROM "+projectSchema+`."items"`); err == nil {
		t.Fatal("writer forged operator identity through a custom GUC")
	}
}
