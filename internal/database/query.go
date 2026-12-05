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
	SortColumns   []string
}

type Predicate struct {
	Column   string
	Operator string
	Value    interface{}
	And      []Predicate `json:"and,omitempty"`
	Or       []Predicate `json:"or,omitempty"`
}

type Select struct {
	Columns    []string
	Filters    []Predicate
	After      interface{}
	Descending bool
	Limit      int
	OrderBy    []Sort
	SortAfter  []interface{}
	related    *relatedSelect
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
	return buildSelect(namespace, relation, query, nil)
}

func buildSelect(namespace Namespace, relation Relation, query Select, footprint map[string]bool) (Statement, error) {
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
		seen[relation.PrimaryKey] = true
	}
	statement := Statement{}
	if err := validateFilterTree(query.Filters); err != nil {
		return Statement{}, err
	}
	conditions, err := compileFiltersWithFootprint(&statement, relation, query.Filters, footprint)
	if err != nil {
		return Statement{}, err
	}
	if query.related != nil {
		if footprint != nil {
			return Statement{}, ErrQuery
		}
		condition, err := query.related.condition(namespace, relation, &statement)
		if err != nil {
			return Statement{}, err
		}
		conditions = append(conditions, condition)
	}
	var orderSQL string
	if len(query.OrderBy) != 0 {
		if query.Descending || query.After != nil {
			return Statement{}, ErrQuery
		}
		order, err := resolveOrder(relation, query.OrderBy)
		if err != nil {
			return Statement{}, err
		}
		for _, term := range order {
			if !seen[term.Column] {
				column, err := allowedIdentifier(term.Column, relation.ReadColumns)
				if err != nil {
					return Statement{}, err
				}
				columns = append(columns, column)
				seen[term.Column] = true
			}
		}
		var cursorCondition string
		orderSQL, cursorCondition, err = compileOrder(&statement, relation, order, query.SortAfter)
		if err != nil {
			return Statement{}, err
		}
		if cursorCondition != "" {
			conditions = append(conditions, cursorCondition)
		}
	} else {
		if query.SortAfter != nil {
			return Statement{}, ErrQuery
		}
		direction, comparison := "ASC", ">"
		if query.Descending {
			direction, comparison = "DESC", "<"
		}
		orderSQL = key + " " + direction
		if query.After != nil {
			if !validScalar(query.After) {
				return Statement{}, ErrQuery
			}
			conditions = append(conditions, key+" "+comparison+" "+statement.bind(query.After))
		}
	}
	// Bound the final projection, including implicit cursor columns.
	if len(columns) > 128 {
		return Statement{}, ErrQuery
	}
	statement.SQL = "SELECT " + strings.Join(columns, ", ") + " FROM " + table
	if len(conditions) != 0 {
		statement.SQL += " WHERE " + strings.Join(conditions, " AND ")
	}
	statement.SQL += " ORDER BY " + orderSQL + " LIMIT " + statement.bind(query.Limit+1)
	if footprint != nil {
		for column := range seen {
			footprint[column] = true
		}
	}
	return statement, nil
}

func (statement *Statement) bind(value interface{}) string {
	statement.Args = append(statement.Args, value)
	return fmt.Sprintf("$%d", len(statement.Args))
}

// filterOperands bounds SQL parameter counts and rejects ambiguous empty collections.
func filterOperands(predicate Predicate) ([]interface{}, error) {
	values, ok := predicate.Value.([]interface{})
	if !ok || len(values) == 0 || len(values) > 100 || (predicate.Operator == "between" && len(values) != 2) {
		return nil, ErrQuery
	}
	return values, nil
}

// group returns the children and SQL connective for a validated filter group.
func (predicate Predicate) group() ([]Predicate, string) {
	if predicate.And != nil {
		return predicate.And, " AND "
	}
	return predicate.Or, " OR "
}

// validateFilterTree bounds the total number of nodes (including groups) and
// nesting depth before either catalog normalization or SQL compilation.
func validateFilterTree(filters []Predicate) error {
	remaining := 32
	var visit func([]Predicate, int) error
	visit = func(nodes []Predicate, depth int) error {
		if depth > 5 || len(nodes) > remaining {
			return ErrQuery
		}
		for _, predicate := range nodes {
			if remaining == 0 {
				return ErrQuery
			}
			remaining--
			if predicate.And == nil && predicate.Or == nil {
				if predicate.Column == "" || predicate.Operator == "" {
					return ErrQuery
				}
				continue
			}
			if (predicate.And != nil && predicate.Or != nil) || predicate.Column != "" || predicate.Operator != "" || predicate.Value != nil {
				return ErrQuery
			}
			children, _ := predicate.group()
			if len(children) == 0 {
				return ErrQuery
			}
			if err := visit(children, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(filters, 1)
}

func compileFilters(statement *Statement, relation Relation, filters []Predicate) ([]string, error) {
	return compileFiltersWithFootprint(statement, relation, filters, nil)
}

func compileFiltersWithFootprint(statement *Statement, relation Relation, filters []Predicate, footprint map[string]bool) ([]string, error) {
	conditions := make([]string, 0, len(filters))
	for _, predicate := range filters {
		if children, separator := predicate.group(); children != nil {
			nested, err := compileFiltersWithFootprint(statement, relation, children, footprint)
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, "("+strings.Join(nested, separator)+")")
			continue
		}
		column, err := allowedIdentifier(predicate.Column, relation.FilterColumns)
		if err != nil {
			return nil, err
		}
		if footprint != nil {
			footprint[predicate.Column] = true
		}
		switch predicate.Operator {
		case "is_null", "is_not_null":
			if predicate.Value != nil {
				return nil, ErrQuery
			}
			suffix := " IS NULL"
			if predicate.Operator == "is_not_null" {
				suffix = " IS NOT NULL"
			}
			conditions = append(conditions, column+suffix)
		case "eq", "ne", "lt", "lte", "gt", "gte":
			if !validScalar(predicate.Value) {
				return nil, ErrQuery
			}
			operator := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[predicate.Operator]
			conditions = append(conditions, column+" "+operator+" "+statement.bind(predicate.Value))
		case "in", "not_in", "between":
			values, err := filterOperands(predicate)
			if err != nil {
				return nil, err
			}
			parameters := make([]string, 0, len(values))
			for _, value := range values {
				if !validScalar(value) {
					return nil, ErrQuery
				}
				parameters = append(parameters, statement.bind(value))
			}
			switch predicate.Operator {
			case "between":
				conditions = append(conditions, column+" BETWEEN "+parameters[0]+" AND "+parameters[1])
			case "in", "not_in":
				operator := " IN "
				if predicate.Operator == "not_in" {
					operator = " NOT IN "
				}
				conditions = append(conditions, column+operator+"("+strings.Join(parameters, ", ")+")")
			}
		case "contains", "starts_with", "ends_with":
			value, ok := predicate.Value.(string)
			if !ok || !validScalar(value) {
				return nil, ErrQuery
			}
			parameter := statement.bind(value)
			switch predicate.Operator {
			case "contains":
				conditions = append(conditions, "pg_catalog.strpos("+column+", "+parameter+") > 0")
			case "starts_with":
				conditions = append(conditions, "pg_catalog.starts_with("+column+", "+parameter+")")
			case "ends_with":
				conditions = append(conditions, "pg_catalog.right("+column+", pg_catalog.length("+parameter+")) = "+parameter)
			}
		default:
			return nil, ErrQuery
		}
	}
	return conditions, nil
}
