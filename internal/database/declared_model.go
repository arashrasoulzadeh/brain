package database

import (
	"context"
	"database/sql"
	"regexp"

	"brain/internal/project"
)

const declaredModelPrincipal = "system:declared-model"

var declaredPluginPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var declaredModelPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)

func declaredModelPlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_model_records")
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
	scope := "pg_catalog.current_setting('brain.actor_id',true)='" + declaredModelPrincipal + "' AND project_id=pg_catalog.current_setting('brain.project_id',true) AND plugin_id=pg_catalog.current_setting('brain.model_plugin',true) AND model_name=pg_catalog.current_setting('brain.model_name',true)"
	return []string{
		"CREATE TABLE IF NOT EXISTS " + table + ` (
project_id TEXT NOT NULL, plugin_id TEXT NOT NULL CHECK (plugin_id ~ '^[A-Za-z0-9_-]{1,128}$'),
model_name TEXT NOT NULL CHECK (model_name ~ '^[A-Za-z][A-Za-z0-9_]{0,47}$'),
record_id TEXT COLLATE "C" NOT NULL CHECK (record_id ~ '^[A-Za-z0-9_-]{1,128}$'),
schema_version BIGINT NOT NULL CHECK (schema_version>0),
revision TEXT NOT NULL CHECK (revision ~ '^[0-9a-f]{32}$'),
state TEXT NOT NULL CHECK (state='' OR state ~ '^[A-Za-z][A-Za-z0-9_]{0,47}$'),
fields_json JSONB NOT NULL CHECK (jsonb_typeof(fields_json)='object' AND octet_length(fields_json::text)<=131072),
PRIMARY KEY(project_id,plugin_id,model_name,record_id))`,
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_model_host ON " + table,
		"CREATE POLICY _brain_model_host ON " + table + " TO " + runtime + " USING (" + scope + ") WITH CHECK (" + scope + ")",
		"REVOKE ALL ON " + table + " FROM PUBLIC, " + runtime + ", " + writer,
		"GRANT SELECT, INSERT, DELETE ON " + table + " TO " + runtime,
		"GRANT UPDATE (schema_version,revision,state,fields_json) ON " + table + " TO " + runtime,
	}, nil
}

// WithinProjectModel is the trusted host model-storage boundary. It pins the
// broker's project policy before acquiring a model scope and restores the
// original caller before commit. No application or worker supplies SQL.
func (s *Store) WithinProjectModel(ctx context.Context, expected ProjectPolicySnapshot, pluginID, model string, authorize func(ProjectPolicySnapshot) error, work func(context.Context, *sql.Tx, string) error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID == "" || caller.ActorID == declaredModelPrincipal || !declaredPluginPattern.MatchString(pluginID) || !declaredModelPattern.MatchString(model) || work == nil {
		return ErrScopeRequired
	}
	return s.WithinProjectPolicy(ctx, expected, authorize, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_model_records")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.actor_id',$1,true),pg_catalog.set_config('brain.model_plugin',$2,true),pg_catalog.set_config('brain.model_name',$3,true)`, declaredModelPrincipal, pluginID, model); err != nil {
			return err
		}
		if err := work(ctx, tx, table); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.actor_id',$1,true),pg_catalog.set_config('brain.model_plugin','',true),pg_catalog.set_config('brain.model_name','',true)`, caller.ActorID)
		return err
	})
}
