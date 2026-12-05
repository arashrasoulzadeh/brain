package database

// serverCredentialTransitionPlan independently protects credential tombstones
// and generation changes from malformed writes using the scoped runtime role.
// The schema owner installs the trigger and retains offline DDL authority.
// Superuser diagnostics are outside this trust boundary.
func serverCredentialTransitionPlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(ns, "_brain_validate_credential_transition")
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
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog AS $brain$
BEGIN
  IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_TABLE_NAME <> '_brain_server_credentials' THEN
    RAISE EXCEPTION 'invalid credential transition source';
  END IF;
  IF current_user NOT IN ('` + ns.Runtime + `','` + ns.Owner + `') THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'INSERT' THEN
    IF NEW.generation = 1 AND NOT NEW.revoked
       AND NEW.expires_at > pg_catalog.clock_timestamp()
       AND NEW.expires_at <= pg_catalog.clock_timestamp()+interval '90 days' THEN
      RETURN NEW;
    END IF;
  ELSIF TG_OP = 'UPDATE' THEN
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.scope IS DISTINCT FROM OLD.scope THEN
      RAISE EXCEPTION 'immutable credential identity or scope' USING ERRCODE='23514';
    END IF;
    IF NEW IS NOT DISTINCT FROM OLD THEN
      RETURN NEW;
    END IF;
    IF NOT OLD.revoked THEN
      IF NEW.revoked AND NEW.generation=OLD.generation
         AND NEW.digest=OLD.digest AND NEW.expires_at=OLD.expires_at THEN
        RETURN NEW;
      END IF;
      IF NOT NEW.revoked AND OLD.expires_at>pg_catalog.clock_timestamp()
         AND NEW.generation=OLD.generation+1 AND NEW.digest<>OLD.digest
         AND NEW.expires_at>pg_catalog.clock_timestamp()
         AND NEW.expires_at<=pg_catalog.clock_timestamp()+interval '90 days' THEN
        RETURN NEW;
      END IF;
    END IF;
  END IF;
  RAISE EXCEPTION 'invalid credential lifecycle transition' USING ERRCODE='23514';
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC, " + runtime + ", " + writer,
		"DROP TRIGGER IF EXISTS _brain_credential_transition ON " + table,
		"CREATE TRIGGER _brain_credential_transition BEFORE INSERT OR UPDATE ON " + table + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
	}, nil
}
