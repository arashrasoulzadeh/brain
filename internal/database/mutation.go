package database

import (
	"sort"
	"strings"
)

const VersionColumn = "_brain_version"

type WritableRelation struct {
	Relation
	InsertColumns []string
	UpdateColumns []string
}

func mutationTarget(namespace Namespace, relation WritableRelation) (table, key, version string, err error) {
	table, err = qualifiedRelation(namespace, relation.Name)
	if err != nil {
		return
	}
	key, err = allowedIdentifier(relation.PrimaryKey, relation.ReadColumns)
	if err != nil || relation.PrimaryKey == VersionColumn {
		err = ErrQuery
		return
	}
	version, err = allowedIdentifier(VersionColumn, relation.ReadColumns)
	return
}

func BuildInsert(namespace Namespace, relation WritableRelation, fields map[string]interface{}) (Statement, error) {
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	statement := Statement{}
	columns, values, err := bindFields(&statement, fields, relation.InsertColumns, "")
	if err != nil {
		return Statement{}, err
	}
	statement.SQL = "INSERT INTO " + table
	if len(columns) == 0 {
		statement.SQL += " DEFAULT VALUES"
	} else {
		statement.SQL += " (" + strings.Join(columns, ", ") + ") VALUES (" + strings.Join(values, ", ") + ")"
	}
	statement.SQL += " RETURNING " + key + ", " + version
	return statement, nil
}

func BuildUpdate(namespace Namespace, relation WritableRelation, id interface{}, expected int64, fields map[string]interface{}) (Statement, error) {
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	if !validScalar(id) || expected < 1 || len(fields) == 0 {
		return Statement{}, ErrQuery
	}
	statement := Statement{}
	columns, values, err := bindFields(&statement, fields, relation.UpdateColumns, relation.PrimaryKey)
	if err != nil {
		return Statement{}, err
	}
	assignments := make([]string, 0, len(columns)+1)
	for i, column := range columns {
		assignments = append(assignments, column+" = "+values[i])
	}
	assignments = append(assignments, version+" = "+version+" + 1")
	statement.SQL = "UPDATE " + table + " SET " + strings.Join(assignments, ", ") +
		" WHERE " + key + " = " + statement.bind(id) + " AND " + version + " = " + statement.bind(expected) +
		" RETURNING " + key + ", " + version
	return statement, nil
}

func BuildDelete(namespace Namespace, relation WritableRelation, id interface{}, expected int64) (Statement, error) {
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	if !validScalar(id) || expected < 1 {
		return Statement{}, ErrQuery
	}
	statement := Statement{}
	statement.SQL = "DELETE FROM " + table + " WHERE " + key + " = " + statement.bind(id) +
		" AND " + version + " = " + statement.bind(expected) + " RETURNING " + key + ", " + version
	return statement, nil
}

func bindFields(statement *Statement, fields map[string]interface{}, allowed []string, immutable string) ([]string, []string, error) {
	if len(fields) > 128 {
		return nil, nil, ErrQuery
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	columns, values := make([]string, 0, len(names)), make([]string, 0, len(names))
	for _, name := range names {
		value := fields[name]
		if name == VersionColumn || name == immutable || (value != nil && !validScalar(value)) {
			return nil, nil, ErrQuery
		}
		column, err := allowedIdentifier(name, allowed)
		if err != nil {
			return nil, nil, err
		}
		columns = append(columns, column)
		values = append(values, statement.bind(value))
	}
	return columns, values, nil
}

// BuildUpsert inserts a complete insert-ready record or conditionally updates
// the existing primary key. Version zero allows creation only; a positive
// version permits updating that version or creating a missing record. Every
// field must be writable on both paths. The caller must authorize both effects.
func BuildUpsert(namespace Namespace, relation WritableRelation, id string, expected int64, fields map[string]interface{}) (Statement, error) {
	table, key, version, err := mutationTarget(namespace, relation)
	if err != nil {
		return Statement{}, err
	}
	if !validScalar(id) || id == "" || expected < 0 || len(fields) == 0 || len(fields) > 127 {
		return Statement{}, ErrQuery
	}
	statement := Statement{}
	if _, err := allowedIdentifier(relation.PrimaryKey, relation.InsertColumns); err != nil {
		return Statement{}, err
	}
	idParam := statement.bind(id)
	columns, values, err := bindFields(&statement, fields, relation.InsertColumns, relation.PrimaryKey)
	if err != nil {
		return Statement{}, err
	}
	for name := range fields {
		if _, err := allowedIdentifier(name, relation.UpdateColumns); err != nil {
			return Statement{}, err
		}
	}
	assignments := make([]string, 0, len(columns)+1)
	for _, column := range columns {
		assignments = append(assignments, column+" = EXCLUDED."+column)
	}
	assignments = append(assignments, version+" = target."+version+" + 1")
	statement.SQL = "INSERT INTO " + table + " AS target (" + strings.Join(append([]string{key}, columns...), ", ") + ") VALUES (" + strings.Join(append([]string{idParam}, values...), ", ") + ") ON CONFLICT (" + key + ") DO UPDATE SET " + strings.Join(assignments, ", ") + " WHERE target." + version + " = " + statement.bind(expected) + " RETURNING target." + key + ", target." + version
	return statement, nil
}
