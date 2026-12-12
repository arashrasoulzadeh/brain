package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// CompileServerCredentialCommand pairs a decoded, single-record command
// with its exact SQL footprint using the ordinary command normalization path.
// The table must come from trusted, independently authorized catalog metadata
// in the transaction that executes the statement. This function neither
// authenticates credentials nor authorizes rows or executes SQL.
func CompileServerCredentialCommand(ns Namespace, databaseName string, table Table, command Command) (Statement, ServerCredentialGrant, error) {
	// Relationship traversal requires a multi-table authorization footprint,
	// which this single-table compiler does not provide.
	if command.digest == "" || command.Table != table.Name || len(command.Include) != 0 {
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
	return s.withinCompiledServerCredentialCommand(ctx, binding, command, func(ctx context.Context, tx *sql.Tx, ns Namespace, statement Statement, _ ServerCredentialGrant, _ Table) error {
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
	// Reject unsupported traversal before inspecting catalog or storage.
	if len(command.Include) != 0 {
		return Command{}, ErrServerCredential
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
func credentialAllowsOperation(encoded []byte, table, operation string) bool {
	for _, grant := range decodeStoredServerCredentialScope(encoded) {
		if grant.Database == "database" && grant.Table == table && grant.Operation == operation {
			return true
		}
	}
	return false
}

func credentialAllowsCommand(encoded []byte, command Command) bool {
	operation := "read"
	if command.IsWrite() {
		operation = strings.TrimPrefix(command.Kind, "records.")
	}
	return credentialAllowsOperation(encoded, command.Table, operation)
}

func (s *Store) withinCompiledServerCredentialCommand(ctx context.Context, binding ServerCredentialBinding, command Command, work func(context.Context, *sql.Tx, Namespace, Statement, ServerCredentialGrant, Table) error, guard func() error) error {
	var statement Statement
	var footprint ServerCredentialGrant
	var catalog Table
	var cascades []Authorization
	return s.withinPreparedServerCredentialScope(ctx, binding, func(ctx context.Context, tx *sql.Tx, ns Namespace, encoded []byte) ([]ServerCredentialGrant, error) {
		if !credentialAllowsCommand(encoded, command) {
			return nil, ErrServerCredential
		}
		table, err := Inspect(ctx, tx, ns, command.Table)
		if err != nil {
			return nil, err
		}
		if command.IsWrite() {
			cascades, err = CommandCascadeAuthorizations(ctx, tx, ns, command)
			if err != nil {
				return nil, err
			}
			for _, cascade := range cascades {
				childOp := strings.TrimPrefix(cascade.Kind, "records.")
				if !credentialAllowsOperation(encoded, cascade.Table, childOp) {
					return nil, ErrServerCredential
				}
			}
		}
		compiled, grant, err := CompileServerCredentialCommand(ns, "database", table, command)
		if err != nil {
			return nil, err
		}
		statement = compiled
		footprint = grant
		catalog = table
		return []ServerCredentialGrant{grant}, nil
	}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		policy, err := storedReadExposure(ctx, tx, ns, catalog)
		if err != nil {
			return err
		}
		for _, cascade := range cascades {
			childTable, err := Inspect(ctx, tx, ns, cascade.Table)
			if err != nil {
				return err
			}
			childPolicy, err := storedReadExposure(ctx, tx, ns, childTable)
			if err != nil {
				return err
			}
			childOp := strings.TrimPrefix(cascade.Kind, "records.")
			if childPolicy.Mode != "private" || !slices.Contains(childPolicy.ServerWrites, childOp) {
				return ErrServerCredential
			}
		}
		operation := ""
		published := policy.Mode == "private" && policy.ServerReads
		if command.IsWrite() {
			operation = footprint.Operation
			published = policy.Mode == "private" && slices.Contains(policy.ServerWrites, operation)
		}
		if published {
			if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.server_read_table',$1,true),
pg_catalog.set_config('brain.server_read_id',$2,true),
pg_catalog.set_config('brain.server_read_generation',$3,true),
pg_catalog.set_config('brain.server_write_operation',$4,true)`, command.Table, binding.ID, strconv.FormatInt(binding.Generation, 10), operation); err != nil {
				return ErrUnavailable
			}
		}
		return work(ctx, tx, ns, statement, footprint, catalog)
	}, guard)
}

// ReadCompiledServerCredentialCommand runs only the host-compiled read and
// returns the ordinary bounded command result after commit authorization.
// The caller must be trusted host code with an independent broker guard.
// This does not grant access to rows hidden by PostgreSQL policy.
func (s *Store) ReadCompiledServerCredentialCommand(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, guard func() error) (json.RawMessage, error) {
	if guard == nil {
		return nil, ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return nil, ErrServerCredential
	}
	command, err := decodeServerCredentialCommand(kind, payload)
	if err != nil {
		return nil, err
	}
	if command.IsWrite() {
		return nil, ErrServerCredential
	}
	var result json.RawMessage
	err = s.withinCompiledServerCredentialCommand(ctx, binding, command, func(ctx context.Context, tx *sql.Tx, _ Namespace, statement Statement, _ ServerCredentialGrant, table Table) error {
		relation := table.Relation().Relation
		if kind == "records.aggregate" {
			query, err := command.aggregateQuery(table, relation)
			if err != nil {
				return err
			}
			rows, err := ExecuteRows(ctx, tx, statement, 1)
			if err != nil {
				return err
			}
			result, err = aggregateResult(command.Table, query, rows)
			return err
		}
		query, order, scope, err := command.readQuery(table, relation)
		if err != nil {
			return err
		}
		result, err = command.executeCompiledRead(ctx, tx, statement, query, order, scope)
		return err
	}, guard)
	if err != nil {
		return nil, err
	}
	return result, nil
}
