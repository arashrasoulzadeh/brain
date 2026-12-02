package database_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyBoundedLegacySnapshot(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, source *sql.DB, projectID, otherProject string) {
	t.Helper()
	const sourceName = "bounded-source"
	const targetName = "bounded_import"
	const first = `{"id":"legacy-id","name":"first","amount":12345678901234567890.123456,"large_count":9007199254740993,"unknown":{"kept":true}}`
	const second = `{"name":"second","unknown":{"value":1,"Value":2}}`
	valid := "[" + first + "," + second + "]"
	if _, err := source.ExecContext(ctx, "INSERT INTO plugin_table_rows VALUES(?,?,?)", projectID, sourceName, valid); err != nil {
		t.Fatal(err)
	}
	definition := database.TableDefinition{Name: targetName, Columns: []database.ColumnDefinition{
		{Name: "legacy_index", Type: "bigint"},
		{Name: "legacy_payload", Type: "string"},
		{Name: "legacy_sha256", Type: "string"},
		{Name: "name", Type: "string"},
		{Name: "amount", Type: "decimal", Nullable: true},
		{Name: "large_count", Type: "bigint", Nullable: true},
	}}
	if err := database.ApplyTableDefinition(ctx, admin, projectID, definition); err != nil {
		t.Fatal(err)
	}
	names, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := database.QuoteIdentifier(names.Schema)
	if err != nil {
		t.Fatal(err)
	}
	target := schema + `."bounded_import"`
	allow := func() error { return nil }
	read := func(raw string) database.Snapshot {
		t.Helper()
		if _, err := source.ExecContext(ctx, "UPDATE plugin_table_rows SET rows_json=? WHERE project_id=? AND table_name=?", raw, projectID, sourceName); err != nil {
			t.Fatal(err)
		}
		snapshot, err := database.ReadLegacySnapshot(ctx, source, projectID, sourceName)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	run := func(id, legacy, table string, snapshot database.Snapshot, guard func() error) error {
		t.Helper()
		return store.WithinProject(project.WithCaller(ctx, projectID, database.LegacyImportPrincipal), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.ImportSnapshot(ctx, tx, ns, id, legacy, table, snapshot)
		}, guard)
	}
	count := func(want int) {
		t.Helper()
		var actual int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+target).Scan(&actual); err != nil || actual != want {
			t.Fatalf("import target count=%d want=%d err=%v", actual, want, err)
		}
	}
	for _, bad := range []string{
		"[" + first + `,{"name":"one","name":"ambiguous"}]`,
		"[" + first + `,{"name":"second","unknown":{"value":1,"value":2}}]`,
		"[" + first + `,{"name":"second","unknown":[{"value":1,"\u0076alue":2}]}]`,
		"[" + first + `,{"name":"` + "\xff" + `"}]`,
		"[" + first + ",null]",
		"[" + first + `,{"name":"second","amount":"invalid decimal"}]`,
		"[" + first + `,{"name":"` + strings.Repeat("x", 64*1024) + `"}]`,
	} {
		if err := run(projectID, sourceName, targetName, read(bad), allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid legacy row accepted: %v", err)
		}
		count(0)
	}
	snapshot := read(valid)
	if err := run(otherProject, sourceName, targetName, snapshot, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("cross-project import accepted: %v", err)
	}
	if err := run(projectID, "", targetName, snapshot, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("empty source identity accepted: %v", err)
	}
	if err := run(projectID, sourceName, "items", snapshot, allow); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("target without import metadata accepted: %v", err)
	}
	if err := run(projectID, sourceName, targetName, database.Snapshot{Rows: snapshot.Rows, Digest: strings.Repeat("z", 64)}, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("invalid snapshot digest accepted: %v", err)
	}
	if err := run(projectID, sourceName, targetName, database.Snapshot{Rows: []json.RawMessage{json.RawMessage(first), json.RawMessage("[")}, Digest: snapshot.Digest}, allow); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("malformed direct snapshot accepted: %v", err)
	}
	count(0)
	revoked := errors.New("fixture commit denied")
	if err := run(projectID, sourceName, targetName, snapshot, func() error { return revoked }); !errors.Is(err, revoked) {
		t.Fatalf("commit denial not preserved: %v", err)
	}
	count(0)
	if err := run(projectID, sourceName, targetName, snapshot, allow); err != nil {
		t.Fatal(err)
	}
	count(2)
	id := database.LegacyRecordID(projectID, sourceName, 0)
	digest := sha256.Sum256([]byte(first))
	var name, amount, largeCount, raw, hash string
	var index, version int64
	if err := admin.QueryRowContext(ctx, "SELECT name,amount::text,large_count::text,legacy_payload,legacy_sha256,legacy_index,_brain_version FROM "+target+" WHERE id=$1", id).
		Scan(&name, &amount, &largeCount, &raw, &hash, &index, &version); err != nil || name != "first" || amount != "12345678901234567890.123456" || largeCount != "9007199254740993" || raw != first || hash != hex.EncodeToString(digest[:]) || index != 0 || version != 1 {
		t.Fatalf("lossy bounded import: %q %q %q %d %d %v", name, amount, largeCount, index, version, err)
	}
	if err := run(projectID, sourceName, targetName, snapshot, allow); err != nil {
		t.Fatalf("identical snapshot replay failed: %v", err)
	}
	count(2)
	changed := read("[" + first + `,{"name":"changed"}]`)
	if err := run(projectID, sourceName, targetName, changed, allow); !errors.Is(err, database.ErrSnapshotConflict) {
		t.Fatalf("changed source replay accepted: %v", err)
	}
	count(2)
	if err := run(projectID, sourceName, targetName, read("["+first+"]"), allow); !errors.Is(err, database.ErrSnapshotConflict) {
		t.Fatalf("truncated source replay accepted: %v", err)
	}
	count(2)
}
