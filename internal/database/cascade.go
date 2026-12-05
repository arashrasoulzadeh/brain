package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// MaxCascadeDepth limits transitive referential cascades within a project schema.
const MaxCascadeDepth = 4

// CascadeEdge models one same-project foreign-key relationship and its
// referential actions. Mutations propagate from TargetTable to SourceTable.
type CascadeEdge struct {
	ConstraintName   string
	SourceTable      string
	TargetTable      string
	Columns          []string
	ReferenceColumns []string
	OnDelete         string
	OnUpdate         string
}

func decodePGReferentialAction(code string) string {
	switch code {
	case "a":
		return "no_action"
	case "r":
		return "restrict"
	case "c":
		return "cascade"
	case "n":
		return "set_null"
	case "d":
		return "set_default"
	default:
		return ""
	}
}

// ValidateCascadeGraph ensures mutating referential edges form a DAG with no
// self-loops and transitive cascade depth at most MaxCascadeDepth.
func ValidateCascadeGraph(edges []CascadeEdge) error {
	adj := map[string][]string{}
	nodes := map[string]bool{}
	for _, edge := range edges {
		if !isMutatingReferentialAction(edge.OnDelete) && !isMutatingReferentialAction(edge.OnUpdate) {
			continue
		}
		if edge.SourceTable == "" || edge.TargetTable == "" || edge.SourceTable == edge.TargetTable {
			return ErrQuery
		}
		adj[edge.TargetTable] = append(adj[edge.TargetTable], edge.SourceTable)
		nodes[edge.TargetTable] = true
		nodes[edge.SourceTable] = true
	}
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := map[string]int{}
	depth := map[string]int{}
	var dfs func(node string) (int, error)
	dfs = func(node string) (int, error) {
		switch state[node] {
		case visiting:
			return 0, ErrQuery
		case visited:
			return depth[node], nil
		}
		state[node] = visiting
		best := 0
		for _, child := range adj[node] {
			sub, err := dfs(child)
			if err != nil {
				return 0, err
			}
			if sub+1 > best {
				best = sub + 1
			}
			if best > MaxCascadeDepth {
				return 0, ErrQuery
			}
		}
		state[node] = visited
		depth[node] = best
		return best, nil
	}
	for node := range nodes {
		if _, err := dfs(node); err != nil {
			return err
		}
	}
	return nil
}

