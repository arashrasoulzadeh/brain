package database

import "strings"

// IndexDefinition describes a native btree index on managed columns.
type IndexDefinition struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique,omitempty"`
}

type UniqueDefinition struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

// ForeignKeyDefinition is restricted to the same project schema. Referential
// actions default to NO ACTION; mutating actions require nullable/default
// compatibility, non-immutable columns, and acyclic bounded cascade graphs.
type ForeignKeyDefinition struct {
	Name             string   `json:"name"`
	Columns          []string `json:"columns"`
	ReferenceTable   string   `json:"reference_table"`
	ReferenceColumns []string `json:"reference_columns"`
	OnDelete         string   `json:"on_delete,omitempty"`
	OnUpdate         string   `json:"on_update,omitempty"`
}

var referentialActionMap = map[string]string{
	"":            "NO ACTION",
	"no_action":   "NO ACTION",
	"restrict":    "RESTRICT",
	"cascade":     "CASCADE",
	"set_null":    "SET NULL",
	"set_default": "SET DEFAULT",
}

func normalizeReferentialAction(action string) (string, string, error) {
	sqlAction, ok := referentialActionMap[action]
	if !ok {
		return "", "", ErrQuery
	}
	if action == "" {
		action = "no_action"
	}
	return action, sqlAction, nil
}

func isMutatingReferentialAction(action string) bool {
	return action == "cascade" || action == "set_null" || action == "set_default"
}

func foreignKeyClause(namespace Namespace, tableName string, item ForeignKeyDefinition, columns map[string]Column) (string, error) {
	name, err := schemaObjectName(item.Name)
	if err != nil {
		return "", err
	}
	allowed := make(map[string]bool, len(columns))
	for col := range columns {
		allowed[col] = true
	}
	cols, err := schemaObjectColumns(item.Columns, allowed)
	if err != nil {
		return "", err
	}
	if len(item.Columns) != len(item.ReferenceColumns) {
		return "", ErrQuery
	}
	if _, err := schemaObjectName(item.ReferenceTable); err != nil {
		return "", err
	}
	target, err := qualifiedRelation(namespace, item.ReferenceTable)
	if err != nil {
		return "", err
	}
	var referenceAllowed map[string]bool
	if item.ReferenceTable == tableName {
		referenceAllowed = allowed
	}
	references, err := schemaObjectColumns(item.ReferenceColumns, referenceAllowed)
	if err != nil {
		return "", err
	}
	onDelete, deleteSQL, err := normalizeReferentialAction(item.OnDelete)
	if err != nil {
		return "", err
	}
	onUpdate, updateSQL, err := normalizeReferentialAction(item.OnUpdate)
	if err != nil {
		return "", err
	}
	if item.ReferenceTable == tableName && (isMutatingReferentialAction(onDelete) || isMutatingReferentialAction(onUpdate)) {
		return "", ErrQuery
	}
	if onDelete == "set_null" || onUpdate == "set_null" {
		for _, col := range item.Columns {
			meta, ok := columns[col]
			if !ok || col == "id" || !meta.Nullable {
				return "", ErrQuery
			}
		}
	}
	if onDelete == "set_default" || onUpdate == "set_default" {
		for _, col := range item.Columns {
			meta, ok := columns[col]
			if !ok || col == "id" || !meta.HasDefault {
				return "", ErrQuery
			}
		}
	}
	if isMutatingReferentialAction(onUpdate) {
		for _, col := range item.Columns {
			if col == "id" {
				return "", ErrQuery
			}
		}
		for _, ref := range item.ReferenceColumns {
			if ref == "id" {
				return "", ErrQuery
			}
		}
	}
	return "CONSTRAINT " + name + " FOREIGN KEY (" + cols + ") REFERENCES " + target + " (" + references + ") ON DELETE " + deleteSQL + " ON UPDATE " + updateSQL, nil
}

func schemaObjectName(name string) (string, error) {
	if strings.HasPrefix(name, "_brain_") {
		return "", ErrQuery
	}
	return QuoteIdentifier(name)
}

func schemaObjectColumns(columns []string, allowed map[string]bool) (string, error) {
	if len(columns) < 1 || len(columns) > 8 {
		return "", ErrQuery
	}
	seen := map[string]bool{}
	quoted := make([]string, 0, len(columns))
	for _, name := range columns {
		if seen[name] || (allowed != nil && !allowed[name]) {
			return "", ErrQuery
		}
		column, err := schemaObjectName(name)
		if err != nil {
			return "", err
		}
		seen[name] = true
		quoted = append(quoted, column)
	}
	return strings.Join(quoted, ","), nil
}

func schemaObjectPlan(namespace Namespace, definition TableDefinition, table string, allowed map[string]bool, columns map[string]Column) ([]string, []string, error) {
	if len(definition.Indexes)+len(definition.UniqueConstraints)+len(definition.ForeignKeys) > 32 {
		return nil, nil, ErrQuery
	}
	names := map[string]bool{definition.Name: true}
	nameFor := func(name string) (string, error) {
		if names[name] {
			return "", ErrQuery
		}
		quoted, err := schemaObjectName(name)
		if err != nil {
			return "", err
		}
		names[name] = true
		return quoted, nil
	}
	var constraints, indexes []string
	for _, item := range definition.UniqueConstraints {
		name, err := nameFor(item.Name)
		if err != nil {
			return nil, nil, err
		}
		cols, err := schemaObjectColumns(item.Columns, allowed)
		if err != nil {
			return nil, nil, err
		}
		constraints = append(constraints, "CONSTRAINT "+name+" UNIQUE ("+cols+")")
	}
	for _, item := range definition.ForeignKeys {
		if _, err := nameFor(item.Name); err != nil {
			return nil, nil, err
		}
		clause, err := foreignKeyClause(namespace, definition.Name, item, columns)
		if err != nil {
			return nil, nil, err
		}
		constraints = append(constraints, clause)
	}
	for _, item := range definition.Indexes {
		name, err := nameFor(item.Name)
		if err != nil {
			return nil, nil, err
		}
		cols, err := schemaObjectColumns(item.Columns, allowed)
		if err != nil {
			return nil, nil, err
		}
		prefix := "CREATE INDEX "
		if item.Unique {
			prefix = "CREATE UNIQUE INDEX "
		}
		indexes = append(indexes, prefix+name+" ON "+table+" ("+cols+")")
	}
	return constraints, indexes, nil
}
