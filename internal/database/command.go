package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Command struct {
	Kind           string                 `json:"-"`
	Table          string                 `json:"table,omitempty"`
	Columns        []string               `json:"columns,omitempty"`
	Filters        []Predicate            `json:"filters,omitempty"`
	Include        []RelationshipInclude  `json:"include,omitempty"`
	Limit          *int                   `json:"limit,omitempty"`
	After          string                 `json:"after,omitempty"`
	Descending     bool                   `json:"descending,omitempty"`
	OrderBy        []Sort                 `json:"order_by,omitempty"`
	Metrics        []Metric               `json:"metrics,omitempty"`
	Rows           []BulkInput            `json:"rows,omitempty"`
	MaxRows        *int                   `json:"max_rows,omitempty"`
	ID             string                 `json:"id,omitempty"`
	Version        string                 `json:"version,omitempty"`
	Fields         map[string]interface{} `json:"fields,omitempty"`
	IdempotencyKey string                 `json:"idempotency_key,omitempty"`
	Operations     []TransactionInput     `json:"operations,omitempty"`
	children       []Command
	digest         string
}

var commandFields = map[string][]string{
	"tables.list":         {"after", "limit"},
	"tables.describe":     {"table"},
	"tables.history":      {"table", "after", "limit"},
	"records.get":         {"table", "id", "columns", "include"},
	"records.list":        {"table", "columns", "filters", "include", "limit", "after", "descending", "order_by"},
	"records.aggregate":   {"table", "filters", "metrics", "max_rows"},
	"records.bulk_insert": {"table", "rows", "idempotency_key"},
	"records.bulk_update": {"table", "rows", "idempotency_key"},
	"records.bulk_delete": {"table", "rows", "idempotency_key"},
	"records.insert":      {"table", "fields", "idempotency_key"},
	"records.transaction": {"operations", "idempotency_key"},
	"records.upsert":      {"table", "id", "version", "fields", "idempotency_key"},
	"records.update":      {"table", "id", "version", "fields", "idempotency_key"},
	"records.delete":      {"table", "id", "version", "idempotency_key"},
	"changes.list":        {"table", "after", "limit"},
}

func DecodeCommand(kind string, payload []byte) (Command, error) {
	allowed, ok := commandFields[kind]
	if !ok || len(payload) > 256*1024 || !utf8.Valid(payload) {
		return Command{}, ErrQuery
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(payload, &raw) != nil || raw == nil || !uniqueCommandJSON(payload) {
		return Command{}, ErrQuery
	}
	for key := range raw {
		if key == "projectId" || key == "project_id" {
			delete(raw, key) // The registry has already verified these fields.
			continue
		}
		found := false
		for _, field := range allowed {
			if field == key {
				found = true
				break
			}
		}
		if !found {
			return Command{}, ErrQuery
		}
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return Command{}, ErrQuery
	}
	command := Command{Kind: kind}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&command); err != nil {
		return Command{}, ErrQuery
	}
	if command.Limit != nil && (*command.Limit < 1 || *command.Limit > 100) {
		return Command{}, ErrQuery
	}
	if _, present := raw["order_by"]; present && (len(command.OrderBy) == 0 || len(command.OrderBy) > 4 || command.Descending) {
		return Command{}, ErrQuery
	}
	if _, present := raw["include"]; present {
		if err := validateIncludeRequests(command.Include); err != nil {
			return Command{}, err
		}
	}
	if kind == "records.aggregate" {
		if len(command.Metrics) < 1 || len(command.Metrics) > 8 {
			return Command{}, ErrQuery
		}
		if _, present := raw["max_rows"]; present && (command.MaxRows == nil || *command.MaxRows < 1 || *command.MaxRows > 1000000) {
			return Command{}, ErrQuery
		}
	}
	if kind != "tables.list" && kind != "records.transaction" {
		if _, err := QuoteIdentifier(command.Table); err != nil {
			return Command{}, ErrQuery
		}
	}
	if kind == "tables.history" {
		if _, err := schemaObjectName(command.Table); err != nil {
			return Command{}, ErrQuery
		}
		if _, err := historyCursor(command.After); err != nil {
			return Command{}, err
		}
	}
	if kind == "records.transaction" {
		command.children, err = decodeTransaction(command.Operations)
		if err != nil {
			return Command{}, err
		}
	}
	if command.isBulk() {
		if err := validateBulkInput(kind, command.Rows); err != nil {
			return Command{}, err
		}
	}
	if command.IsWrite() {
		if !keyPattern.MatchString(command.IdempotencyKey) {
			return Command{}, ErrIdempotency
		}
		if (kind == "records.insert" || kind == "records.update" || kind == "records.upsert") && command.Fields == nil {
			return Command{}, ErrQuery
		}
	}
	if kind == "records.get" || kind == "records.update" || kind == "records.delete" || kind == "records.upsert" {
		if !uuidPattern.MatchString(command.ID) {
			return Command{}, ErrQuery
		}
	}
	if kind == "records.update" || kind == "records.delete" {
		if version, err := strconv.ParseInt(command.Version, 10, 64); err != nil || version < 1 {
			return Command{}, ErrQuery
		}
	}
	if kind == "records.upsert" {
		if version, err := strconv.ParseInt(command.Version, 10, 64); err != nil || version < 0 || len(command.Fields) == 0 {
			return Command{}, ErrQuery
		}
	}
	// Re-encode decoded JSON to canonicalize nested object key order. Preserve
	// numeric lexemes with UseNumber, avoiding JavaScript precision loss.
	var canonical interface{}
	decoder = json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	if err := decoder.Decode(&canonical); err != nil {
		return Command{}, ErrQuery
	}
	encoded, err = json.Marshal(canonical)
	if err != nil {
		return Command{}, ErrQuery
	}
	digest := sha256.Sum256(encoded)
	command.digest = hex.EncodeToString(digest[:])
	return command, nil
}

