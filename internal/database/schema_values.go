package database

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"
	"unicode/utf8"
)

// CheckDefinition restricts CHECK constraints to one managed column and a
// typed constant. Arbitrary SQL and user-defined functions are not accepted.
type CheckDefinition struct {
	Name     string          `json:"name"`
	Column   string          `json:"column"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
}

// PostgreSQL does not accept bind parameters in DDL defaults. Encode the
// validated value as hex (never interpolate caller text into a SQL literal).
func schemaLiteral(column Column, raw json.RawMessage) (string, error) {
	if len(raw) == 0 || len(raw) > 64*1024 || !utf8.Valid(raw) || !json.Valid(raw) {
		return "", ErrQuery
	}
	var value interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", ErrQuery
	}
	typ := columnTypes[column.Type]
	if typ == "" {
		return "", ErrQuery
	}
	normalized, err := NormalizeValue(column, value)
	if err != nil {
		return "", err
	}
	if normalized == nil {
		return "NULL::" + typ, nil
	}
	var text string
	switch v := normalized.(type) {
	case string:
		text = v
	case int64:
		text = strconv.FormatInt(v, 10)
	case float64:
		text = strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		text = strconv.FormatBool(v)
	case time.Time:
		text = v.UTC().Format(time.RFC3339Nano)
	case []byte:
		return "pg_catalog.decode('" + hex.EncodeToString(v) + "','hex')", nil
	default:
		return "", ErrQuery
	}
	if !utf8.ValidString(text) {
		return "", ErrQuery
	}
	return "pg_catalog.convert_from(pg_catalog.decode('" + hex.EncodeToString([]byte(text)) + "','hex'),'UTF8')::" + typ, nil
}

func checkClause(check CheckDefinition, columns map[string]Column) (string, error) {
	name, err := schemaObjectName(check.Name)
	if err != nil {
		return "", err
	}
	column, err := schemaObjectName(check.Column)
	if err != nil {
		return "", err
	}
	meta := columns[check.Column]
	if meta.Name == "" || check.Column == "id" || meta.Type == "json" || meta.Type == "binary" {
		return "", ErrQuery
	}
	operator := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[check.Operator]
	if operator == "" || ((meta.Type == "boolean" || meta.Type == "uuid") && check.Operator != "eq" && check.Operator != "ne") {
		return "", ErrQuery
	}
	meta.Nullable = false // comparisons against NULL are not meaningful checks
	literal, err := schemaLiteral(meta, check.Value)
	if err != nil {
		return "", err
	}
	return "CONSTRAINT " + name + " CHECK (" + column + " " + operator + " " + literal + ")", nil
}
