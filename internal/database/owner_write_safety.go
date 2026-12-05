package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// Owner-facing writes must not become an oracle for hidden unique keys or
// foreign rows, or cascade to another owner's records. Unexpected triggers,
// inheritance, exclusion constraints, and unreviewed/cross-owner keys or FKs
// are always rejected.
func verifyOwnerWriteSafety(ctx context.Context, tx *sql.Tx, ns Namespace, name string) error {
	return verifyOwnerWriteSafetyForPolicy(ctx, tx, ns, Table{Name: name}, nil)
}

func verifyOwnerWriteSafetyForPolicy(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, policy *ReadExposure) error {
	var baseSafe bool
	err := tx.QueryRowContext(ctx, `SELECT NOT c.relispartition
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_inherits i WHERE i.inhrelid=c.oid OR i.inhparent=c.oid)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=c.oid AND k.contype='x')
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal AND t.tgname NOT IN ('_brain_record_version','_brain_capture'))
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND c.relkind='r'`, ns.Schema, table.Name).Scan(&baseSafe)
	if err != nil || !baseSafe {
		return ErrSchemaDrift
	}
	if err := verifyOwnerWriteUniqueIndexes(ctx, tx, ns, table.Name, policy); err != nil {
		return err
	}
	return verifyOwnerWriteForeignKeys(ctx, tx, ns, table.Name, policy)
}

func verifyOwnerWriteUniqueIndexes(ctx context.Context, tx *sql.Tx, ns Namespace, tableName string, policy *ReadExposure) error {
	rows, err := tx.QueryContext(ctx, `SELECT i.indisvalid, i.indpred IS NOT NULL, i.indexprs IS NOT NULL,
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY k.ord)
  FROM pg_catalog.unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord)
  LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.attnum)::text
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND i.indisunique AND NOT i.indisprimary`, ns.Schema, tableName)
	if err != nil {
		return ErrSchemaDrift
	}
	defer rows.Close()
	for rows.Next() {
		var valid, partial, expr bool
		var colsJSON sql.NullString
		if err := rows.Scan(&valid, &partial, &expr, &colsJSON); err != nil {
			return ErrSchemaDrift
		}
		// Server-write tables without owner scoping reject all non-primary unique keys.
		if policy == nil || policy.Mode != "owner" || !valid || partial || expr || !colsJSON.Valid {
			return ErrSchemaDrift
		}
		var cols []string
		if json.Unmarshal([]byte(colsJSON.String), &cols) != nil || len(cols) == 0 {
			return ErrSchemaDrift
		}
		if !slices.Contains(cols, policy.OwnerColumn) {
			return ErrSchemaDrift
		}
		for _, col := range cols {
			if !slices.Contains(policy.ReadColumns, col) {
				return ErrSchemaDrift
			}
		}
	}
	if rows.Err() != nil {
		return ErrSchemaDrift
	}
	return nil
}

func verifyOwnerWriteForeignKeys(ctx context.Context, tx *sql.Tx, ns Namespace, tableName string, policy *ReadExposure) error {
	edges, err := LoadCascadeEdges(ctx, tx, ns)
	if err != nil {
		return err
	}
	for _, edge := range edges {
		if edge.SourceTable != tableName && edge.TargetTable != tableName {
			continue
		}
		if policy == nil || policy.Mode != "owner" || policy.Writes == nil {
			return ErrSchemaDrift
		}
		if edge.SourceTable == tableName {
			writable := columnsIntersect(edge.Columns, policy.Writes.InsertColumns) || columnsIntersect(edge.Columns, policy.Writes.UpdateColumns)
			if !writable {
				continue
			}
			reviewed := false
			for _, rel := range policy.Relationships {
				if rel.AllowReference && rel.Direction == "outgoing" &&
					rel.Constraint == edge.ConstraintName && rel.TargetTable == edge.TargetTable &&
					slices.Equal(rel.Columns, edge.Columns) && slices.Equal(rel.TargetColumns, edge.ReferenceColumns) {
					reviewed = true
					break
				}
			}
			if !reviewed {
				return ErrSchemaDrift
			}
		}
		if edge.TargetTable == tableName {
			// If owner cannot delete and cannot update any referenced column,
			// owner writes cannot probe or cascade through this incoming FK.
			if !policy.Writes.AllowDelete && !columnsIntersect(edge.ReferenceColumns, policy.Writes.UpdateColumns) {
				continue
			}
			// Otherwise, require the child table to be owner-scoped and bind
			// child.owner_column to parent.owner_column at the same FK position
			// so no other owner can ever hold referencing child rows.
			childTable, err := Inspect(ctx, tx, ns, edge.SourceTable)
			if err != nil {
				return ErrSchemaDrift
			}
			childPolicy, err := readRawStoredExposure(ctx, tx, ns, childTable)
			if err != nil || childPolicy.Mode != "owner" || childPolicy.OwnerColumn == "" {
				return ErrSchemaDrift
			}
			ownerBound := false
			for i := range edge.Columns {
				if edge.Columns[i] == childPolicy.OwnerColumn && edge.ReferenceColumns[i] == policy.OwnerColumn {
					ownerBound = true
					break
				}
			}
			if !ownerBound {
				return ErrSchemaDrift
			}
		}
	}
	return nil
}
