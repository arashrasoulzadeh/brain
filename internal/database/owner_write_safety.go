package database

import (
	"context"
	"database/sql"
)

// Owner-facing writes must not become an oracle for hidden unique keys or
// foreign rows, or cascade to another owner's records. Until relationship-
// aware policies exist, reject those schemas instead of weakening RLS.
// Unexpected user triggers and inheritance are also rejected.
func verifyOwnerWriteSafety(ctx context.Context, tx *sql.Tx, ns Namespace, name string) error {
	var safe bool
	err := tx.QueryRowContext(ctx, `SELECT NOT c.relispartition
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_inherits i WHERE i.inhrelid=c.oid OR i.inhparent=c.oid)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.contype='f' AND (k.conrelid=c.oid OR k.confrelid=c.oid))
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=c.oid AND k.contype='x')
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_index i WHERE i.indrelid=c.oid AND i.indisunique AND NOT i.indisprimary)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal AND t.tgname NOT IN ('_brain_record_version','_brain_capture'))
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND c.relkind='r'`, ns.Schema, name).Scan(&safe)
	if err != nil || !safe {
		return ErrSchemaDrift
	}
	return nil
}
