package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrSnapshotConflict = errors.New("legacy snapshot changed or target contains conflicting records")

type Snapshot struct {
	Rows   []json.RawMessage
	Digest string
}

// ReadLegacySnapshot only reads the old SQLite table. Callers must stop legacy
// writers during import; two independent databases cannot share one commit.
func ReadLegacySnapshot(ctx context.Context, source *sql.DB, projectID, table string) (Snapshot, error) {
	if source == nil || table == "" || len(table) > 1024 || strings.ContainsRune(table, 0) {
		return Snapshot{}, ErrQuery
	}
	if _, err := Names(projectID); err != nil {
		return Snapshot{}, err
	}
	var raw sql.NullString
	err := source.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(rows_json AS BLOB))<=? THEN rows_json ELSE NULL END
FROM plugin_table_rows WHERE project_id=? AND table_name=?`, 4*1024*1024, projectID, table).Scan(&raw)
	if err != nil || !raw.Valid {
		return Snapshot{}, ErrQuery
	}
	var rows []json.RawMessage
	if json.Unmarshal([]byte(raw.String), &rows) != nil || rows == nil || len(rows) > 1000 {
		return Snapshot{}, ErrQuery
	}
	digest := sha256.Sum256([]byte(raw.String))
	return Snapshot{Rows: rows, Digest: hex.EncodeToString(digest[:])}, nil
}

// LegacyRecordID is deterministic for the frozen source snapshot's row
// position. Original IDs and exact JSON bytes are preserved in legacy_payload.
func LegacyRecordID(projectID, sourceTable string, index int) string {
	sum := sha256.Sum256([]byte(projectID + "\x00" + sourceTable + "\x00" + strconv.Itoa(index)))
	sum[6] = (sum[6] & 0x0f) | 0x80 // RFC 9562 custom UUID version 8.
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// ImportSnapshot copies a bounded frozen snapshot into an explicitly created
// native table. Every raw row is retained losslessly, and matching writable
// native fields are populated using their catalog types. The entire import is
// one transaction; conflicting reruns or unrelated target rows abort it.
func ImportSnapshot(ctx context.Context, tx *sql.Tx, namespace Namespace, projectID, sourceName, targetName string, snapshot Snapshot) error {
	if len(snapshot.Rows) > 1000 || len(snapshot.Digest) != 64 {
		return ErrQuery
	}
	names, err := Names(projectID)
	if err != nil || names != namespace {
		return ErrScopeRequired
	}
	table, err := Inspect(ctx, tx, namespace, targetName)
	if err != nil {
		return err
	}
	progress, err := qualifiedRelation(namespace, "_brain_import_progress")
	if err != nil {
		return err
	}
	var resumable bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+progress+" WHERE target_name=$1)", targetName).Scan(&resumable); err != nil {
		return err
	}
	if resumable {
		return ErrSnapshotConflict
	}
	for name, typ := range map[string]string{"legacy_index": "bigint", "legacy_payload": "string", "legacy_sha256": "string"} {
		column := table.Column(name)
		if column.Type != typ || column.Nullable || !column.Insertable || !column.Readable {
			return ErrSchemaDrift
		}
	}
	target, err := qualifiedRelation(namespace, targetName)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "LOCK TABLE "+target+" IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	relation := table.Relation()
	for index, raw := range snapshot.Rows {
		if len(raw) > 64*1024 || !json.Valid(raw) {
			return ErrQuery
		}
		var legacy map[string]interface{}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if decoder.Decode(&legacy) != nil || legacy == nil {
			return ErrQuery
		}
		id := LegacyRecordID(projectID, sourceName, index)
		digest := sha256.Sum256(raw)
		hash := hex.EncodeToString(digest[:])
		fields := map[string]interface{}{
			"id": id, "legacy_index": int64(index), "legacy_payload": string(raw), "legacy_sha256": hash,
		}
		for _, column := range table.Columns {
			if _, reserved := fields[column.Name]; reserved || !column.Insertable {
				continue
			}
			value, present := legacy[column.Name]
			if !present {
				continue
			}
			// Old JSON snapshots used numeric literals even for values that
			// now have lossless string wire representations.
			if number, ok := value.(json.Number); ok && (column.Type == "bigint" || column.Type == "decimal") {
				value = string(number)
			}
			normalized, err := NormalizeValue(column, value)
			if err != nil {
				return err
			}
			fields[column.Name] = normalized
		}
		statement, err := BuildInsert(namespace, relation, fields)
		if err != nil {
			return err
		}
		statement.SQL = strings.Replace(statement.SQL, " RETURNING ", ` ON CONFLICT ("id") DO NOTHING RETURNING `, 1)
		inserted, err := ExecuteRows(ctx, tx, statement, 1)
		if err != nil {
			return err
		}
		if len(inserted) == 1 {
			continue
		}
		var savedIndex int64
		var savedPayload, savedHash string
		var savedVersion int64
		err = tx.QueryRowContext(ctx, `SELECT legacy_index,legacy_payload,legacy_sha256,_brain_version FROM `+target+` WHERE id=$1`, id).
			Scan(&savedIndex, &savedPayload, &savedHash, &savedVersion)
		if err != nil || savedIndex != int64(index) || savedPayload != string(raw) || savedHash != hash || savedVersion != 1 {
			return ErrSnapshotConflict
		}
	}
	var count int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+target).Scan(&count); err != nil {
		return err
	}
	if count != int64(len(snapshot.Rows)) {
		return ErrSnapshotConflict
	}
	return nil
}
