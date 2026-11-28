package database

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type Metric struct {
	Function string `json:"function"`
	Column   string `json:"column,omitempty"`
}

type Aggregate struct {
	Metrics []Metric
	Filters []Predicate
	MaxRows int
}

// BuildAggregate compiles bounded exact aggregates. The inner limit detects
// overflow without counting or aggregating unbounded input. No partial values
// are returned when the number of matching rows exceeds MaxRows.
func BuildAggregate(namespace Namespace, relation Relation, query Aggregate) (Statement, error) {
	if query.MaxRows < 1 || query.MaxRows > 1000000 || len(query.Metrics) == 0 || len(query.Metrics) > 8 {
		return Statement{}, ErrQuery
	}
	if err := validateFilterTree(query.Filters); err != nil {
		return Statement{}, err
	}
	table, err := qualifiedRelation(namespace, relation.Name)
	if err != nil {
		return Statement{}, err
	}
	metrics := []string{`pg_catalog.count(*) AS "_brain_count"`}
	columns := make([]string, 0, len(query.Metrics))
	seen := map[string]bool{}
	for i, metric := range query.Metrics {
		switch metric.Function {
		case "count", "sum", "avg", "min", "max":
		default:
			return Statement{}, ErrQuery
		}
		operand := "*"
		if metric.Column != "" {
			operand, err = allowedIdentifier(metric.Column, relation.ReadColumns)
			if err != nil {
				return Statement{}, err
			}
			if !seen[metric.Column] {
				columns = append(columns, operand)
				seen[metric.Column] = true
			}
		} else if metric.Function != "count" {
			return Statement{}, ErrQuery
		}
		metrics = append(metrics, fmt.Sprintf(`pg_catalog.%s(%s) AS "m_%d"`, metric.Function, operand, i))
	}
	if len(columns) == 0 {
		columns = append(columns, "1")
	}
	statement := Statement{}
	conditions, err := compileFilters(&statement, relation, query.Filters)
	if err != nil {
		return Statement{}, err
	}
	input := "SELECT " + strings.Join(columns, ", ") + " FROM " + table
	if len(conditions) != 0 {
		input += " WHERE " + strings.Join(conditions, " AND ")
	}
	input += " LIMIT " + statement.bind(query.MaxRows+1)
	statement.SQL = "SELECT " + strings.Join(metrics, ", ") + " FROM (" + input + ") AS bounded"
	return statement, nil
}

func validateMetrics(table Table, metrics []Metric) error {
	for _, metric := range metrics {
		if metric.Function == "count" && metric.Column == "" {
			continue
		}
		column := table.Column(metric.Column)
		if !column.Readable {
			return ErrQuery
		}
		switch metric.Function {
		case "count":
		case "sum", "avg":
			switch column.Type {
			case "integer", "bigint", "decimal", "float":
			default:
				return ErrQuery
			}
		case "min", "max":
			switch column.Type {
			case "integer", "bigint", "decimal", "float", "date", "timestamp", "string":
			default:
				return ErrQuery
			}
		default:
			return ErrQuery
		}
	}
	return nil
}

func aggregateResult(table string, query Aggregate, rows []map[string]interface{}) (json.RawMessage, error) {
	if len(rows) != 1 {
		return nil, ErrQuery
	}
	count, ok := rows[0]["_brain_count"].(string)
	if !ok {
		return nil, ErrQuery
	}
	matched, err := strconv.ParseInt(count, 10, 64)
	if err != nil || matched < 0 {
		return nil, ErrQuery
	}
	if matched > int64(query.MaxRows) {
		return json.Marshal(map[string]interface{}{
			"table": table, "limit_exceeded": true, "max_rows": query.MaxRows,
		})
	}
	metrics := make([]map[string]interface{}, 0, len(query.Metrics))
	for i, metric := range query.Metrics {
		value, ok := rows[0][fmt.Sprintf("m_%d", i)]
		if !ok {
			return nil, ErrQuery
		}
		metrics = append(metrics, map[string]interface{}{
			"function": metric.Function, "column": metric.Column, "value": value,
		})
	}
	return json.Marshal(map[string]interface{}{
		"table": table, "matched": count, "metrics": metrics, "limit_exceeded": false,
	})
}