func (command Command) IsWrite() bool {
	return command.Kind == "records.transaction" || command.Kind == "records.insert" || command.Kind == "records.upsert" || command.Kind == "records.update" || command.Kind == "records.delete" || command.isBulk()
}

func (command Command) isBulk() bool {
	return command.Kind == "records.bulk_insert" || command.Kind == "records.bulk_update" || command.Kind == "records.bulk_delete"
}

func (command Command) pageLimit() int {
	if command.Limit == nil {
		return 25
	}
	return *command.Limit
}

func (command Command) Execute(ctx context.Context, tx *sql.Tx, namespace Namespace, actor string) (json.RawMessage, error) {
	if !strings.HasPrefix(actor, "operator:") || len(actor) == len("operator:") {
		return nil, ErrScopeRequired
	}
	if command.IsWrite() {
		if _, err := CommandCascadeAuthorizations(ctx, tx, namespace, command); err != nil {
			return nil, err
		}
	}
	if command.Kind == "records.transaction" {
		return command.executeTransaction(ctx, tx, namespace, actor)
	}
	if command.IsWrite() {
		if _, err := Inspect(ctx, tx, namespace, command.Table); err != nil {
			return nil, err
		}
		return ReplayWrite(ctx, tx, namespace, actor, command.Kind, command.Table, command.IdempotencyKey, command.digest,
			func() (json.RawMessage, error) { return command.execute(ctx, tx, namespace) })
	}
	return command.execute(ctx, tx, namespace)
}

func (command Command) execute(ctx context.Context, tx *sql.Tx, namespace Namespace) (json.RawMessage, error) {
	limit := command.pageLimit()
	if command.Kind == "tables.list" {
		names, err := ListTables(ctx, tx, namespace, command.After, limit)
		if err != nil {
			return nil, err
		}
		result := map[string]interface{}{"tables": names}
		if len(names) > limit {
			result["tables"], result["next_cursor"] = names[:limit], names[limit-1]
		}
		return json.Marshal(result)
	}
	table, err := Inspect(ctx, tx, namespace, command.Table)
	if err != nil {
		return nil, err
	}
	if command.Kind == "tables.describe" {
		return describeSchema(ctx, tx, namespace, table)
	}
	if command.Kind == "tables.history" {
		return readSchemaHistory(ctx, tx, namespace, command)
	}
	if command.Kind == "changes.list" {
		var after int64
		if command.After != "" {
			after, err = strconv.ParseInt(command.After, 10, 64)
			if err != nil || after < 0 {
				return nil, ErrQuery
			}
		}
		rows, err := ReadChanges(ctx, tx, namespace, command.Table, after, limit)
		if err != nil {
			return nil, err
		}
		return pageResult(command.Table, rows, limit, "sequence")
	}
	relation := table.Relation()
	switch command.Kind {
	case "records.bulk_insert", "records.bulk_update", "records.bulk_delete":
		return executeBulk(ctx, tx, namespace, table, command.Kind, command.Rows)
	case "records.aggregate":
		query, err := command.aggregateQuery(table, relation.Relation)
		if err != nil {
			return nil, err
		}
		statement, err := BuildAggregate(namespace, relation.Relation, query)
		if err != nil {
			return nil, err
		}
		rows, err := ExecuteRows(ctx, tx, statement, 1)
		if err != nil {
			return nil, err
		}
		return aggregateResult(command.Table, query, rows)
	case "records.get", "records.list":
		return command.executeRead(ctx, tx, namespace, table, relation.Relation)
	case "records.insert", "records.upsert", "records.update", "records.delete":
		fields, err := command.normalizedFields(table)
		if err != nil {
			return nil, err
		}
		version, _ := strconv.ParseInt(command.Version, 10, 64)
		var statement Statement
		switch command.Kind {
		case "records.insert":
			statement, err = BuildInsert(namespace, relation, fields)
		case "records.upsert":
			statement, err = BuildUpsert(namespace, relation, command.ID, version, fields)
		case "records.update":
			statement, err = BuildUpdate(namespace, relation, command.ID, version, fields)
		case "records.delete":
			statement, err = BuildDelete(namespace, relation, command.ID, version)
		}
		if err != nil {
			return nil, err
		}
		rows, err := ExecuteRows(ctx, tx, statement, 1)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, ErrConflict
		}
		return json.Marshal(map[string]interface{}{"table": command.Table, "record": rows[0]})
	}
	return nil, ErrQuery
}

