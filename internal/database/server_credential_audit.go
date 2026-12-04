package database

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

// serverCredentialAuditPlan installs an owner-controlled, append-only
// lifecycle audit. The trigger runs inside the credential transaction,
// so failed authorization or rollback cannot leave a successful audit event.
// Only non-secret identifiers, generation and action are captured.
func serverCredentialAuditPlan(ns Namespace) ([]string, error) {
	credentials, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return nil, err
	}
	audit, err := qualifiedRelation(ns, "_brain_server_credential_audit")
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(ns, "_brain_capture_server_credential_audit")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	writer, err := QuoteIdentifier(ns.Writer)
	if err != nil {
		return nil, err
	}
	return []string{
		"CREATE TABLE IF NOT EXISTS " + audit + ` (
sequence BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
credential_id TEXT NOT NULL CHECK (credential_id ~ '^[0-9a-f]{32}$'),
generation BIGINT NOT NULL CHECK (generation>0),
action TEXT NOT NULL CHECK (action IN ('issue','rotate','revoke')),
occurred_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"REVOKE ALL ON " + audit + " FROM PUBLIC, " + runtime + ", " + writer,
		"CREATE INDEX IF NOT EXISTS _brain_credential_audit_id ON " + audit + " (credential_id,sequence)",
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $brain$
BEGIN
  IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_TABLE_NAME <> '_brain_server_credentials' THEN
    RAISE EXCEPTION 'invalid credential audit source';
  END IF;
  IF TG_OP = 'INSERT' THEN
    INSERT INTO ` + audit + ` (credential_id,generation,action) VALUES (NEW.id,NEW.generation,'issue');
  ELSIF TG_OP = 'UPDATE' THEN
    IF NOT OLD.revoked AND NEW.revoked THEN
      INSERT INTO ` + audit + ` (credential_id,generation,action) VALUES (NEW.id,NEW.generation,'revoke');
    ELSIF OLD.generation <> NEW.generation THEN
      INSERT INTO ` + audit + ` (credential_id,generation,action) VALUES (NEW.id,NEW.generation,'rotate');
    END IF;
  END IF;
  RETURN NULL;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC, " + runtime + ", " + writer,
		"DROP TRIGGER IF EXISTS _brain_credential_audit ON " + credentials,
		"CREATE TRIGGER _brain_credential_audit AFTER INSERT OR UPDATE ON " + credentials + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
	}, nil
}

// ServerCredentialAuditEvent exposes only non-secret lifecycle metadata.
// Decimal string sequences and generations preserve int64 values on JSON
// consumers without requiring floating-point conversion.
type ServerCredentialAuditEvent struct {
	Sequence     string    `json:"sequence"`
	CredentialID string    `json:"credential_id"`
	Generation   string    `json:"generation"`
	Action       string    `json:"action"`
	OccurredAt   time.Time `json:"occurred_at"`
}

type ServerCredentialAuditPage struct {
	Events []ServerCredentialAuditEvent `json:"events"`
	Next   string                       `json:"next"`
	More   bool                         `json:"more"`
}

// ReviewServerCredentialAudit is an offline, migration-owner operation.
// The exclusive project lock waits for in-flight credential transactions,
// preventing a lower sequence from becoming visible after the cursor has
// advanced. No bearer, digest, scope, or receipt body is selected.
func ReviewServerCredentialAudit(ctx context.Context, migration *sql.DB, projectID, credentialID string, after int64, limit int) (ServerCredentialAuditPage, error) {
	if !validCredentialHex(credentialID, 16) || after < 0 || limit < 1 || limit > 100 {
		return ServerCredentialAuditPage{}, ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return ServerCredentialAuditPage{}, err
	}
	defer tx.Rollback()
	audit, err := qualifiedRelation(ns, "_brain_server_credential_audit")
	if err != nil {
		return ServerCredentialAuditPage{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT sequence,credential_id,generation,action,occurred_at FROM "+audit+" WHERE credential_id=$1 AND sequence>$2 ORDER BY sequence LIMIT $3", credentialID, after, limit+1)
	if err != nil {
		return ServerCredentialAuditPage{}, ErrUnavailable
	}
	defer rows.Close()
	page := ServerCredentialAuditPage{Events: make([]ServerCredentialAuditEvent, 0, limit), Next: strconv.FormatInt(after, 10)}
	for rows.Next() {
		var event ServerCredentialAuditEvent
		var sequence, generation int64
		if err := rows.Scan(&sequence, &event.CredentialID, &generation, &event.Action, &event.OccurredAt); err != nil {
			return ServerCredentialAuditPage{}, ErrUnavailable
		}
		if len(page.Events) == limit {
			page.More = true
			break
		}
		event.Sequence = strconv.FormatInt(sequence, 10)
		event.Generation = strconv.FormatInt(generation, 10)
		event.OccurredAt = event.OccurredAt.UTC()
		page.Events = append(page.Events, event)
		page.Next = event.Sequence
	}
	if err := rows.Err(); err != nil {
		return ServerCredentialAuditPage{}, ErrUnavailable
	}
	if err := rows.Close(); err != nil {
		return ServerCredentialAuditPage{}, ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return ServerCredentialAuditPage{}, ErrUnavailable
	}
	return page, nil
}
