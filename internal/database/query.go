package database

import (
	"errors"
	"fmt"
	"strings"
)

var ErrQuery = errors.New("invalid database query")

// Relation is trusted catalog metadata, not client input. The broker must
// independently establish the allowed relation, projection and filter columns.
type Relation struct {
	Name          string
	PrimaryKey    string
	ReadColumns   []string
	FilterColumns []string
}

type Predicate struct {
	Column   string
	Operator string
	Value    interface{}
}

type Select struct {
	Columns    []string
	Filters    []Predicate
	After      interface{}
	Descending bool
	Limit      int
}

type Statement struct {
	SQL  string
	Args []interface{}
}

func qualifiedRelation(namespace Namespace, name string) (string, error) {
	schema, err := QuoteIdentifier(namespace.Schema)
	if err != nil {
		return "", err
	}
	table, err := QuoteIdentifier(name)
	if err != nil {
		return "", err
	}
	return schema + "." + table, nil
}

func allowedIdentifier(value string, allowed []string) (string, error) {
	for _, column := range allowed {
		if column == value {
			return QuoteIdentifier(column)
		}
	}
	return "", ErrQuery
}

// BuildSelect builds bounded, primary-key-ordered keyset queries. The caller
// must obtain the namespace from WithinProject and the relation from trusted
// exposure metadata. It must not pass metadata supplied by an untrusted client.
func BuildSelect(namespace Namespace, relation Relation, query Select) (Statement, error) {
	if query.Limit < 1 || query.Limit > 100 || len(query.Columns) == 0 || len(query.Columns) > 128 || len(query.Filters) > 32 {
		return Statement{}, ErrQuery
	}
	table, err := qualifiedRelation(namespace, relation.Name)
	if err != nil {
		return Statement{}, err
	}
	key, err := allowedIdentifier(relation.PrimaryKey, relation.ReadColumns)
	if err != nil {
		return Statement{}, err
	}
	columns := make([]string, 0, len(query.Columns)+1)
	seen := map[string]bool{}
	for _, column := range query.Columns {
		if seen[column] {
			return Statement{}, ErrQuery
		}
		quoted, err := allowedIdentifier(column, relation.ReadColumns)
		if err != nil {
			return Statement{}, err
		}
		columns = append(columns, quoted)
		seen[column] = true
	}
	// Always return the stable key so the response layer can make a cursor.
	if !seen[relation.PrimaryKey] {
		columns = append(columns, key)
	}
	statement := Statement{}
	conditions := make([]string, 0, len(query.Filters)+1)
	for _, predicate := range query.Filters {
		column, err := allowedIdentifier(predicate.Column, relation.FilterColumns)
		if err != nil {
			return Statement{}, err
		}
		switch predicate.Operator {
		case "is_null", "is_not_null":
			if predicate.Value != nil {
				return Statement{}, ErrQuery
			}
			suffix := " IS NULL"
			if predicate.Operator == "is_not_null" {
				suffix = " IS NOT NULL"
			}
			conditions = append(conditions, column+suffix)
		case "eq", "ne", "lt", "lte", "gt", "gte":
			if !validScalar(predicate.Value) {
				return Statement{}, ErrQuery
			}
			operator := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[predicate.Operator]
			conditions = append(conditions, column+" "+operator+" "+statement.bind(predicate.Value))
		default:
			return Statement{}, ErrQuery
		}
	}
	direction := "ASC"
	comparison := ">"
	if query.Descending {
		direction, comparison = "DESC", "<"
	}
	if query.After != nil {
		if !validScalar(query.After) {
			return Statement{}, ErrQuery
		}
		conditions = append(conditions, key+" "+comparison+" "+statement.bind(query.After))
	}
	statement.SQL = "SELECT " + strings.Join(columns, ", ") + " FROM " + table
	if len(conditions) != 0 {
		statement.SQL += " WHERE " + strings.Join(conditions, " AND ")
	}
	statement.SQL += " ORDER BY " + key + " " + direction + " LIMIT " + statement.bind(query.Limit+1)
	return statement, nil
}

func (statement *Statement) bind(value interface{}) string {
	statement.Args = append(statement.Args, value)
	return fmt.Sprintf("$%d", len(statement.Args))
}
