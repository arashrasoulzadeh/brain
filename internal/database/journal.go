package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
)

var (
	ErrIdempotency = errors.New("invalid or conflicting idempotency key")
	keyPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)
)

func journalPlan(namespace Namespace) ([]string, error) {
	retries, err := qualifiedRelation(namespace, "_brain_idempotency")
	if err != nil {
		return nil, err
	}
	outbox, err := qualifiedRelation(namespace, "_brain_outbox")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(namespace.Runtime)
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(namespace, "_brain_capture")
	if err != nil {
		return nil, err
	}
	return []string{
		"CREATE TABLE IF NOT EXISTS " + retries + ` (
actor_id TEXT NOT NULL, operation TEXT NOT NULL, resource TEXT NOT NULL, retry_key TEXT NOT NULL,
digest TEXT NOT NULL, response JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
PRIMARY KEY (actor_id, operation, resource, retry_key))`,
		"ALTER TABLE " + retries + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + retries + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_actor ON " + retries,
		"CREATE POLICY _brain_actor ON " + retries + " TO " + runtime +
			` USING (actor_id=pg_catalog.current_setting('brain.actor_id',true)) WITH CHECK (actor_id=pg_catalog.current_setting('brain.actor_id',true))`,
		"DROP POLICY IF EXISTS _brain_credential_receipt_scope ON " + retries,
		"CREATE POLICY _brain_credential_receipt_scope ON " + retries + " AS RESTRICTIVE FOR ALL TO " + runtime +
			` USING (operation<>'credential.write.v1' OR (actor_id='` + ServerCredentialPrincipal + `' AND resource=pg_catalog.current_setting('brain.credential_receipt_id',true)))` +
			` WITH CHECK (operation<>'credential.write.v1' OR (actor_id='` + ServerCredentialPrincipal + `' AND resource=pg_catalog.current_setting('brain.credential_receipt_id',true)))`,
		"REVOKE ALL ON " + retries + " FROM PUBLIC",
		"GRANT SELECT, INSERT ON " + retries + " TO " + runtime,
		"CREATE TABLE IF NOT EXISTS " + outbox + ` (
sequence BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, table_name TEXT NOT NULL,
operation TEXT NOT NULL CHECK (operation IN ('INSERT','UPDATE','DELETE')), record_id UUID NOT NULL,
record_version BIGINT NOT NULL, occurred_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"ALTER TABLE " + outbox + " ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_operator ON " + outbox,
		"CREATE POLICY _brain_operator ON " + outbox + " FOR SELECT TO " + runtime +
			` USING (pg_catalog.current_setting('brain.actor_id',true) LIKE 'operator:%')`,
		"REVOKE ALL ON " + outbox + " FROM PUBLIC",
		"GRANT SELECT ON " + outbox + " TO " + runtime,
		"CREATE INDEX IF NOT EXISTS _brain_outbox_table_sequence ON " + outbox + " (table_name,sequence)",
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $brain$
BEGIN
  IF TG_TABLE_SCHEMA <> '` + namespace.Schema + `' THEN
    RAISE EXCEPTION 'invalid capture source';
  END IF;
  IF TG_OP = 'DELETE' THEN
    INSERT INTO ` + outbox + ` (table_name,operation,record_id,record_version) VALUES (TG_TABLE_NAME,TG_OP,OLD.id,OLD._brain_version);
  ELSE
    INSERT INTO ` + outbox + ` (table_name,operation,record_id,record_version) VALUES (TG_TABLE_NAME,TG_OP,NEW.id,NEW._brain_version);
  END IF;
  RETURN NULL;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC",
	}, nil
}

// ReplayWrite binds a retry to the trusted actor, operation, resource and
// request digest. The response and effect commit in the same SQL transaction.
func ReplayWrite(ctx context.Context, tx *sql.Tx, namespace Namespace, actor, operation, resource, key, digest string, work func() (json.RawMessage, error)) (json.RawMessage, error) {
	if !keyPattern.MatchString(key) || len(digest) != 64 || actor == "" || operation == "" || resource == "" || work == nil {
		return nil, ErrIdempotency
	}
	table, err := qualifiedRelation(namespace, "_brain_idempotency")
	if err != nil {
		return nil, err
	}
	// The lock is only a concurrency optimization; the unique constraint and
	// digest comparison remain the authoritative retry boundary.
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))`, namespace.Schema+":"+actor+":"+operation+":"+resource+":"+key); err != nil {
		return nil, err
	}
	var savedDigest string
	var saved []byte
	err = tx.QueryRowContext(ctx, "SELECT digest,response FROM "+table+" WHERE actor_id=$1 AND operation=$2 AND resource=$3 AND retry_key=$4", actor, operation, resource, key).Scan(&savedDigest, &saved)
	if err == nil {
		if digest != savedDigest || !json.Valid(saved) {
			return nil, ErrIdempotency
		}
		return json.RawMessage(saved), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	result, err := work()
	if err != nil {
		return nil, err
	}
	if !json.Valid(result) || len(result) > 200*1024 {
		return nil, ErrQuery
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+" (actor_id,operation,resource,retry_key,digest,response) VALUES ($1,$2,$3,$4,$5,$6::jsonb)", actor, operation, resource, key, digest, string(result)); err != nil {
		return nil, err
	}
	return result, nil
}

func ReadChanges(ctx context.Context, tx *sql.Tx, namespace Namespace, table string, after int64, limit int) ([]map[string]interface{}, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return nil, ErrQuery
	}
	if _, err := QuoteIdentifier(table); err != nil {
		return nil, err
	}
	outbox, err := qualifiedRelation(namespace, "_brain_outbox")
	if err != nil {
		return nil, err
	}
	return ExecuteRows(ctx, tx, Statement{
		SQL:  "SELECT sequence,table_name,operation,record_id,record_version,occurred_at,delivery_state,attempts,failure_code FROM " + outbox + " WHERE table_name=$1 AND sequence>$2 ORDER BY sequence LIMIT $3",
		Args: []interface{}{table, after, limit + 1},
	}, limit+1)
}
