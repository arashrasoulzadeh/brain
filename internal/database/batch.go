package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// TransactionInput is a structured command in one project transaction.
// Child commands cannot supply identity or retry keys.
type TransactionInput struct {
	Operation string          `json:"operation"`
	Payload   json.RawMessage `json:"payload"`
}

// Authorization identifies a child operation that the host broker must check
// independently, even when a transaction result is replayed.
type Authorization struct{ Kind, Table string }

func decodeTransaction(inputs []TransactionInput) ([]Command, error) {
	if len(inputs) < 1 || len(inputs) > 16 {
		return nil, ErrQuery
	}
	commands := make([]Command, 0, len(inputs))
	writes, reads := 0, 0
	for _, input := range inputs {
		write := false
		switch input.Operation {
		case "records.insert", "records.update", "records.delete", "records.upsert", "records.bulk_insert", "records.bulk_update", "records.bulk_delete":
			write = true
		case "records.get", "records.list":
		default:
			return nil, ErrQuery
		}
		var raw map[string]json.RawMessage
		if json.Unmarshal(input.Payload, &raw) != nil || raw == nil {
			return nil, ErrQuery
		}
		for _, key := range []string{"projectId", "project_id", "idempotency_key"} {
			if _, exists := raw[key]; exists {
				return nil, ErrQuery
			}
		}
		if write {
			raw["idempotency_key"] = json.RawMessage(`"transaction-child"`)
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			return nil, ErrQuery
		}
		child, err := DecodeCommand(input.Operation, encoded)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(child.Table, "_brain_") || child.RelatedTo != nil {
			return nil, ErrQuery
		}
		switch {
		case child.isBulk():
			writes += len(child.Rows)
		case write:
			writes++
		case child.Kind == "records.get":
			reads++
		default:
			reads += child.pageLimit()
		}
		if writes > 100 || reads > 200 {
			return nil, ErrQuery
		}
		commands = append(commands, child)
	}
	if writes == 0 {
		return nil, ErrQuery
	}
	return commands, nil
}

// RequiredAuthorizations lists additional operations to check, beyond the
// original invocation. Upsert requires both insert and update grants.
func (command Command) RequiredAuthorizations() []Authorization {
	var result []Authorization
	seen := map[Authorization]bool{}
	add := func(kind, table string) {
		entry := Authorization{kind, table}
		if !seen[entry] {
			seen[entry] = true
			result = append(result, entry)
		}
	}
	if command.Kind == "records.transaction" {
		for _, child := range command.children {
			add(child.Kind, child.Table)
			for _, entry := range child.RequiredAuthorizations() {
				add(entry.Kind, entry.Table)
			}
		}
	} else if command.Kind == "records.upsert" {
		add("records.insert", command.Table)
		add("records.update", command.Table)
	}
	return result
}

func (command Command) executeTransaction(ctx context.Context, tx *sql.Tx, namespace Namespace, actor string) (json.RawMessage, error) {
	if len(command.children) == 0 {
		return nil, ErrQuery
	}
	// Revalidate every table before returning any persisted retry response.
	seen := map[string]bool{}
	for _, child := range command.children {
		if !seen[child.Table] {
			if _, err := Inspect(ctx, tx, namespace, child.Table); err != nil {
				return nil, err
			}
			seen[child.Table] = true
		}
	}
	return ReplayWrite(ctx, tx, namespace, actor, command.Kind, "transaction", command.IdempotencyKey, command.digest, func() (json.RawMessage, error) {
		results := make([]json.RawMessage, 0, len(command.children))
		size := 0
		for _, child := range command.children {
			result, err := child.execute(ctx, tx, namespace)
			if err != nil {
				return nil, err
			}
			size += len(result)
			if size > 190*1024 {
				return nil, ErrQuery
			}
			results = append(results, result)
		}
		return json.Marshal(map[string]interface{}{"results": results})
	})
}
