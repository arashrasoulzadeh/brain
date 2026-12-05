package database

// observationQueuePlan adds dormant project-local host storage. It is not
// a published table, and neither direct writers nor operator/user callers
// may read or mutate queued delivery envelopes.
func observationQueuePlan(ns Namespace) ([]string, error) {
	handoffs, err := qualifiedRelation(ns, "_brain_observation_handoffs")
	if err != nil {
		return nil, err
	}
	queue, err := qualifiedRelation(ns, "_brain_observation_queue")
	if err != nil {
		return nil, err
	}
	receipts, err := qualifiedRelation(ns, "_brain_observation_receipts")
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
	plan := []string{
		"CREATE TABLE IF NOT EXISTS " + handoffs + ` (
publisher TEXT NOT NULL, observation_id TEXT NOT NULL CHECK (observation_id ~ '^[0-9a-f]{64}$'),
digest TEXT NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
source_sequence BIGINT NOT NULL CHECK (source_sequence>=0),
created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
PRIMARY KEY (publisher, observation_id))`,
		"CREATE TABLE IF NOT EXISTS " + queue + ` (
publisher TEXT NOT NULL, observation_id TEXT NOT NULL,
target_plugin TEXT NOT NULL, target_version TEXT NOT NULL,
delivery_json TEXT NOT NULL CHECK (octet_length(delivery_json)<=131072 AND jsonb_typeof(delivery_json::jsonb)='object'),
attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
due_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
PRIMARY KEY (target_plugin,target_version,observation_id),
FOREIGN KEY (publisher,observation_id) REFERENCES ` + handoffs + " (publisher,observation_id))",
		"ALTER TABLE " + queue + " ADD COLUMN IF NOT EXISTS delivery_state TEXT NOT NULL DEFAULT 'pending' CHECK (delivery_state IN ('pending','leased','dead'))",
		"ALTER TABLE " + queue + " ADD COLUMN IF NOT EXISTS lease_token UUID",
		"ALTER TABLE " + queue + " ADD COLUMN IF NOT EXISTS lease_until TIMESTAMPTZ",
		"ALTER TABLE " + queue + " ADD COLUMN IF NOT EXISTS finished_at TIMESTAMPTZ",
		"ALTER TABLE " + queue + " ADD COLUMN IF NOT EXISTS failure_code TEXT",
		"ALTER TABLE " + queue + " DROP CONSTRAINT IF EXISTS _brain_observation_lease_consistency",
		"ALTER TABLE " + queue + " ADD CONSTRAINT _brain_observation_lease_consistency CHECK ((delivery_state='leased' AND lease_token IS NOT NULL AND lease_until IS NOT NULL) OR (delivery_state<>'leased' AND lease_token IS NULL AND lease_until IS NULL))",
		"CREATE INDEX IF NOT EXISTS _brain_observation_leased ON " + queue + " (lease_until,observation_id) WHERE delivery_state='leased'",
		"CREATE TABLE IF NOT EXISTS " + receipts + ` (
publisher TEXT NOT NULL, observation_id TEXT NOT NULL, target_plugin TEXT NOT NULL, target_version TEXT NOT NULL,
delivery_json TEXT NOT NULL CHECK (octet_length(delivery_json)<=131072 AND jsonb_typeof(delivery_json::jsonb)='object'),
delivered_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
PRIMARY KEY (target_plugin,target_version,observation_id))`,
		"CREATE INDEX IF NOT EXISTS _brain_observation_due ON " + queue + " (due_at,observation_id,target_plugin,target_version)",
		"CREATE INDEX IF NOT EXISTS _brain_observation_source ON " + queue + " (publisher,observation_id)",
	}
	for _, relation := range []string{handoffs, queue, receipts} {
		plan = append(plan,
			"ALTER TABLE "+relation+" ENABLE ROW LEVEL SECURITY",
			"ALTER TABLE "+relation+" FORCE ROW LEVEL SECURITY",
			"DROP POLICY IF EXISTS _brain_observation_host ON "+relation,
			"CREATE POLICY _brain_observation_host ON "+relation+" TO "+runtime+
				" USING (pg_catalog.current_setting('brain.actor_id',true)='"+ObservationQueuePrincipal+"') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='"+ObservationQueuePrincipal+"')",
			"REVOKE ALL ON "+relation+" FROM PUBLIC, "+runtime+", "+writer,
			"GRANT SELECT, INSERT ON "+relation+" TO "+runtime,
		)
	}
	plan = append(plan,
		"GRANT UPDATE (delivery_state,attempts,due_at,lease_token,lease_until,finished_at,failure_code), DELETE ON "+queue+" TO "+runtime,
		"GRANT DELETE ON "+handoffs+", "+receipts+" TO "+runtime,
	)
	return plan, nil
}
