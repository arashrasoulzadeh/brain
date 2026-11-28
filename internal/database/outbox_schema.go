package database

// Delivery state lives on the existing journal. Pre-delivery history is
// explicitly historical: old rows lack authorization scopes and cannot be
// replayed as function triggers during an upgrade.
func outboxDeliveryPlan(ns Namespace) ([]string, error) {
	outbox, err := qualifiedRelation(ns, "_brain_outbox")
	if err != nil {
		return nil, err
	}
	budget, err := qualifiedRelation(ns, "_brain_outbox_budget")
	if err != nil {
		return nil, err
	}
	reserve, err := qualifiedRelation(ns, "_brain_outbox_reserve")
	if err != nil {
		return nil, err
	}
	release, err := qualifiedRelation(ns, "_brain_outbox_release")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	return []string{
		"ALTER TABLE " + outbox + ` ADD COLUMN IF NOT EXISTS delivery_state TEXT NOT NULL DEFAULT 'historical' CHECK (delivery_state IN ('historical','pending','leased','delivered','dead'))`,
		"ALTER TABLE " + outbox + " ALTER COLUMN delivery_state SET DEFAULT 'pending'",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 8)",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp()",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS lease_token UUID",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS lease_until TIMESTAMPTZ",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS finished_at TIMESTAMPTZ",
		"ALTER TABLE " + outbox + " ADD COLUMN IF NOT EXISTS failure_code TEXT",
		"CREATE INDEX IF NOT EXISTS _brain_outbox_pending ON " + outbox + " (next_attempt_at,sequence) WHERE delivery_state='pending'",
		"CREATE INDEX IF NOT EXISTS _brain_outbox_leased ON " + outbox + " (lease_until,sequence) WHERE delivery_state='leased'",
		"CREATE INDEX IF NOT EXISTS _brain_outbox_finished ON " + outbox + " (finished_at,sequence) WHERE delivery_state='delivered'",
		"CREATE TABLE IF NOT EXISTS " + budget + " (singleton BOOLEAN PRIMARY KEY CHECK (singleton), outstanding INTEGER NOT NULL CHECK (outstanding BETWEEN 0 AND 10000))",
		"ALTER TABLE " + budget + " ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT false",
		"INSERT INTO " + budget + " (singleton,outstanding) SELECT true,pg_catalog.count(*)::integer FROM " + outbox + " WHERE delivery_state IN ('pending','leased') ON CONFLICT (singleton) DO NOTHING",
		"REVOKE ALL ON " + budget + " FROM PUBLIC, " + runtime,
		"GRANT SELECT (singleton,enabled) ON " + budget + " TO " + runtime,
		"CREATE OR REPLACE FUNCTION " + reserve + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $brain$
BEGIN
 IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_TABLE_NAME <> '_brain_outbox' OR NEW.delivery_state <> 'pending' THEN
   RAISE EXCEPTION 'invalid delivery source';
 END IF;
 IF EXISTS (SELECT 1 FROM ` + budget + ` WHERE singleton AND NOT enabled) THEN
   NEW.delivery_state := 'historical';
   RETURN NEW;
 END IF;
 UPDATE ` + budget + ` SET outstanding=outstanding+1 WHERE singleton AND enabled AND outstanding<10000;
 IF NOT FOUND THEN
   RAISE EXCEPTION 'database delivery capacity exhausted' USING ERRCODE='53400';
 END IF;
 RETURN NEW;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + reserve + "() FROM PUBLIC",
		"DROP TRIGGER IF EXISTS _brain_outbox_reserve ON " + outbox,
		"CREATE TRIGGER _brain_outbox_reserve BEFORE INSERT ON " + outbox + " FOR EACH ROW EXECUTE FUNCTION " + reserve + "()",
		"CREATE OR REPLACE FUNCTION " + release + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $brain$
BEGIN
 IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_TABLE_NAME <> '_brain_outbox' THEN
   RAISE EXCEPTION 'invalid delivery source';
 END IF;
 IF TG_OP='DELETE' THEN
   IF OLD.delivery_state <> 'delivered' THEN
     RAISE EXCEPTION 'only acknowledged delivery may be purged';
   END IF;
   RETURN OLD;
 END IF;
 IF OLD.delivery_state IN ('pending','leased') AND NEW.delivery_state IN ('delivered','dead') THEN
   UPDATE ` + budget + ` SET outstanding=outstanding-1 WHERE singleton AND outstanding>0;
   IF NOT FOUND THEN
     RAISE EXCEPTION 'invalid delivery budget';
   END IF;
 ELSIF OLD.delivery_state NOT IN ('pending','leased') AND NEW.delivery_state IN ('pending','leased') THEN
   RAISE EXCEPTION 'terminal delivery cannot be reopened';
 END IF;
 RETURN NULL;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + release + "() FROM PUBLIC",
		"DROP TRIGGER IF EXISTS _brain_outbox_release ON " + outbox,
		"CREATE TRIGGER _brain_outbox_release AFTER UPDATE OF delivery_state ON " + outbox + " FOR EACH ROW EXECUTE FUNCTION " + release + "()",
		"DROP TRIGGER IF EXISTS _brain_outbox_purge ON " + outbox,
		"CREATE TRIGGER _brain_outbox_purge BEFORE DELETE ON " + outbox + " FOR EACH ROW EXECUTE FUNCTION " + release + "()",
		"DROP POLICY IF EXISTS _brain_delivery ON " + outbox,
		"CREATE POLICY _brain_delivery ON " + outbox + " TO " + runtime + ` USING (pg_catalog.current_setting('brain.actor_id',true)='system:database-delivery') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='system:database-delivery')`,
		"GRANT UPDATE (delivery_state,attempts,next_attempt_at,lease_token,lease_until,finished_at,failure_code), DELETE ON " + outbox + " TO " + runtime,
	}, nil
}
