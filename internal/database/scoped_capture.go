package database

// Provision the new capture function separately from the legacy one. Existing
// tables retain their registered trigger fingerprints until a reviewed
// migration switches the trigger to this immutable version of the function.
func scopedCaptureProvisionPlan(ns Namespace, projectID string) ([]string, error) {
	names, err := Names(projectID)
	if err != nil || names != ns {
		return nil, ErrScopeRequired
	}
	outbox, err := qualifiedRelation(ns, "_brain_outbox")
	if err != nil {
		return nil, err
	}
	registry, err := qualifiedRelation(ns, "_brain_schema_registry")
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(ns, "_brain_capture_scoped_v1")
	if err != nil {
		return nil, err
	}
	// projectID is already validated as an ASCII identifier by Names.
	return []string{
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS scope_revision BIGINT CHECK (scope_revision>=0)",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS scope_fingerprint TEXT CHECK (pg_catalog.length(scope_fingerprint)=64)",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS scope_old JSONB CHECK (pg_catalog.octet_length(scope_old::text)<=512)",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS scope_new JSONB CHECK (pg_catalog.octet_length(scope_new::text)<=512)",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS async_source BOOLEAN NOT NULL DEFAULT false",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS trigger_fields JSONB CHECK (trigger_fields IS NULL OR pg_catalog.octet_length(trigger_fields::text)<=4096)",
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $brain$
DECLARE
 exposure jsonb;
 revision bigint;
 fingerprint text;
 scope_mode text;
 owner_column text;
 owner_value text;
 scope_value jsonb;
 old_scope jsonb;
 new_scope jsonb;
 is_async boolean;
 row_payload jsonb;
 side integer;
BEGIN
 IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_WHEN <> 'AFTER' OR TG_LEVEL <> 'ROW' OR TG_OP NOT IN ('INSERT','UPDATE','DELETE') THEN
   RAISE EXCEPTION 'invalid scoped capture source';
 END IF;
 SELECT version, r.fingerprint, read_exposure INTO revision, fingerprint, exposure
 FROM ` + registry + ` AS r WHERE r.table_name=TG_TABLE_NAME;
 IF NOT FOUND THEN
   RAISE EXCEPTION 'missing scoped capture registration';
 END IF;
 scope_mode := exposure->>'mode';
 IF scope_mode IS NULL OR scope_mode NOT IN ('private','public','authenticated','owner') THEN
   RAISE EXCEPTION 'invalid scoped capture policy';
 END IF;
 is_async := (pg_catalog.current_setting('brain.async_function_origin', true) = '1');
 FOR side IN 1..2 LOOP
   IF (side=1 AND TG_OP='INSERT') OR (side=2 AND TG_OP='DELETE') THEN
     CONTINUE;
   END IF;
   scope_value := pg_catalog.jsonb_build_object('mode',scope_mode);
   IF scope_mode='owner' THEN
     owner_column := exposure->>'owner_column';
     IF owner_column IS NULL THEN
       RAISE EXCEPTION 'missing capture owner column';
     END IF;
     IF side=1 THEN
       owner_value := pg_catalog.to_jsonb(OLD)->>owner_column;
     ELSE
       owner_value := pg_catalog.to_jsonb(NEW)->>owner_column;
     END IF;
     -- Only valid project-scoped user identities become audience hints.
     IF owner_value IS NOT NULL AND pg_catalog.octet_length(owner_value)<=384
       AND pg_catalog.starts_with(owner_value,'` + projectID + `:')
       AND pg_catalog.substr(owner_value,pg_catalog.length('` + projectID + `:')+1) ~ '^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$' THEN
       scope_value := pg_catalog.jsonb_build_object('mode','owner','owner',owner_value);
     ELSE
       scope_value := pg_catalog.jsonb_build_object('mode','private');
     END IF;
   END IF;
   IF side=1 THEN
     old_scope := scope_value;
   ELSE
     new_scope := scope_value;
   END IF;
 END LOOP;
 IF NOT is_async THEN
   IF TG_OP='DELETE' THEN
     row_payload := pg_catalog.to_jsonb(OLD);
   ELSE
     row_payload := pg_catalog.to_jsonb(NEW);
   END IF;
   IF row_payload IS NOT NULL AND pg_catalog.octet_length(row_payload::text) > 4096 THEN
     row_payload := NULL;
   END IF;
 ELSE
   row_payload := NULL;
 END IF;
 IF TG_OP='DELETE' THEN
   INSERT INTO ` + outbox + ` (table_name,operation,record_id,record_version,scope_revision,scope_fingerprint,scope_old,scope_new,async_source,trigger_fields)
   VALUES (TG_TABLE_NAME,TG_OP,OLD.id,OLD._brain_version,revision,fingerprint,old_scope,new_scope,is_async,row_payload);
 ELSE
   INSERT INTO ` + outbox + ` (table_name,operation,record_id,record_version,scope_revision,scope_fingerprint,scope_old,scope_new,async_source,trigger_fields)
   VALUES (TG_TABLE_NAME,TG_OP,NEW.id,NEW._brain_version,revision,fingerprint,old_scope,new_scope,is_async,row_payload);
 END IF;
 RETURN NULL;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC",
	}, nil
}
