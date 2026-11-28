package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"strings"
)

type LegacyInventoryItem struct {
	Table string `json:"table"`
	Bytes int64  `json:"bytes"`
}

type LegacyInventoryPage struct {
	Tables []LegacyInventoryItem `json:"tables"`
	Next   string                `json:"next,omitempty"`
}

func validLegacyName(name string) bool {
	return name != "" && len(name) <= 1024 && !strings.ContainsRune(name, 0)
}

// LegacyInventory reads only the old SQLite registry; it never creates or
// updates source tables. Pagination is based on the original table name.
func LegacyInventory(ctx context.Context, source *sql.DB, projectID, after string, limit int) (LegacyInventoryPage, error) {
	if source == nil || limit < 1 || limit > 100 || (after != "" && !validLegacyName(after)) {
		return LegacyInventoryPage{}, ErrQuery
	}
	if _, err := Names(projectID); err != nil {
		return LegacyInventoryPage{}, err
	}
	rows, err := source.QueryContext(ctx, `SELECT table_name,length(CAST(rows_json AS BLOB)) FROM plugin_table_rows
WHERE project_id=? AND table_name COLLATE BINARY > ? ORDER BY table_name COLLATE BINARY LIMIT ?`, projectID, after, limit+1)
	if err != nil {
		return LegacyInventoryPage{}, err
	}
	defer rows.Close()
	page := LegacyInventoryPage{Tables: []LegacyInventoryItem{}}
	for rows.Next() {
		var item LegacyInventoryItem
		if err := rows.Scan(&item.Table, &item.Bytes); err != nil {
			return LegacyInventoryPage{}, err
		}
		page.Tables = append(page.Tables, item)
	}
	if err := rows.Err(); err != nil {
		return LegacyInventoryPage{}, err
	}
	if len(page.Tables) > limit {
		page.Next = page.Tables[limit-1].Table
		page.Tables = page.Tables[:limit]
	}
	return page, nil
}

type legacySourceReader struct {
	ctx       context.Context
	tx        *sql.Tx
	projectID string
	table     string
	size      int64
	offset    int64
}

func openLegacyReader(ctx context.Context, tx *sql.Tx, projectID, table string) (*legacySourceReader, error) {
	if tx == nil || !validLegacyName(table) {
		return nil, ErrQuery
	}
	if _, err := Names(projectID); err != nil {
		return nil, err
	}
	reader := &legacySourceReader{ctx: ctx, tx: tx, projectID: projectID, table: table}
	if err := tx.QueryRowContext(ctx, "SELECT length(CAST(rows_json AS BLOB)) FROM plugin_table_rows WHERE project_id=? AND table_name=?", projectID, table).Scan(&reader.size); err != nil || reader.size < 2 || reader.size > MaxLegacySnapshotBytes {
		return nil, ErrQuery
	}
	return reader, nil
}

func (reader *legacySourceReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if reader.offset == reader.size {
		return 0, io.EOF
	}
	size := int64(len(buffer))
	if size > MaxLegacyRowBytes {
		size = MaxLegacyRowBytes
	}
	if remaining := reader.size - reader.offset; size > remaining {
		size = remaining
	}
	var chunk []byte
	err := reader.tx.QueryRowContext(reader.ctx, "SELECT substr(CAST(rows_json AS BLOB),?,?) FROM plugin_table_rows WHERE project_id=? AND table_name=?", reader.offset+1, size, reader.projectID, reader.table).Scan(&chunk)
	if err != nil {
		return 0, err
	}
	if int64(len(chunk)) != size {
		return 0, ErrSnapshotConflict
	}
	reader.offset += size
	return copy(buffer, chunk), nil
}

func digestLegacySource(reader *legacySourceReader) (string, error) {
	hash := sha256.New()
	count, err := io.Copy(hash, reader)
	if err != nil {
		return "", err
	}
	if count != reader.size {
		return "", ErrSnapshotConflict
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
