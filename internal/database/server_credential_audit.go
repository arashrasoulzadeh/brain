package database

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
