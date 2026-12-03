package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyReviewedServerWrites(t *testing.T, ctx context.Context, admin *sql.DB, r *plugin.Registry, store *database.Store, projectID string, m plugin.Manifest) {
	t.Helper()
	t.Run("reviewed_server_writes", func(t *testing.T) {
		const name = "server_mutations"
		if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: name, Columns: []database.ColumnDefinition{
			{Name: "name", Type: "string"},
		}}); err != nil {
			t.Fatal(err)
		}
		for _, operation := range []string{"list", "insert", "update", "delete"} {
			route, _ := m.Route("database.records." + operation)
			if err := r.GrantResource(projectID, m.ID, m.Version, route.Capability, name); err != nil {
				t.Fatal(err)
			}
			createAccessRule(t, r, projectID, "server-mutations-"+operation, "host", m, route, name, true)
		}
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		columns := []string{"id", database.VersionColumn}
		_, bearer, err := store.IssueServerCredential(caller, []database.ServerCredentialGrant{
			{Database: "database", Table: name, Operation: "read", ReadColumns: []string{"id", "name"}},
			{Database: "database", Table: name, Operation: "insert", ReadColumns: columns, WriteColumns: []string{"name"}},
			{Database: "database", Table: name, Operation: "update", ReadColumns: columns, WriteColumns: []string{"name"}},
			{Database: "database", Table: name, Operation: "delete", ReadColumns: columns},
		}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		run := func(kind, body string) (json.RawMessage, error) {
			return r.ExecuteServerCredentialCommand(ctx, projectID, bearer, "records."+kind, json.RawMessage(body))
		}
		insert := `{"table":"server_mutations","fields":{"name":"one"},"idempotency_key":"insert"}`
		if result, err := run("insert", insert); !errors.Is(err, plugin.ErrActorDenied) || result != nil {
			t.Fatal("unreviewed write succeeded")
		}
		review, err := database.ReviewSchema(ctx, admin, projectID, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "review-server-writes", Version: 1, Table: name, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private", ServerWrites: []string{"insert", "update", "delete"}}}, "apply"); err != nil {
			t.Fatal(err)
		}
		raw, err := run("insert", insert)
		var receipt struct {
			Record map[string]string
		}
		if err != nil || json.Unmarshal(raw, &receipt) != nil || len(receipt.Record) != 2 || receipt.Record["id"] == "" || receipt.Record[database.VersionColumn] != "1" {
			t.Fatalf("invalid insert receipt: %s, %v", raw, err)
		}
		id := receipt.Record["id"]
		// JSONB may reorder keys and add whitespace. Assert the actual
		// response fields and durable effects instead of wire formatting.
		assertReplay := func(kind, body, version string) {
			t.Helper()
			retry, err := run(kind, body)
			var replay struct {
				Table  string
				Record map[string]string
			}
			if err != nil || json.Unmarshal(retry, &replay) != nil || replay.Table != name ||
				!maps.Equal(replay.Record, map[string]string{"id": id, database.VersionColumn: version}) {
				t.Fatalf("%s replay failed: %s, %v", kind, retry, err)
			}
		}
		assertReplay("insert", insert, "1")
		ns, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."server_mutations"`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("insert replay duplicated durable effect: %d, %v", count, err)
		}
		update := fmt.Sprintf(`{"table":"server_mutations","id":%q,"version":"1","fields":{"name":"two"},"idempotency_key":"update"}`, id)
		if raw, err := run("update", update); err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Record[database.VersionColumn] != "2" {
			t.Fatalf("update failed: %s, %v", raw, err)
		}
		assertReplay("update", update, "2")
		var savedName, savedVersion string
		if err := admin.QueryRowContext(ctx, "SELECT name,_brain_version::text FROM "+schema+`."server_mutations" WHERE id=$1`, id).Scan(&savedName, &savedVersion); err != nil || savedName != "two" || savedVersion != "2" {
			t.Fatalf("update replay changed durable record: %q/%q, %v", savedName, savedVersion, err)
		}
		if raw, err := run("list", `{"table":"server_mutations","columns":["name"]}`); err != nil || string(raw) == "" {
			t.Fatalf("read failed: %v", err)
		} else {
			var page struct{ Rows []json.RawMessage }
			if json.Unmarshal(raw, &page) != nil || len(page.Rows) != 0 {
				t.Fatal("write publication granted standing read access")
			}
		}
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedWrites": false}); err != nil {
			t.Fatal(err)
		}
		if result, err := run("update", update); !errors.Is(err, plugin.ErrActorDenied) || result != nil {
			t.Fatal("disabled gate replayed write")
		}
		if err := r.Configure(projectID, m.ID, m.Version, map[string]any{"publishedWrites": true}); err != nil {
			t.Fatal(err)
		}
		remove := fmt.Sprintf(`{"table":"server_mutations","id":%q,"version":"2","idempotency_key":"delete"}`, id)
		if raw, err := run("delete", remove); err != nil || !json.Valid(raw) {
			t.Fatalf("delete failed: %v", err)
		}
		assertReplay("delete", remove, "2")
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."server_mutations"`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("unexpected durable effects: %d, %v", count, err)
		}
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."_brain_outbox" WHERE table_name=$1 AND record_id=$2`, name, id).Scan(&count); err != nil || count != 3 {
			t.Fatalf("retries duplicated outbox effects: %d, %v", count, err)
		}
		review, err = database.ReviewSchema(ctx, admin, projectID, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "disable-server-writes", Version: 2, Table: name, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private"}}, "apply"); err != nil {
			t.Fatal(err)
		}
		if result, err := run("insert", insert); err == nil || result != nil {
			t.Fatal("disabled publication replayed old receipt")
		}
	})
}
