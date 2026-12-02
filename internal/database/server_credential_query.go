package database

import "sort"

// BuildServerCredentialSelect binds a read statement to the exact column
// footprint compiled by the existing query builder. Include implicit
// primary keys, sort terms and filter-only columns even when they are not
// requested in the projection. The namespace, relation and database name
// must be chosen by the trusted host, never by a plugin or client.
func BuildServerCredentialSelect(namespace Namespace, databaseName string, relation Relation, query Select) (Statement, ServerCredentialGrant, error) {
	footprint := make(map[string]bool)
	statement, err := buildSelect(namespace, relation, query, footprint)
	if err != nil {
		return Statement{}, ServerCredentialGrant{}, err
	}
	columns := make([]string, 0, len(footprint))
	for column := range footprint {
		columns = append(columns, column)
	}
	sort.Strings(columns)
	grant := ServerCredentialGrant{Database: databaseName, Table: relation.Name, Operation: "read", ReadColumns: columns}
	if !validServerCredentialGrant(grant) {
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
	return statement, grant, nil
}
