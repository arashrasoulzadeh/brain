package database

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// CheckCondition compares one managed column against either a typed constant
// or a second managed column of the exact same type.
type CheckCondition struct {
	Column      string          `json:"column"`
	Operator    string          `json:"operator"`
	Value       json.RawMessage `json:"value,omitempty"`
	RightColumn string          `json:"right_column,omitempty"`
}

// CheckDefinition restricts CHECK constraints to bounded column-constant,
// column-column, or composite AND/OR comparisons. Arbitrary SQL and
// user-defined functions are not accepted.
type CheckDefinition struct {
	Name        string           `json:"name"`
	Column      string           `json:"column,omitempty"`
	Operator    string           `json:"operator,omitempty"`
	Value       json.RawMessage  `json:"value,omitempty"`
	RightColumn string           `json:"right_column,omitempty"`
	Combinator  string           `json:"combinator,omitempty"`
	Conditions  []CheckCondition `json:"conditions,omitempty"`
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

func checkConditionClause(cond CheckCondition, columns map[string]Column) (string, error) {
	column, err := schemaObjectName(cond.Column)
	if err != nil {
		return "", err
	}
	meta := columns[cond.Column]
	if meta.Name == "" || cond.Column == "id" || meta.Type == "json" || meta.Type == "binary" {
		return "", ErrQuery
	}
	operator := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[cond.Operator]
	if operator == "" || ((meta.Type == "boolean" || meta.Type == "uuid") && cond.Operator != "eq" && cond.Operator != "ne") {
		return "", ErrQuery
	}
	if cond.RightColumn != "" {
		if len(cond.Value) != 0 || cond.RightColumn == cond.Column || cond.RightColumn == "id" {
			return "", ErrQuery
		}
		rightColumn, err := schemaObjectName(cond.RightColumn)
		if err != nil {
			return "", err
		}
		rightMeta := columns[cond.RightColumn]
		if rightMeta.Name == "" || rightMeta.Type != meta.Type {
			return "", ErrQuery
		}
		return column + " " + operator + " " + rightColumn, nil
	}
	meta.Nullable = false // comparisons against NULL are not meaningful checks
	literal, err := schemaLiteral(meta, cond.Value)
	if err != nil {
		return "", err
	}
	return column + " " + operator + " " + literal, nil
}

func checkClause(check CheckDefinition, columns map[string]Column) (string, error) {
	name, err := schemaObjectName(check.Name)
	if err != nil {
		return "", err
	}
	if len(check.Conditions) > 0 || check.Combinator != "" {
		if check.Column != "" || check.Operator != "" || len(check.Value) != 0 || check.RightColumn != "" {
			return "", ErrQuery
		}
		if len(check.Conditions) < 2 || len(check.Conditions) > 8 {
			return "", ErrQuery
		}
		joiner := ""
		switch check.Combinator {
		case "and":
			joiner = " AND "
		case "or":
			joiner = " OR "
		default:
			return "", ErrQuery
		}
		parts := make([]string, 0, len(check.Conditions))
		for _, cond := range check.Conditions {
			clause, err := checkConditionClause(cond, columns)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+clause+")")
		}
		return "CONSTRAINT " + name + " CHECK (" + strings.Join(parts, joiner) + ")", nil
	}
	clause, err := checkConditionClause(CheckCondition{
		Column:      check.Column,
		Operator:    check.Operator,
		Value:       check.Value,
		RightColumn: check.RightColumn,
	}, columns)
	if err != nil {
		return "", err
	}
	return "CONSTRAINT " + name + " CHECK (" + clause + ")", nil
}
