package database

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"
)

// ExecuteRows runs a bounded statement built by trusted relational primitives.
// It supports SELECT and RETURNING from DML, not arbitrary plugin SQL.
func ExecuteRows(ctx context.Context, tx *sql.Tx, statement Statement, maxRows int) ([]map[string]interface{}, error) {
	if maxRows < 1 || maxRows > 101 {
		return nil, ErrQuery
	}
	rows, err := tx.QueryContext(ctx, statement.SQL, statement.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 || len(columns) > 128 {
		return nil, ErrQuery
	}
	results := []map[string]interface{}{}
	total := 0
	for rows.Next() {
		if len(results) >= maxRows {
			return nil, ErrQuery
		}
		values := make([]interface{}, len(columns))
		dest := make([]interface{}, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(map[string]interface{}, len(columns))
		for i, column := range columns {
			encoded, err := wireValue(column.DatabaseTypeName(), values[i])
			if err != nil {
				return nil, err
			}
			row[column.Name()] = encoded
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		total += len(encoded)
		if total > 200*1024 {
			return nil, ErrQuery
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

func wireValue(native string, value interface{}) (interface{}, error) {
	if value == nil {
		return nil, nil
	}
	switch data := value.(type) {
	case int64:
		if native == "INT8" {
			return strconv.FormatInt(data, 10), nil
		}
		return data, nil
	case []byte:
		switch native {
		case "BYTEA":
			return base64.StdEncoding.EncodeToString(data), nil
		case "JSON", "JSONB":
			if !json.Valid(data) {
				return nil, ErrSchemaDrift
			}
			return json.RawMessage(append([]byte(nil), data...)), nil
		default:
			return string(data), nil
		}
	case time.Time:
		if native == "DATE" {
			return data.Format("2006-01-02"), nil
		}
		return data.UTC().Format(time.RFC3339Nano), nil
	case string:
		if native == "JSON" || native == "JSONB" {
			if !json.Valid([]byte(data)) {
				return nil, ErrSchemaDrift
			}
			return json.RawMessage(data), nil
		}
		return data, nil
	case bool, float64:
		return data, nil
	default:
		return nil, ErrSchemaDrift
	}
}
