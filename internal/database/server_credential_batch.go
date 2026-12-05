package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

func decodeServerCredentialBatchCommand(kind string, payload []byte) (Command, error) {
	switch kind {
	case "records.upsert", "records.bulk_insert", "records.bulk_update", "records.bulk_delete", "records.transaction":
	default:
		return Command{}, ErrServerCredential
	}
	command, err := DecodeCommand(kind, payload)
	if err != nil {
		return Command{}, err
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(payload, &raw) != nil {
		return Command{}, ErrQuery
	}
	for _, field := range []string{"projectId", "project_id"} {
		if _, exists := raw[field]; exists {
			return Command{}, ErrScopeRequired
		}
	}
	return command, nil
}

type compiledBatchStep struct {
	command    Command
	table      Table
	operation  string // "read", "insert", "update", "delete", or "upsert"
	statements []Statement
	grants     []ServerCredentialGrant
	readQuery  Select
	readOrder  []Sort
	readScope  string
}

func compileServerCredentialBatchStep(ns Namespace, table Table, cmd Command) (compiledBatchStep, error) {
	step := compiledBatchStep{command: cmd, table: table}
	rel := table.Relation()
	switch cmd.Kind {
	case "records.get", "records.list":
		query, order, scope, err := cmd.readQuery(table, rel.Relation)
		if err != nil {
			return compiledBatchStep{}, err
		}
		stmt, grant, err := BuildServerCredentialSelect(ns, "database", rel.Relation, query)
		if err != nil {
			return compiledBatchStep{}, err
		}
		step.operation = "read"
		step.statements = []Statement{stmt}
		step.grants = []ServerCredentialGrant{grant}
		step.readQuery, step.readOrder, step.readScope = query, order, scope
		return step, nil
	case "records.insert", "records.update", "records.delete":
		stmt, grant, err := CompileServerCredentialCommand(ns, "database", table, cmd)
		if err != nil {
			return compiledBatchStep{}, err
		}
		step.operation = grant.Operation
		step.statements = []Statement{stmt}
		step.grants = []ServerCredentialGrant{grant}
		return step, nil
	case "records.upsert":
		fields, err := cmd.normalizedFields(table)
		if err != nil {
			return compiledBatchStep{}, err
		}
		version, err := strconv.ParseInt(cmd.Version, 10, 64)
		if err != nil {
			return compiledBatchStep{}, ErrQuery
		}
		if _, err := allowedIdentifier(rel.PrimaryKey, rel.InsertColumns); err != nil {
			return compiledBatchStep{}, err
		}
		if !validScalar(cmd.ID) || cmd.ID == "" || version < 0 {
			return compiledBatchStep{}, ErrQuery
		}
		var updStmt Statement
		if version > 0 {
			updStmt, err = BuildUpdate(ns, rel, cmd.ID, version, fields)
			if err != nil {
				return compiledBatchStep{}, err
			}
		}
		insFields := make(map[string]interface{}, len(fields)+1)
		for k, v := range fields {
			insFields[k] = v
		}
		insFields[rel.PrimaryKey] = cmd.ID
		insStmt, err := BuildInsert(ns, rel, insFields)
		if err != nil {
			return compiledBatchStep{}, err
		}
		tblSQL, keySQL, _, err := mutationTarget(ns, rel)
		if err != nil {
			return compiledBatchStep{}, err
		}
		existsStmt := Statement{SQL: "SELECT " + keySQL + " FROM " + tblSQL + " WHERE " + keySQL + " = $1", Args: []interface{}{cmd.ID}}
		writeCols := make([]string, 0, len(fields))
		for k := range fields {
			writeCols = append(writeCols, k)
		}
		slices.Sort(writeCols)
		step.operation = "upsert"
		step.statements = []Statement{updStmt, existsStmt, insStmt}
		step.grants = []ServerCredentialGrant{
			{Database: "database", Table: table.Name, Operation: "insert", ReadColumns: []string{VersionColumn, rel.PrimaryKey}, WriteColumns: writeCols},
			{Database: "database", Table: table.Name, Operation: "update", ReadColumns: []string{VersionColumn, rel.PrimaryKey}, WriteColumns: writeCols},
		}
		return step, nil
	case "records.bulk_insert", "records.bulk_update", "records.bulk_delete":
		op := strings.TrimPrefix(cmd.Kind, "records.bulk_")
		step.operation = op
		for _, row := range cmd.Rows {
			var sub Command
			switch cmd.Kind {
			case "records.bulk_insert":
				sub = Command{Kind: "records.insert", Table: table.Name, Fields: row.Fields, digest: cmd.digest}
			case "records.bulk_update":
				sub = Command{Kind: "records.update", Table: table.Name, ID: row.ID, Version: row.Version, Fields: row.Fields, digest: cmd.digest}
			case "records.bulk_delete":
				sub = Command{Kind: "records.delete", Table: table.Name, ID: row.ID, Version: row.Version, digest: cmd.digest}
			}
			stmt, grant, err := CompileServerCredentialCommand(ns, "database", table, sub)
			if err != nil {
				return compiledBatchStep{}, err
			}
			step.statements = append(step.statements, stmt)
			step.grants = append(step.grants, grant)
		}
		return step, nil
	default:
		return compiledBatchStep{}, ErrServerCredential
	}
}

// WriteCompiledServerCredentialBatchCommand executes server-credential upsert,
// bulk write, or multi-step transaction commands atomically under one durable
// credential fence and idempotency receipt. Every touched table must pass
// credential scope, private server exposure, and cascade checks.
func (s *Store) WriteCompiledServerCredentialBatchCommand(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, guard func() error) (json.RawMessage, error) {
	if guard == nil {
		return nil, ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return nil, ErrServerCredential
	}
	command, err := decodeServerCredentialBatchCommand(kind, payload)
	if err != nil {
		return nil, err
	}
	var children []Command
	if command.Kind == "records.transaction" {
		children = command.children
	} else {
		children = []Command{command}
	}

	var steps []compiledBatchStep
	var mergedScope []ServerCredentialGrant
	var schemaDigest string
	var result json.RawMessage

	err = s.withinPreparedServerCredentialScope(ctx, binding, func(ctx context.Context, tx *sql.Tx, ns Namespace, encoded []byte) ([]ServerCredentialGrant, error) {
		var allGrants []ServerCredentialGrant
		var fpParts []string
		cascades, err := CommandCascadeAuthorizations(ctx, tx, ns, command)
		if err != nil {
			return nil, err
		}
		for _, cascade := range cascades {
			childOp := strings.TrimPrefix(cascade.Kind, "records.")
			if !credentialAllowsOperation(encoded, cascade.Table, childOp) {
				return nil, ErrServerCredential
			}
		}
		for _, child := range children {
			table, err := Inspect(ctx, tx, ns, child.Table)
			if err != nil {
				return nil, err
			}
			step, err := compileServerCredentialBatchStep(ns, table, child)
			if err != nil {
				return nil, err
			}
			for _, g := range step.grants {
				if !credentialAllowsOperation(encoded, g.Table, g.Operation) {
					return nil, ErrServerCredential
				}
				allGrants = append(allGrants, g)
			}
			ver, fp, err := registeredFingerprint(ctx, tx, ns, table.Name)
			if err != nil {
				return nil, err
			}
			fpParts = append(fpParts, table.Name+":"+strconv.FormatInt(ver, 10)+":"+fp)
			steps = append(steps, step)
		}
		mergedScope, err = MergeServerCredentialFootprints(allGrants)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256([]byte(kind + ":" + command.digest + ":" + strings.Join(fpParts, ",")))
		schemaDigest = hex.EncodeToString(sum[:])
		return mergedScope, nil
	}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		// Verify reviewed server exposure for every step and cascaded child before replay/effect.
		for _, step := range steps {
			policy, err := storedReadExposure(ctx, tx, ns, step.table)
			if err != nil {
				return err
			}
			if policy.Mode != "private" {
				return ErrServerCredential
			}
			if step.operation == "read" {
				if !policy.ServerReads {
					return ErrServerCredential
				}
			} else if step.operation == "upsert" {
				if !slices.Contains(policy.ServerWrites, "insert") || !slices.Contains(policy.ServerWrites, "update") {
					return ErrServerCredential
				}
			} else if !slices.Contains(policy.ServerWrites, step.operation) {
				return ErrServerCredential
			}
		}
		receiptDigest, err := serverCredentialReceiptDigest(binding, mergedScope, schemaDigest)
		if err != nil {
			return err
		}
		result, err = ReplayWrite(ctx, tx, ns, ServerCredentialPrincipal, "credential.write.v1", binding.ID, command.IdempotencyKey, receiptDigest, func() (json.RawMessage, error) {
			execStep := func(step compiledBatchStep) (json.RawMessage, error) {
				opSetting := step.operation
				if opSetting == "read" {
					opSetting = ""
				} else if opSetting == "upsert" {
					opSetting = "insert"
				}
				if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.server_read_table',$1,true),
pg_catalog.set_config('brain.server_read_id',$2,true),
pg_catalog.set_config('brain.server_read_generation',$3,true),
pg_catalog.set_config('brain.server_write_operation',$4,true)`, step.table.Name, binding.ID, strconv.FormatInt(binding.Generation, 10), opSetting); err != nil {
					return nil, ErrUnavailable
				}
				switch step.command.Kind {
				case "records.get", "records.list":
					return step.command.executeCompiledRead(ctx, tx, step.statements[0], step.readQuery, step.readOrder, step.readScope)
				case "records.upsert":
					if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.server_write_operation','update',true)`); err != nil {
						return nil, ErrUnavailable
					}
					if step.statements[0].SQL != "" {
						rows, err := ExecuteRows(ctx, tx, step.statements[0], 1)
						if err != nil {
							return nil, err
						}
						if len(rows) == 1 {
							return json.Marshal(map[string]interface{}{"table": step.table.Name, "record": rows[0]})
						}
					}
					existing, err := ExecuteRows(ctx, tx, step.statements[1], 1)
					if err != nil {
						return nil, err
					}
					if len(existing) > 0 {
						return nil, ErrConflict
					}
					if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.server_write_operation','insert',true)`); err != nil {
						return nil, ErrUnavailable
					}
					rows, err := ExecuteRows(ctx, tx, step.statements[2], 1)
					if err != nil {
						return nil, err
					}
					if len(rows) != 1 {
						return nil, ErrConflict
					}
					return json.Marshal(map[string]interface{}{"table": step.table.Name, "record": rows[0]})
				case "records.insert", "records.update", "records.delete":
					rows, err := ExecuteRows(ctx, tx, step.statements[0], 1)
					if err != nil {
						return nil, err
					}
					if len(rows) != 1 {
						return nil, ErrConflict
					}
					return json.Marshal(map[string]interface{}{"table": step.table.Name, "record": rows[0]})
				default: // bulk_*
					records := make([]map[string]interface{}, 0, len(step.statements))
					for _, stmt := range step.statements {
						rows, err := ExecuteRows(ctx, tx, stmt, 1)
						if err != nil {
							return nil, err
						}
						if len(rows) != 1 {
							return nil, ErrConflict
						}
						records = append(records, rows[0])
					}
					return json.Marshal(map[string]interface{}{"table": step.table.Name, "records": records})
				}
			}
			if command.Kind != "records.transaction" {
				return execStep(steps[0])
			}
			results := make([]json.RawMessage, 0, len(steps))
			total := 0
			for _, step := range steps {
				raw, err := execStep(step)
				if err != nil {
					return nil, err
				}
				total += len(raw)
				if total > 190*1024 {
					return nil, ErrQuery
				}
				results = append(results, raw)
			}
			return json.Marshal(map[string]interface{}{"results": results})
		})
		return err
	}, guard)
	if err != nil {
		return nil, err
	}
	return result, nil
}
