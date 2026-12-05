package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
)

// SchemaFingerprint fingerprints the PostgreSQL catalog, not user data. It is
// cluster-local (including object identity), and must be obtained under the
// fixed pg_catalog search path by trusted host or migration code.
func SchemaFingerprint(ctx context.Context, tx *sql.Tx, ns Namespace, name string) (string, error) {
	if _, err := schemaObjectName(name); err != nil {
		return "", err
	}
	var encoded string
	err := tx.QueryRowContext(ctx, `SELECT pg_catalog.jsonb_build_object(
 'table', pg_catalog.jsonb_build_array(c.oid, c.relname, c.relkind, c.relpersistence, c.relowner, c.relrowsecurity, c.relforcerowsecurity, c.relacl::text, c.reloptions, c.relispartition, c.relreplident),
 'columns', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(a.attnum,a.attname,a.atttypid,a.atttypmod,a.attnotnull,a.attidentity,a.attgenerated,a.attcollation,a.attacl::text,pg_catalog.pg_get_expr(d.adbin,d.adrelid)) ORDER BY a.attnum)
   FROM pg_catalog.pg_attribute a LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
   WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
 'constraints', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(k.conname,k.contype,k.convalidated,k.condeferrable,k.condeferred,pg_catalog.pg_get_constraintdef(k.oid)) ORDER BY k.conname,k.oid)
   FROM pg_catalog.pg_constraint k WHERE k.conrelid=c.oid),
 'indexes', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(ix.relname,i.indisvalid,i.indisready,i.indisunique,i.indisprimary,pg_catalog.pg_get_indexdef(i.indexrelid)) ORDER BY ix.relname)
   FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class ix ON ix.oid=i.indexrelid WHERE i.indrelid=c.oid),
 'policies', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(p.polname,p.polcmd,p.polpermissive,p.polroles,pg_catalog.pg_get_expr(p.polqual,p.polrelid),pg_catalog.pg_get_expr(p.polwithcheck,p.polrelid)) ORDER BY p.polname)
   FROM pg_catalog.pg_policy p WHERE p.polrelid=c.oid),
 'triggers', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(t.tgname,t.tgenabled,pg_catalog.pg_get_triggerdef(t.oid),f.proowner,f.prosecdef,f.proconfig,f.proacl::text,pg_catalog.pg_get_functiondef(f.oid)) ORDER BY t.tgname)
   FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc f ON f.oid=t.tgfoid WHERE t.tgrelid=c.oid AND NOT t.tgisinternal),
 'inheritance', (SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_array(i.inhrelid,i.inhparent,i.inhseqno) ORDER BY i.inhrelid,i.inhparent,i.inhseqno)
   FROM pg_catalog.pg_inherits i WHERE i.inhrelid=c.oid OR i.inhparent=c.oid)
)::text FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND c.relkind='r' AND pg_catalog.pg_get_userbyid(c.relowner)=$3`, ns.Schema, name, ns.Owner).Scan(&encoded)
	if err != nil {
		return "", ErrSchemaDrift
	}
	digest := sha256.Sum256([]byte(encoded))
	return hex.EncodeToString(digest[:]), nil
}

func schemaRegistryPlan(ns Namespace) ([]string, error) {
	registry, err := qualifiedRelation(ns, "_brain_schema_registry")
	if err != nil {
		return nil, err
	}
	history, err := qualifiedRelation(ns, "_brain_schema_history")
	if err != nil {
		return nil, err
	}
	audit, err := qualifiedRelation(ns, "_brain_schema_audit")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	return []string{
		"CREATE TABLE IF NOT EXISTS " + registry + ` (table_name TEXT PRIMARY KEY, version BIGINT NOT NULL CHECK (version>=0), fingerprint TEXT NOT NULL CHECK (length(fingerprint)=64))`,
		"ALTER TABLE " + registry + ` ADD COLUMN IF NOT EXISTS read_exposure JSONB NOT NULL DEFAULT '{"mode":"private"}'::jsonb`,
		"ALTER TABLE " + registry + ` ADD COLUMN IF NOT EXISTS exposure_suspended BOOLEAN NOT NULL DEFAULT FALSE`,
		"ALTER TABLE " + registry + ` ADD COLUMN IF NOT EXISTS suspended_exposure JSONB`,
		"CREATE TABLE IF NOT EXISTS " + history + ` (table_name TEXT NOT NULL, version BIGINT NOT NULL CHECK (version>0), migration_id TEXT NOT NULL UNIQUE, digest TEXT NOT NULL, before_fingerprint TEXT NOT NULL, after_fingerprint TEXT NOT NULL, definition JSONB NOT NULL, applied_by TEXT NOT NULL DEFAULT session_user, applied_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(), PRIMARY KEY(table_name,version))`,
		"CREATE TABLE IF NOT EXISTS " + audit + ` (seq BIGSERIAL PRIMARY KEY, table_name TEXT NOT NULL, migration_id TEXT NOT NULL, action TEXT NOT NULL, destructive BOOLEAN NOT NULL, operator_id TEXT NOT NULL, auth_at TIMESTAMPTZ, backup_id TEXT NOT NULL DEFAULT '', backup_digest TEXT NOT NULL DEFAULT '', dependencies JSONB NOT NULL DEFAULT '[]'::jsonb, outcome TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '', recorded_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"REVOKE ALL ON " + registry + ", " + history + ", " + audit + " FROM PUBLIC, " + runtime,
		"GRANT SELECT ON " + registry + " TO " + runtime,
		"ALTER TABLE " + history + " ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_history_operator ON " + history,
		"CREATE POLICY _brain_history_operator ON " + history + " FOR SELECT TO " + runtime + " USING (pg_catalog.current_setting('brain.actor_id',true) LIKE 'operator:%')",
		"GRANT SELECT (table_name,version,migration_id,before_fingerprint,after_fingerprint,applied_at) ON " + history + " TO " + runtime,
	}, nil
}

func registeredFingerprint(ctx context.Context, tx *sql.Tx, ns Namespace, name string) (int64, string, error) {
	registry, err := qualifiedRelation(ns, "_brain_schema_registry")
	if err != nil {
		return 0, "", err
	}
	var version int64
	var fingerprint string
	if err := tx.QueryRowContext(ctx, "SELECT version,fingerprint FROM "+registry+" WHERE table_name=$1", name).Scan(&version, &fingerprint); err != nil {
		return 0, "", ErrSchemaDrift
	}
	if !validFingerprint(fingerprint) || version < 0 {
		return 0, "", ErrSchemaDrift
	}
	return version, fingerprint, nil
}

func verifyFingerprint(ctx context.Context, tx *sql.Tx, ns Namespace, name string) error {
	_, saved, err := registeredFingerprint(ctx, tx, ns, name)
	if err != nil {
		return err
	}
	actual, err := SchemaFingerprint(ctx, tx, ns, name)
	if err != nil || actual != saved {
		return ErrSchemaDrift
	}
	return nil
}

func registerFingerprint(ctx context.Context, tx *sql.Tx, ns Namespace, name, expected string) error {
	if _, err := inspectCatalog(ctx, tx, ns, name); err != nil {
		return err
	}
	actual, err := SchemaFingerprint(ctx, tx, ns, name)
	if err != nil || (expected != "" && actual != expected) {
		return ErrSchemaDrift
	}
	registry, err := qualifiedRelation(ns, "_brain_schema_registry")
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO "+registry+" (table_name,version,fingerprint) VALUES ($1,0,$2)", name, actual)
	return err
}
