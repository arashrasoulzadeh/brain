package database

import (
	"fmt"
	"sort"
	"strings"
)

const MaxBulkRows = 100

// BulkRow contains normalized SQL parameters. The command boundary converts
// wire types and generates missing insert IDs before calling these builders.
type BulkRow struct {
	ID      string
	Version int64
	Fields  map[string]interface{}
}

func validateBulkRows(rows []BulkRow) error {
	if len(rows) == 0 || len(rows) > MaxBulkRows {
		return ErrQuery
	}
	seen := map[string]bool{}
	for _, row := range rows {
		id := strings.ToLower(row.ID)
		if id == "" || !validScalar(id) || seen[id] || len(row.Fields) > 128 {
			return ErrQuery
		}
		seen[id] = true
	}
	return nil
}

func BuildBulkInsert(namespace Namespace, relation WritableRelation, rows []BulkRow) (Statement, error) {
	if err := validateBulkRows(rows); err != nil {
		return Statement{}, err
	}
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	fieldSet := map[string]bool{}
	for _, row := range rows {
		id, ok := row.Fields[relation.PrimaryKey].(string)
		if row.Version != 0 || !ok || id != row.ID {
			return Statement{}, ErrQuery
		}
		for name, value := range row.Fields {
			if name == VersionColumn || (value != nil && !validScalar(value)) {
				return Statement{}, ErrQuery
			}
			if _, err := allowedIdentifier(name, relation.InsertColumns); err != nil {
				return Statement{}, err
			}
			fieldSet[name] = true
		}
	}
	names := make([]string, 0, len(fieldSet))
	for name := range fieldSet {
		names = append(names, name)
	}
	sort.Strings(names)
	columns := make([]string, 0, len(names))
	for _, name := range names {
		column, _ := QuoteIdentifier(name) // Validated against the catalog above.
		columns = append(columns, column)
	}
	statement := Statement{}
	tuples := make([]string, 0, len(rows))
	for _, row := range rows {
		parameters := make([]string, 0, len(names))
		for _, name := range names {
			if value, ok := row.Fields[name]; ok {
				parameters = append(parameters, statement.bind(value))
			} else {
				parameters = append(parameters, "DEFAULT")
			}
		}
		tuples = append(tuples, "("+strings.Join(parameters, ", ")+")")
	}
	statement.SQL = "INSERT INTO " + table + " (" + strings.Join(columns, ", ") + ") VALUES " + strings.Join(tuples, ", ") + " RETURNING " + key + ", " + version
	return statement, nil
}

// BuildBulkUpdate groups equal field sets so updates never need read access to
// a write-only column. Each group uses one native UPDATE FROM VALUES statement.
// The caller must execute every statement within a single transaction.
func BuildBulkUpdate(namespace Namespace, table Table, rows []BulkRow) ([]Statement, error) {
	if err := validateBulkRows(rows); err != nil {
		return nil, err
	}
	relation := table.Relation()
	target, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return nil, err
	}
	groups := map[string][]BulkRow{}
	shapes := map[string][]string{}
	for _, row := range rows {
		if row.Version < 1 || len(row.Fields) == 0 {
			return nil, ErrQuery
		}
		names := make([]string, 0, len(row.Fields))
		for name, value := range row.Fields {
			if name == relation.PrimaryKey || name == VersionColumn || (value != nil && !validScalar(value)) {
				return nil, ErrQuery
			}
			if _, err := allowedIdentifier(name, relation.UpdateColumns); err != nil {
				return nil, err
			}
			if columnTypes[table.Column(name).Type] == "" {
				return nil, ErrQuery
			}
			names = append(names, name)
		}
		sort.Strings(names)
		shape := strings.Join(names, "\x00")
		groups[shape] = append(groups[shape], row)
		shapes[shape] = names
	}
	keys := make([]string, 0, len(groups))
	for shape := range groups {
		keys = append(keys, shape)
	}
	sort.Strings(keys)
	statements := make([]Statement, 0, len(keys))
	for _, shape := range keys {
		names := shapes[shape]
		statement := Statement{}
		assignments := make([]string, 0, len(names)+1)
		aliases := []string{`"id"`, `"expected"`}
		for i, name := range names {
			column, _ := QuoteIdentifier(name)
			alias := fmt.Sprintf(`"v_%d"`, i)
			aliases = append(aliases, alias)
			assignments = append(assignments, column+" = input."+alias)
		}
		assignments = append(assignments, version+" = target."+version+" + 1")
		tuples := make([]string, 0, len(groups[shape]))
		for _, row := range groups[shape] {
			parameters := []string{statement.bind(row.ID) + "::UUID", statement.bind(row.Version) + "::BIGINT"}
			for _, name := range names {
				parameters = append(parameters, statement.bind(row.Fields[name])+"::"+columnTypes[table.Column(name).Type])
			}
			tuples = append(tuples, "("+strings.Join(parameters, ", ")+")")
		}
		statement.SQL = "UPDATE " + target + " AS target SET " + strings.Join(assignments, ", ") +
			" FROM (VALUES " + strings.Join(tuples, ", ") + ") AS input(" + strings.Join(aliases, ", ") + ")" +
			" WHERE target." + key + ` = input."id" AND target.` + version + ` = input."expected"` +
			" RETURNING target." + key + ", target." + version
		statements = append(statements, statement)
	}
	return statements, nil
}

func BuildBulkDelete(namespace Namespace, relation WritableRelation, rows []BulkRow) (Statement, error) {
	if err := validateBulkRows(rows); err != nil {
		return Statement{}, err
	}
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	statement := Statement{}
	tuples := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Version < 1 || len(row.Fields) != 0 {
			return Statement{}, ErrQuery
		}
		tuples = append(tuples, "("+statement.bind(row.ID)+"::UUID, "+statement.bind(row.Version)+"::BIGINT)")
	}
	statement.SQL = "DELETE FROM " + table + " AS target USING (VALUES " + strings.Join(tuples, ", ") +
		`) AS input("id", "expected") WHERE target.` + key + ` = input."id" AND target.` + version + ` = input."expected"` +
		" RETURNING target." + key + ", target." + version
	return statement, nil
}
