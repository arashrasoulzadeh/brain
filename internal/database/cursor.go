package database

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
)

const maxSortCursorLength = 192 * 1024

type sortCursor struct {
	Version int           `json:"version"`
	Table   string        `json:"table"`
	Scope   string        `json:"scope"`
	Order   []Sort        `json:"order"`
	Values  []interface{} `json:"values"`
}

// sortScope binds a pagination cursor to the original filter tree. This is
// not an authorization token: every page still revalidates the current catalog
// and permission broker grants.
func sortScope(filters []Predicate) (string, error) {
	encoded, err := json.Marshal(filters)
	if err != nil {
		return "", ErrQuery
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func decodeSortCursor(token string, table Table, order []Sort, scope string) ([]interface{}, error) {
	if len(token) == 0 || len(token) > maxSortCursorLength {
		return nil, ErrQuery
	}
	encoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || !json.Valid(encoded) {
		return nil, ErrQuery
	}
	var cursor sortCursor
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil || cursor.Version != 1 || cursor.Table != table.Name || cursor.Scope != scope || len(cursor.Order) != len(order) || len(cursor.Values) != len(order) {
		return nil, ErrQuery
	}
	values := make([]interface{}, len(order))
	for i, term := range order {
		if cursor.Order[i] != term {
			return nil, ErrQuery
		}
		values[i], err = NormalizeValue(table.Column(term.Column), cursor.Values[i])
		if err != nil {
			return nil, err
		}
	}
	return values, nil
}

func encodeSortCursor(table string, last map[string]interface{}, order []Sort, scope string) (string, error) {
	values := make([]interface{}, len(order))
	for i, term := range order {
		var ok bool
		values[i], ok = last[term.Column]
		if !ok {
			return "", ErrQuery
		}
	}
	encoded, err := json.Marshal(sortCursor{Version: 1, Table: table, Scope: scope, Order: order, Values: values})
	if err != nil {
		return "", ErrQuery
	}
	token := base64.RawURLEncoding.EncodeToString(encoded)
	if len(token) > maxSortCursorLength {
		return "", ErrQuery
	}
	return token, nil
}

func sortedPageResult(table string, rows []map[string]interface{}, limit int, projection []string, order []Sort, scope string) (json.RawMessage, error) {
	result := map[string]interface{}{"table": table, "rows": rows}
	if len(rows) > limit {
		token, err := encodeSortCursor(table, rows[limit-1], order, scope)
		if err != nil {
			return nil, err
		}
		result["next_cursor"] = token
		rows = rows[:limit]
		result["rows"] = rows
	}
	// The SQL builder includes sortable columns for cursor generation. Do
	// not return columns omitted from the requested projection.
	visible := map[string]bool{"id": true}
	for _, column := range projection {
		visible[column] = true
	}
	for _, row := range rows {
		for column := range row {
			if !visible[column] {
				delete(row, column)
			}
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 400*1024 {
		return nil, ErrQuery
	}
	return encoded, nil
}