func columnsIntersect(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// ResolveCascadeAuthorizations computes every child table authorization
// transitively triggered by a delete, update, or upsert on rootTable.
func ResolveCascadeAuthorizations(edges []CascadeEdge, rootKind, rootTable string, updatedColumns []string) ([]Authorization, error) {
	if err := ValidateCascadeGraph(edges); err != nil {
		return nil, ErrSchemaDrift
	}
	type hop struct {
		table   string
		action  string
		columns []string
		depth   int
	}
	var queue []hop
	switch rootKind {
	case "records.delete", "records.bulk_delete":
		queue = append(queue, hop{table: rootTable, action: "delete"})
	case "records.update", "records.bulk_update", "records.upsert":
		if len(updatedColumns) == 0 {
			return nil, nil
		}
		queue = append(queue, hop{table: rootTable, action: "update", columns: updatedColumns})
	default:
		return nil, nil
	}
	byTarget := map[string][]CascadeEdge{}
	for _, edge := range edges {
		if isMutatingReferentialAction(edge.OnDelete) || isMutatingReferentialAction(edge.OnUpdate) {
			byTarget[edge.TargetTable] = append(byTarget[edge.TargetTable], edge)
		}
	}
	seenAuth := map[Authorization]bool{}
	var result []Authorization
	add := func(kind, table string) {
		auth := Authorization{Kind: kind, Table: table}
		if !seenAuth[auth] {
			seenAuth[auth] = true
			result = append(result, auth)
		}
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current.depth >= MaxCascadeDepth {
			return nil, ErrSchemaDrift
		}
		for _, edge := range byTarget[current.table] {
			switch current.action {
			case "delete":
				switch edge.OnDelete {
				case "cascade":
					add("records.delete", edge.SourceTable)
					queue = append(queue, hop{table: edge.SourceTable, action: "delete", depth: current.depth + 1})
				case "set_null", "set_default":
					add("records.update", edge.SourceTable)
					queue = append(queue, hop{table: edge.SourceTable, action: "update", columns: edge.Columns, depth: current.depth + 1})
				}
			case "update":
				if isMutatingReferentialAction(edge.OnUpdate) && columnsIntersect(edge.ReferenceColumns, current.columns) {
					add("records.update", edge.SourceTable)
					queue = append(queue, hop{table: edge.SourceTable, action: "update", columns: edge.Columns, depth: current.depth + 1})
				}
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Table != result[j].Table {
			return result[i].Table < result[j].Table
		}
		return result[i].Kind < result[j].Kind
	})
	return result, nil
}

// LoadCascadeEdges reads all foreign-key edges in the project schema and fails
// closed if any managed table references an external schema.
func LoadCascadeEdges(ctx context.Context, tx *sql.Tx, ns Namespace) ([]CascadeEdge, error) {
	rows, err := tx.QueryContext(ctx, `SELECT k.conname::text, c.relname::text, rc.relname::text, rn.nspname::text,
 k.confdeltype::text, k.confupdtype::text,
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY v.ord)
  FROM pg_catalog.unnest(k.conkey) WITH ORDINALITY AS v(attnum,ord)
  JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=v.attnum)::text,
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY v.ord)
  FROM pg_catalog.unnest(k.confkey) WITH ORDINALITY AS v(attnum,ord)
  JOIN pg_catalog.pg_attribute a ON a.attrelid=rc.oid AND a.attnum=v.attnum)::text
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid=k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_class rc ON rc.oid=k.confrelid
JOIN pg_catalog.pg_namespace rn ON rn.oid=rc.relnamespace
WHERE n.nspname=$1 AND k.contype='f' AND c.relname::text !~ '^_brain_'
ORDER BY c.relname, k.conname LIMIT 513`, ns.Schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var edges []CascadeEdge
	for rows.Next() {
		var edge CascadeEdge
		var targetSchema, delCode, updCode, colsJSON, refColsJSON string
		if err := rows.Scan(&edge.ConstraintName, &edge.SourceTable, &edge.TargetTable, &targetSchema, &delCode, &updCode, &colsJSON, &refColsJSON); err != nil {
			return nil, err
		}
		if len(edges) == 512 || targetSchema != ns.Schema || strings.HasPrefix(edge.TargetTable, "_brain_") {
			return nil, ErrSchemaDrift
		}
		edge.OnDelete = decodePGReferentialAction(delCode)
		edge.OnUpdate = decodePGReferentialAction(updCode)
		if edge.OnDelete == "" || edge.OnUpdate == "" {
			return nil, ErrSchemaDrift
		}
		if json.Unmarshal([]byte(colsJSON), &edge.Columns) != nil || json.Unmarshal([]byte(refColsJSON), &edge.ReferenceColumns) != nil {
			return nil, ErrSchemaDrift
		}
		edges = append(edges, edge)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return edges, nil
}

func tableHasExactUniqueKey(ctx context.Context, tx *sql.Tx, ns Namespace, tableName string, targetColumns []string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY k.ord)
  FROM pg_catalog.unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord)
  JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.attnum)::text
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND i.indisunique AND i.indisvalid AND i.indpred IS NULL AND i.indexprs IS NULL`, ns.Schema, tableName)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	want := append([]string(nil), targetColumns...)
	sort.Strings(want)
	for rows.Next() {
		var colsJSON string
		if err := rows.Scan(&colsJSON); err != nil {
			return false, err
		}
		var cols []string
		if json.Unmarshal([]byte(colsJSON), &cols) != nil || len(cols) != len(want) {
			continue
		}
		sorted := append([]string(nil), cols...)
		sort.Strings(sorted)
		if slices.Equal(sorted, want) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func localHasExactUniqueKey(uniqueKeys [][]string, targetColumns []string) bool {
	want := append([]string(nil), targetColumns...)
	sort.Strings(want)
	for _, key := range uniqueKeys {
		if len(key) != len(want) {
			continue
		}
		sorted := append([]string(nil), key...)
		sort.Strings(sorted)
		if slices.Equal(sorted, want) {
			return true
		}
	}
	return false
}

// ValidateForeignKeyDependencies verifies target tables, column types,
// composite unique-key coverage, and acyclic bounded cascade depth before DDL.
func ValidateForeignKeyDependencies(ctx context.Context, tx *sql.Tx, ns Namespace, sourceTable string, sourceCols map[string]Column, localUniques [][]string, keys []ForeignKeyDefinition) error {
	if len(keys) == 0 {
		return nil
	}
	hasMutating := false
	proposed := make([]CascadeEdge, 0, len(keys))
	for _, key := range keys {
		onDel, _, err := normalizeReferentialAction(key.OnDelete)
		if err != nil {
			return err
		}
		onUpd, _, err := normalizeReferentialAction(key.OnUpdate)
		if err != nil {
			return err
		}
		var targetCols map[string]Column
		if key.ReferenceTable == sourceTable {
			targetCols = sourceCols
			if !localHasExactUniqueKey(localUniques, key.ReferenceColumns) {
				ok, err := tableHasExactUniqueKey(ctx, tx, ns, sourceTable, key.ReferenceColumns)
				if err != nil {
					return err
				}
				if !ok {
					return ErrQuery
				}
			}
		} else {
			target, err := Inspect(ctx, tx, ns, key.ReferenceTable)
			if err != nil {
				return err
			}
			targetCols = make(map[string]Column, len(target.Columns))
			for _, col := range target.Columns {
				targetCols[col.Name] = col
			}
			ok, err := tableHasExactUniqueKey(ctx, tx, ns, key.ReferenceTable, key.ReferenceColumns)
			if err != nil {
				return err
			}
			if !ok {
				return ErrQuery
			}
		}
		for i, refCol := range key.ReferenceColumns {
			targetMeta, ok := targetCols[refCol]
			if !ok || targetMeta.Name == "" {
				return ErrSchemaDrift
			}
			srcMeta, ok := sourceCols[key.Columns[i]]
			if !ok || srcMeta.Type != targetMeta.Type {
				return ErrQuery
			}
		}
		if isMutatingReferentialAction(onDel) || isMutatingReferentialAction(onUpd) {
			hasMutating = true
			proposed = append(proposed, CascadeEdge{
				ConstraintName:   key.Name,
				SourceTable:      sourceTable,
				TargetTable:      key.ReferenceTable,
				Columns:          key.Columns,
				ReferenceColumns: key.ReferenceColumns,
				OnDelete:         onDel,
				OnUpdate:         onUpd,
			})
		}
	}
	if !hasMutating {
		return nil
	}
	existing, err := LoadCascadeEdges(ctx, tx, ns)
	if err != nil {
		return err
	}
	return ValidateCascadeGraph(append(existing, proposed...))
}

func commandUpdatedColumns(command Command) []string {
	seen := map[string]bool{}
	var cols []string
	add := func(fields map[string]interface{}) {
		for k := range fields {
			if !seen[k] {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	switch command.Kind {
	case "records.update", "records.upsert":
		add(command.Fields)
	case "records.bulk_update":
		for _, row := range command.Rows {
			add(row.Fields)
		}
	}
	sort.Strings(cols)
	return cols
}

func commandHasCascadeCandidate(command Command) bool {
	switch command.Kind {
	case "records.delete", "records.bulk_delete", "records.update", "records.bulk_update", "records.upsert":
		return true
	case "records.transaction":
		for _, child := range command.children {
			if commandHasCascadeCandidate(child) {
				return true
			}
		}
	}
	return false
}

// CommandCascadeAuthorizations resolves every child table authorization
// triggered by referential cascades for command and verifies every affected
// child table passes Inspect inside the active transaction.
func CommandCascadeAuthorizations(ctx context.Context, tx *sql.Tx, ns Namespace, command Command) ([]Authorization, error) {
	if !commandHasCascadeCandidate(command) {
		return nil, nil
	}
	edges, err := LoadCascadeEdges(ctx, tx, ns)
	if err != nil {
		return nil, err
	}
	var targets []Command
	if command.Kind == "records.transaction" {
		targets = command.children
	} else {
		targets = []Command{command}
	}
	seen := map[Authorization]bool{}
	var result []Authorization
	for _, item := range targets {
		if !commandHasCascadeCandidate(item) {
			continue
		}
		auths, err := ResolveCascadeAuthorizations(edges, item.Kind, item.Table, commandUpdatedColumns(item))
		if err != nil {
			return nil, err
		}
		for _, auth := range auths {
			if !seen[auth] {
				seen[auth] = true
				result = append(result, auth)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Table != result[j].Table {
			return result[i].Table < result[j].Table
		}
		return result[i].Kind < result[j].Kind
	})
	inspected := map[string]bool{}
	for _, auth := range result {
		if !inspected[auth.Table] {
			if _, err := Inspect(ctx, tx, ns, auth.Table); err != nil {
				return nil, err
			}
			inspected[auth.Table] = true
		}
	}
	return result, nil
}
