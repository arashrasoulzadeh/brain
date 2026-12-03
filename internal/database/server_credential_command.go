package database

import (
	"context"
	"database/sql"
	"encoding/json"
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

// WithinCompiledServerCredentialCommand is a host-only bridge between a
// structured read request and its durable credential fence. The broker
// must separately authorize the exact request at admission and commit.
// Catalog inspection and SQL compilation occur under the same transaction
// and credential lock as work. This does not grant application row access:
// existing PostgreSQL row policies and production feature gates still apply.
// Work must not execute unrelated SQL or disclose the statement to a worker.
func (s *Store) WithinCompiledServerCredentialCommand(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, work func(context.Context, *sql.Tx, Namespace, Statement) error, guard func() error) error {
	if work == nil || guard == nil {
		return ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return ErrServerCredential
	}
	command, err := decodeServerCredentialCommand(kind, payload)
	if err != nil {
		return err
	}
	// Mutations must use the receipt-aware path, even for trusted hosts.
	if command.IsWrite() {
		return ErrServerCredential
	}
	return s.withinCompiledServerCredentialCommand(ctx, binding, command, func(ctx context.Context, tx *sql.Tx, ns Namespace, statement Statement, _ ServerCredentialGrant) error {
		return work(ctx, tx, ns, statement)
	}, guard)
}

func decodeServerCredentialCommand(kind string, payload []byte) (Command, error) {
	command, err := DecodeCommand(kind, payload)
	if err != nil {
		return Command{}, err
	}
	// Unlike the registry's decoder callers, this boundary does not have
	// a prevalidated payload identity. Only the host context selects it.
	var raw map[string]json.RawMessage
	if json.Unmarshal(payload, &raw) != nil {
		return Command{}, ErrQuery
	}
	for _, field := range []string{"projectId", "project_id"} {
		if _, exists := raw[field]; exists {
			return Command{}, ErrScopeRequired
		}
	}
	switch kind {
	case "records.get", "records.list", "records.aggregate", "records.insert", "records.update", "records.delete":
	default:
		return Command{}, ErrServerCredential
	}
	return command, nil
}

// Check the operation and table before inspecting any schema metadata.
// The complete compiled footprint is still checked under the durable fence.
func credentialAllowsCommand(encoded []byte, command Command) bool {
	operation := "read"
	if command.IsWrite() {
		operation = strings.TrimPrefix(command.Kind, "records.")
	}
	for _, grant := range decodeStoredServerCredentialScope(encoded) {
		if grant.Database == "database" && grant.Table == command.Table && grant.Operation == operation {
			return true
		}
	}
	return false
}

func (s *Store) withinCompiledServerCredentialCommand(ctx context.Context, binding ServerCredentialBinding, command Command, work func(context.Context, *sql.Tx, Namespace, Statement, ServerCredentialGrant) error, guard func() error) error {
	var statement Statement
	var footprint ServerCredentialGrant
	return s.withinPreparedServerCredentialScope(ctx, binding, func(ctx context.Context, tx *sql.Tx, ns Namespace, encoded []byte) ([]ServerCredentialGrant, error) {
		if !credentialAllowsCommand(encoded, command) {
			return nil, ErrServerCredential
		}
		table, err := Inspect(ctx, tx, ns, command.Table)
		if err != nil {
			return nil, err
		}
		compiled, grant, err := CompileServerCredentialCommand(ns, "database", table, command)
		if err != nil {
			return nil, err
		}
		statement = compiled
		footprint = grant
		return []ServerCredentialGrant{grant}, nil
	}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		return work(ctx, tx, ns, statement, footprint)
	}, guard)
}
