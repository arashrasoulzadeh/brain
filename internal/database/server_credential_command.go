package database

import (
	"strconv"
	"strings"
)

// CompileServerCredentialCommand pairs a decoded, single-record command
// with its exact SQL footprint using the ordinary command normalization path.
// The table must come from trusted, independently authorized catalog metadata
// in the transaction that executes the statement. This function neither
// authenticates credentials nor authorizes rows or executes SQL.
func CompileServerCredentialCommand(ns Namespace, databaseName string, table Table, command Command) (Statement, ServerCredentialGrant, error) {
	if command.digest == "" || command.Table != table.Name {
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
	relation := table.Relation()
	switch command.Kind {
	case "records.get", "records.list":
		query, _, _, err := command.readQuery(table, relation.Relation)
		if err != nil {
			return Statement{}, ServerCredentialGrant{}, err
		}
		return BuildServerCredentialSelect(ns, databaseName, relation.Relation, query)
	case "records.aggregate":
		query, err := command.aggregateQuery(table, relation.Relation)
		if err != nil {
			return Statement{}, ServerCredentialGrant{}, err
		}
		return BuildServerCredentialAggregate(ns, databaseName, relation.Relation, query)
	case "records.insert", "records.update", "records.delete":
		fields, err := command.normalizedFields(table)
		if err != nil {
			return Statement{}, ServerCredentialGrant{}, err
		}
		var id interface{}
		var version int64
		if command.Kind != "records.insert" {
			id = command.ID
			version, err = strconv.ParseInt(command.Version, 10, 64)
			if err != nil {
				return Statement{}, ServerCredentialGrant{}, ErrQuery
			}
		}
		return BuildServerCredentialMutation(ns, databaseName, relation, strings.TrimPrefix(command.Kind, "records."), id, version, fields)
	default:
		return Statement{}, ServerCredentialGrant{}, ErrServerCredential
	}
}
