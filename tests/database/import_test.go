package database_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestLegacyIDsAreStableAndScoped(t *testing.T) {
	id := database.LegacyRecordID("alpha", "users", 0)
	if id != database.LegacyRecordID("alpha", "users", 0) || len(id) != 36 || id[14] != '8' {
		t.Fatalf("invalid deterministic UUID %q", id)
	}
	for _, other := range []string{
		database.LegacyRecordID("beta", "users", 0),
		database.LegacyRecordID("alpha", "other", 0),
		database.LegacyRecordID("alpha", "users", 1),
	} {
		if id == other {
			t.Fatal("legacy identity collision")
		}
	}
}

func TestReadLegacySnapshotBoundsAndIdentity(t *testing.T) {
	ctx := context.Background()
	source, err := sql.Open("sqlite", t.TempDir()+"/snapshot.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if _, err := source.ExecContext(ctx, "CREATE TABLE plugin_table_rows (project_id TEXT,table_name TEXT,rows_json TEXT,PRIMARY KEY(project_id,table_name))"); err != nil {
		t.Fatal(err)
	}
	const valid = `[ {"id":"old","amount":12345678901234567890.123456} ]`
	if _, err := source.ExecContext(ctx, "INSERT INTO plugin_table_rows VALUES(?,?,?)", "alpha", "items", valid); err != nil {
		t.Fatal(err)
	}
	snapshot, err := database.ReadLegacySnapshot(ctx, source, "alpha", "items")
	digest := sha256.Sum256([]byte(valid))
	if err != nil || len(snapshot.Rows) != 1 || string(snapshot.Rows[0]) != `{"id":"old","amount":12345678901234567890.123456}` || snapshot.Digest != hex.EncodeToString(digest[:]) {
		t.Fatalf("snapshot bytes or digest changed: %#v %v", snapshot, err)
	}
	for _, name := range []string{"", "bad\x00name", strings.Repeat("x", 1025), "missing"} {
		if _, err := database.ReadLegacySnapshot(ctx, source, "alpha", name); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("invalid source name accepted: %v", err)
		}
	}
	if _, err := database.ReadLegacySnapshot(ctx, nil, "alpha", "items"); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("nil source accepted: %v", err)
	}
	if _, err := database.ReadLegacySnapshot(ctx, source, "../alpha", "items"); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("invalid project accepted: %v", err)
	}
	if _, err := database.ReadLegacySnapshot(ctx, source, "beta", "items"); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("cross-project source accepted: %v", err)
	}
	for _, malformed := range []interface{}{"[", "null", "{}", "[" + strings.Repeat("null,", 1000) + "null]", "[" + strings.Repeat(" ", 4*1024*1024) + "]", nil} {
		if _, err := source.ExecContext(ctx, "UPDATE plugin_table_rows SET rows_json=? WHERE project_id=? AND table_name=?", malformed, "alpha", "items"); err != nil {
			t.Fatal(err)
		}
		if _, err := database.ReadLegacySnapshot(ctx, source, "alpha", "items"); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("malformed or oversized source accepted: %v", err)
		}
	}
	if _, err := source.ExecContext(ctx, "UPDATE plugin_table_rows SET rows_json='[]' WHERE project_id='alpha' AND table_name='items'"); err != nil {
		t.Fatal(err)
	}
	if snapshot, err := database.ReadLegacySnapshot(ctx, source, "alpha", "items"); err != nil || snapshot.Rows == nil || len(snapshot.Rows) != 0 {
		t.Fatalf("valid empty snapshot rejected: %#v %v", snapshot, err)
	}
}
