package database

import "sort"

// BuildServerCredentialMutation pairs a single managed-record mutation with
// its complete credential footprint. Primary keys and versions are read for
// optimistic concurrency and receipts; the version increment is host-owned,
// not a grant to write internal columns. Upsert and batches require separate
// multi-effect authorization and are deliberately not supported here.
func BuildServerCredentialMutation(namespace Namespace, databaseName string, relation WritableRelation, operation string, id interface{}, expected int64, fields map[string]interface{}) (Statement, ServerCredentialGrant, error) {
	if relation.PrimaryKey != "id" || len(fields) > 128 {
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
	grant := ServerCredentialGrant{Database: databaseName, Table: relation.Name, Operation: operation, ReadColumns: []string{VersionColumn, relation.PrimaryKey}}
	for column := range fields {
		grant.WriteColumns = append(grant.WriteColumns, column)
	}
	sort.Strings(grant.WriteColumns)
	if operation == "delete" && len(fields) != 0 {
		return Statement{}, ServerCredentialGrant{}, ErrQuery
	}
	if !validServerCredentialGrant(grant) {
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
	var statement Statement
	var err error
	switch operation {
	case "insert":
		if id != nil || expected != 0 {
			return Statement{}, ServerCredentialGrant{}, ErrQuery
		}
		statement, err = BuildInsert(namespace, relation, fields)
	case "update":
		statement, err = BuildUpdate(namespace, relation, id, expected, fields)
	case "delete":
		statement, err = BuildDelete(namespace, relation, id, expected)
	default:
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
	if err != nil {
		return Statement{}, ServerCredentialGrant{}, err
	}
	return statement, grant, nil
}
