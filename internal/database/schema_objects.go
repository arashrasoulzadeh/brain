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

// ForeignKeyDefinition is restricted to the same project schema. Cascading
// mutations are deliberately not exposed by this guided schema primitive.
type ForeignKeyDefinition struct {
	Name             string   `json:"name"`
	Columns          []string `json:"columns"`
	ReferenceTable   string   `json:"reference_table"`
	ReferenceColumns []string `json:"reference_columns"`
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

func schemaObjectPlan(namespace Namespace, definition TableDefinition, table string, allowed map[string]bool) ([]string, []string, error) {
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
		columns, err := schemaObjectColumns(item.Columns, allowed)
		if err != nil {
			return nil, nil, err
		}
		constraints = append(constraints, "CONSTRAINT "+name+" UNIQUE ("+columns+")")
	}
	for _, item := range definition.ForeignKeys {
		name, err := nameFor(item.Name)
		if err != nil {
			return nil, nil, err
		}
		columns, err := schemaObjectColumns(item.Columns, allowed)
		if err != nil {
			return nil, nil, err
		}
		if len(item.Columns) != len(item.ReferenceColumns) {
			return nil, nil, ErrQuery
		}
		if _, err := schemaObjectName(item.ReferenceTable); err != nil {
			return nil, nil, err
		}
		target, err := qualifiedRelation(namespace, item.ReferenceTable)
		if err != nil {
			return nil, nil, err
		}
		var referenceAllowed map[string]bool
		if item.ReferenceTable == definition.Name {
			referenceAllowed = allowed
		}
		references, err := schemaObjectColumns(item.ReferenceColumns, referenceAllowed)
		if err != nil {
			return nil, nil, err
		}
		constraints = append(constraints, "CONSTRAINT "+name+" FOREIGN KEY ("+columns+") REFERENCES "+target+" ("+references+") ON DELETE NO ACTION ON UPDATE NO ACTION")
	}
	for _, item := range definition.Indexes {
		name, err := nameFor(item.Name)
		if err != nil {
			return nil, nil, err
		}
		columns, err := schemaObjectColumns(item.Columns, allowed)
		if err != nil {
			return nil, nil, err
		}
		prefix := "CREATE INDEX "
		if item.Unique {
			prefix = "CREATE UNIQUE INDEX "
		}
		indexes = append(indexes, prefix+name+" ON "+table+" ("+columns+")")
	}
	return constraints, indexes, nil
}
