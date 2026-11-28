package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

// BulkInput is the public wire shape. Every row belongs to the single table
// and capability admitted by the permission broker; no row may name another
// operation, table, project or principal.
type BulkInput struct {
	ID      string                 `json:"id,omitempty"`
	Version string                 `json:"version,omitempty"`
	Fields  map[string]interface{} `json:"fields,omitempty"`
}

func validateBulkInput(kind string, inputs []BulkInput) error {
	if len(inputs) == 0 || len(inputs) > MaxBulkRows {
		return ErrQuery
	}
	seen := map[string]bool{}
	for _, input := range inputs {
		if len(input.Fields) > 128 {
			return ErrQuery
		}
		var id string
		switch kind {
		case "records.bulk_insert":
			if input.ID != "" || input.Version != "" || input.Fields == nil {
				return ErrQuery
			}
			if value, present := input.Fields["id"]; present {
				var ok bool
				id, ok = value.(string)
				if !ok || !uuidPattern.MatchString(id) {
					return ErrQuery
				}
			}
		case "records.bulk_update", "records.bulk_delete":
			version, err := strconv.ParseInt(input.Version, 10, 64)
			if !uuidPattern.MatchString(input.ID) || err != nil || version < 1 {
				return ErrQuery
			}
			id = input.ID
			if (kind == "records.bulk_update" && len(input.Fields) == 0) || (kind == "records.bulk_delete" && input.Fields != nil) {
				return ErrQuery
			}
		default:
			return ErrQuery
		}
		if id != "" {
			id = strings.ToLower(id)
			if seen[id] {
				return ErrQuery
			}
			seen[id] = true
		}
	}
	return nil
}

func newBulkRecordID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	value := hex.EncodeToString(raw[:])
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:], nil
}

func normalizeBulkRows(kind string, table Table, inputs []BulkInput) ([]BulkRow, error) {
	if err := validateBulkInput(kind, inputs); err != nil {
		return nil, err
	}
	rows := make([]BulkRow, 0, len(inputs))
	for _, input := range inputs {
		fields := make(map[string]interface{}, len(input.Fields)+1)
		for name, value := range input.Fields {
			normalized, err := NormalizeValue(table.Column(name), value)
			if err != nil {
				return nil, err
			}
			fields[name] = normalized
		}
		id := strings.ToLower(input.ID)
		version, _ := strconv.ParseInt(input.Version, 10, 64)
		if kind == "records.bulk_insert" {
			if value, ok := fields["id"]; ok {
				id = strings.ToLower(value.(string))
			} else {
				var err error
				id, err = newBulkRecordID()
				if err != nil {
					return nil, err
				}
			}
			fields["id"] = id
		}
		rows = append(rows, BulkRow{ID: id, Version: version, Fields: fields})
	}
	return rows, nil
}

func executeBulk(ctx context.Context, tx *sql.Tx, namespace Namespace, table Table, kind string, inputs []BulkInput) (json.RawMessage, error) {
	rows, err := normalizeBulkRows(kind, table, inputs)
	if err != nil {
		return nil, err
	}
	var statements []Statement
	switch kind {
	case "records.bulk_insert", "records.bulk_delete":
		var statement Statement
		if kind == "records.bulk_insert" {
			statement, err = BuildBulkInsert(namespace, table.Relation(), rows)
		} else {
			statement, err = BuildBulkDelete(namespace, table.Relation(), rows)
		}
		if err != nil {
			return nil, err
		}
		statements = []Statement{statement}
	case "records.bulk_update":
		statements, err = BuildBulkUpdate(namespace, table, rows)
		if err != nil {
			return nil, err
		}
	default:
		return nil, ErrQuery
	}
	returned := make(map[string]map[string]interface{}, len(rows))
	for _, statement := range statements {
		results, err := ExecuteRows(ctx, tx, statement, len(rows))
		if err != nil {
			return nil, err
		}
		for _, record := range results {
			id, ok := record["id"].(string)
			if !ok || returned[id] != nil {
				return nil, ErrConflict
			}
			returned[id] = record
		}
	}
	// A stale, missing or RLS-denied record makes the complete transaction
	// fail. Return results in the same order as the request, not SQL order.
	ordered := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		record := returned[row.ID]
		if record == nil {
			return nil, ErrConflict
		}
		ordered = append(ordered, record)
	}
	if len(returned) != len(rows) {
		return nil, ErrConflict
	}
	return json.Marshal(map[string]interface{}{"table": table.Name, "rows": ordered})
}