func (command Command) executeRead(ctx context.Context, tx *sql.Tx, namespace Namespace, table Table, relation Relation) (json.RawMessage, error) {
	return command.executeReadWithPolicy(ctx, tx, namespace, table, relation, nil)
}

func (command Command) executeReadWithPolicy(ctx context.Context, tx *sql.Tx, namespace Namespace, table Table, relation Relation, policy *ReadExposure) (json.RawMessage, error) {
	includes, err := resolveCommandIncludes(ctx, tx, namespace, table, policy, command.Include)
	if err != nil {
		return nil, err
	}
	query, order, scope, err := command.readQuery(table, relation)
	if err != nil {
		return nil, err
	}
	var extraCols []string
	if len(includes) > 0 {
		origCols := append([]string(nil), query.Columns...)
		for _, rel := range includes {
			for _, col := range rel.localCols {
				if !slices.Contains(query.Columns, col) {
					query.Columns = append(query.Columns, col)
					extraCols = append(extraCols, col)
				}
			}
		}
		// Keep requested projection list distinct from internally added join columns.
		_ = origCols
	}
	statement, err := BuildSelect(namespace, relation, query)
	if err != nil {
		return nil, err
	}
	if len(includes) == 0 {
		return command.executeCompiledRead(ctx, tx, statement, query, order, scope)
	}
	rows, err := ExecuteRows(ctx, tx, statement, query.Limit+1)
	if err != nil {
		return nil, err
	}
	if command.Kind == "records.get" {
		if len(rows) != 1 {
			return nil, ErrConflict
		}
		if err := attachIncludedRows(ctx, tx, namespace, rows, includes); err != nil {
			return nil, err
		}
		for _, col := range extraCols {
			delete(rows[0], col)
		}
		encoded, err := json.Marshal(map[string]interface{}{"table": command.Table, "record": rows[0]})
		if err != nil || len(encoded) > 200*1024 {
			return nil, ErrQuery
		}
		return encoded, nil
	}
	hasMore := len(rows) > query.Limit
	var nextCursor string
	if hasMore {
		rows = rows[:query.Limit]
		if len(order) != 0 {
			nextCursor, err = encodeSortCursor(command.Table, rows[len(rows)-1], order, scope)
			if err != nil {
				return nil, err
			}
		} else {
			cursorValue, ok := rows[len(rows)-1]["id"].(string)
			if !ok {
				return nil, ErrSchemaDrift
			}
			nextCursor = cursorValue
		}
	}
	if err := attachIncludedRows(ctx, tx, namespace, rows, includes); err != nil {
		return nil, err
	}
	for _, row := range rows {
		for _, col := range extraCols {
			delete(row, col)
		}
	}
	result := map[string]interface{}{"table": command.Table, "rows": rows}
	if hasMore {
		result["next_cursor"] = nextCursor
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 200*1024 {
		return nil, ErrQuery
	}
	return encoded, nil
}

func (command Command) executeCompiledRead(ctx context.Context, tx *sql.Tx, statement Statement, query Select, order []Sort, scope string) (json.RawMessage, error) {
	rows, err := ExecuteRows(ctx, tx, statement, query.Limit+1)
	if err != nil {
		return nil, err
	}
	if command.Kind == "records.get" {
		if len(rows) != 1 {
			return nil, ErrConflict
		}
		return json.Marshal(map[string]interface{}{"table": command.Table, "record": rows[0]})
	}
	if len(order) != 0 {
		return sortedPageResult(command.Table, rows, query.Limit, query.Columns, order, scope)
	}
	return pageResult(command.Table, rows, query.Limit, "id")
}

func (command Command) readQuery(table Table, relation Relation) (Select, []Sort, string, error) {
	limit := command.pageLimit()
	columns := command.Columns
	if len(columns) == 0 {
		columns = relation.ReadColumns
	}
	if err := validateFilterTree(command.Filters); err != nil {
		return Select{}, nil, "", err
	}
	filters, err := normalizeFilters(table, relation, command.Filters)
	if err != nil {
		return Select{}, nil, "", err
	}
	query := Select{Columns: columns, Filters: filters, Limit: limit, Descending: command.Descending, OrderBy: command.OrderBy}
	var order []Sort
	var scope string
	if command.Kind == "records.get" {
		query.Filters = []Predicate{{Column: "id", Operator: "eq", Value: command.ID}}
		query.Limit = 1
	} else if len(command.OrderBy) != 0 {
		order, err = resolveOrder(relation, command.OrderBy)
		if err != nil {
			return Select{}, nil, "", err
		}
		scope, err = sortScope(command.Filters)
		if err != nil {
			return Select{}, nil, "", err
		}
		if command.After != "" {
			query.SortAfter, err = decodeSortCursor(command.After, table, order, scope)
			if err != nil {
				return Select{}, nil, "", err
			}
		}
	} else if command.After != "" {
		query.After, err = NormalizeValue(table.Column("id"), command.After)
		if err != nil {
			return Select{}, nil, "", err
		}
	}
	return query, order, scope, nil
}

func (command Command) aggregateQuery(table Table, relation Relation) (Aggregate, error) {
	if err := validateFilterTree(command.Filters); err != nil {
		return Aggregate{}, err
	}
	filters, err := normalizeFilters(table, relation, command.Filters)
	if err != nil {
		return Aggregate{}, err
	}
	if err := validateMetrics(table, command.Metrics); err != nil {
		return Aggregate{}, err
	}
	maxRows := 10000
	if command.MaxRows != nil {
		maxRows = *command.MaxRows
	}
	return Aggregate{Metrics: command.Metrics, Filters: filters, MaxRows: maxRows}, nil
}

func (command Command) normalizedFields(table Table) (map[string]interface{}, error) {
	fields := make(map[string]interface{}, len(command.Fields))
	for name, value := range command.Fields {
		normalized, err := NormalizeValue(table.Column(name), value)
		if err != nil {
			return nil, err
		}
		fields[name] = normalized
	}
	return fields, nil
}

func pageResult(table string, rows []map[string]interface{}, limit int, key string) (json.RawMessage, error) {
	result := map[string]interface{}{"table": table, "rows": rows}
	if len(rows) > limit {
		result["rows"], result["next_cursor"] = rows[:limit], rows[limit-1][key]
	}
	return json.Marshal(result)
}

// normalizePredicate validates every operand against the trusted column type.
func normalizePredicate(column Column, predicate Predicate) (Predicate, error) {
	switch predicate.Operator {
	case "is_null", "is_not_null":
		if predicate.Value != nil {
			return Predicate{}, ErrQuery
		}
	case "in", "not_in", "between":
		values, err := filterOperands(predicate)
		if err != nil {
			return Predicate{}, err
		}
		normalized := make([]interface{}, len(values))
		for i, value := range values {
			if value == nil {
				return Predicate{}, ErrQuery
			}
			normalized[i], err = NormalizeValue(column, value)
			if err != nil {
				return Predicate{}, err
			}
		}
		predicate.Value = normalized
	case "eq", "ne", "lt", "lte", "gt", "gte", "contains", "starts_with", "ends_with":
		switch predicate.Operator {
		case "contains", "starts_with", "ends_with":
			if column.Type != "string" {
				return Predicate{}, ErrQuery
			}
		}
		value, err := NormalizeValue(column, predicate.Value)
		if err != nil || value == nil {
			return Predicate{}, ErrQuery
		}
		predicate.Value = value
	default:
		return Predicate{}, ErrQuery
	}
	return predicate, nil
}

func normalizeFilters(table Table, relation Relation, filters []Predicate) ([]Predicate, error) {
	normalized := make([]Predicate, 0, len(filters))
	for _, filter := range filters {
		if children, _ := filter.group(); children != nil {
			nested, err := normalizeFilters(table, relation, children)
			if err != nil {
				return nil, err
			}
			if filter.And != nil {
				filter.And = nested
			} else {
				filter.Or = nested
			}
		} else {
			if _, err := allowedIdentifier(filter.Column, relation.FilterColumns); err != nil {
				return nil, err
			}
			var err error
			filter, err = normalizePredicate(table.Column(filter.Column), filter)
			if err != nil {
				return nil, err
			}
		}
		normalized = append(normalized, filter)
	}
	return normalized, nil
}
