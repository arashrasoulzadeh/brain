package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
)

func historyCursor(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	version, err := strconv.ParseInt(value, 10, 64)
	if err != nil || version < 0 || strconv.FormatInt(version, 10) != value {
		return 0, ErrQuery
	}
	return version, nil
}

// describeSchema is called only after Inspect under the operator schema-read
// capability. Do not return arbitrary default expressions or constraint SQL.
func describeSchema(ctx context.Context, tx *sql.Tx, ns Namespace, table Table) (json.RawMessage, error) {
	version, fingerprint, err := registeredFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return nil, err
	}
	indexes, err := ExecuteRows(ctx, tx, Statement{SQL: `SELECT ix.relname::text AS name,i.indisunique AS "unique",i.indisprimary AS "primary",i.indisvalid AS valid,
 i.indpred IS NOT NULL AS partial,i.indexprs IS NOT NULL AS expression,
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY k.ord) FROM pg_catalog.unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord)
 LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.attnum) AS columns
 FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
 JOIN pg_catalog.pg_class ix ON ix.oid=i.indexrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=$1 AND c.relname=$2 ORDER BY ix.relname LIMIT 65`, Args: []interface{}{ns.Schema, table.Name}}, 65)
	if err != nil {
		return nil, err
	}
	constraints, err := ExecuteRows(ctx, tx, Statement{SQL: `SELECT k.conname::text AS name,k.contype::text AS type,k.convalidated AS validated,k.condeferrable AS "deferrable",
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY v.ord) FROM pg_catalog.unnest(k.conkey) WITH ORDINALITY AS v(attnum,ord)
 JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=v.attnum) AS columns,
 CASE WHEN rn.nspname=n.nspname THEN rc.relname::text ELSE NULL END AS reference_table,
 CASE WHEN rn.nspname=n.nspname THEN (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY v.ord) FROM pg_catalog.unnest(k.confkey) WITH ORDINALITY AS v(attnum,ord)
 JOIN pg_catalog.pg_attribute a ON a.attrelid=rc.oid AND a.attnum=v.attnum) ELSE NULL END AS reference_columns,
 CASE WHEN k.contype='f' THEN CASE k.confdeltype WHEN 'a' THEN 'no_action' WHEN 'r' THEN 'restrict' WHEN 'c' THEN 'cascade' WHEN 'n' THEN 'set_null' WHEN 'd' THEN 'set_default' ELSE NULL END ELSE NULL END AS on_delete,
 CASE WHEN k.contype='f' THEN CASE k.confupdtype WHEN 'a' THEN 'no_action' WHEN 'r' THEN 'restrict' WHEN 'c' THEN 'cascade' WHEN 'n' THEN 'set_null' WHEN 'd' THEN 'set_default' ELSE NULL END ELSE NULL END AS on_update,
 COALESCE(rn.nspname<>n.nspname,false) AS external_reference
 FROM pg_catalog.pg_constraint k JOIN pg_catalog.pg_class c ON c.oid=k.conrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 LEFT JOIN pg_catalog.pg_class rc ON rc.oid=k.confrelid LEFT JOIN pg_catalog.pg_namespace rn ON rn.oid=rc.relnamespace
 WHERE n.nspname=$1 AND c.relname=$2 ORDER BY k.conname LIMIT 65`, Args: []interface{}{ns.Schema, table.Name}}, 65)
	if err != nil {
		return nil, err
	}
	if len(indexes) > 64 || len(constraints) > 64 {
		return nil, ErrQuery
	}
	result := struct {
		Table
		Version     string                   `json:"schema_version"`
		Fingerprint string                   `json:"fingerprint"`
		Indexes     []map[string]interface{} `json:"indexes"`
		Constraints []map[string]interface{} `json:"constraints"`
	}{table, strconv.FormatInt(version, 10), fingerprint, indexes, constraints}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 200*1024 {
		return nil, ErrQuery
	}
	return encoded, nil
}

// Schema history exposes audit metadata only, not the migration definition
// (which may contain typed defaults) or migration connection identity.
func readSchemaHistory(ctx context.Context, tx *sql.Tx, ns Namespace, command Command) (json.RawMessage, error) {
	after, err := historyCursor(command.After)
	if err != nil {
		return nil, err
	}
	history, err := qualifiedRelation(ns, "_brain_schema_history")
	if err != nil {
		return nil, err
	}
	limit := command.pageLimit()
	rows, err := ExecuteRows(ctx, tx, Statement{SQL: "SELECT version,migration_id,before_fingerprint,after_fingerprint,applied_at FROM " + history + " WHERE table_name=$1 AND version>$2 ORDER BY version LIMIT $3", Args: []interface{}{command.Table, after, limit + 1}}, limit+1)
	if err != nil {
		return nil, err
	}
	return pageResult(command.Table, rows, limit, "version")
}
