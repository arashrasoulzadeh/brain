package database

import (
	"context"
	"database/sql"
	"errors"

	"brain/internal/project"
)

func declaredModelSeedPlan(ns Namespace) ([]string, error) {
	seed, err := qualifiedRelation(ns, "_brain_model_seed")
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
		"CREATE TABLE IF NOT EXISTS " + seed + ` (project_id TEXT NOT NULL,plugin_id TEXT NOT NULL,model_name TEXT NOT NULL,
schema_version BIGINT NOT NULL CHECK (schema_version>0),source_digest TEXT NOT NULL CHECK (source_digest ~ '^[0-9a-f]{64}$'),
record_count INTEGER NOT NULL CHECK (record_count>=0),
PRIMARY KEY(project_id,plugin_id,model_name))`,
		"ALTER TABLE " + seed + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + seed + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_model_seed_host ON " + seed,
		"CREATE POLICY _brain_model_seed_host ON " + seed + " TO " + runtime + " USING (" + scope + ") WITH CHECK (" + scope + ")",
		"REVOKE ALL ON " + seed + " FROM PUBLIC, " + runtime + ", " + writer,
		"GRANT SELECT, INSERT ON " + seed + " TO " + runtime,
		"GRANT UPDATE (schema_version,source_digest,record_count) ON " + seed + " TO " + runtime,
	}, nil
}

func modelSeedScope(ctx context.Context, tx *sql.Tx, pluginID, model string, exclusive bool) (string, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok {
		return "", ErrScopeRequired
	}
	ns, err := Names(caller.ProjectID)
	if err != nil {
		return "", err
	}
	seed, err := qualifiedRelation(ns, "_brain_model_seed")
	if err != nil {
		return "", err
	}
	key := "brain:model:" + caller.ProjectID + ":" + pluginID + ":" + model
	statement := "SELECT pg_catalog.pg_advisory_xact_lock_shared(pg_catalog.hashtextextended($1, 0))"
	if exclusive {
		statement = "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))"
	}
	if _, err := tx.ExecContext(ctx, statement, key); err != nil {
		return "", err
	}
	return seed, nil
}

// WithinSeededProjectModel admits only explicitly initialized model storage.
// A missing seed is not an empty model; a different version needs migration.
func (s *Store) WithinSeededProjectModel(ctx context.Context, expected ProjectPolicySnapshot, pluginID, model string, schemaVersion int, authorize func(ProjectPolicySnapshot) error, work func(context.Context, *sql.Tx, string) error) error {
	if schemaVersion < 1 || work == nil {
		return ErrQuery
	}
	return s.WithinProjectModel(ctx, expected, pluginID, model, authorize, func(ctx context.Context, tx *sql.Tx, table string) error {
		seed, err := modelSeedScope(ctx, tx, pluginID, model, false)
		if err != nil {
			return err
		}
		caller, _ := project.CallerFromContext(ctx)
		var version int
		err = tx.QueryRowContext(ctx, "SELECT schema_version FROM "+seed+" WHERE project_id=$1 AND plugin_id=$2 AND model_name=$3", caller.ProjectID, pluginID, model).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && version != schemaVersion) {
			return ErrSnapshotConflict
		}
		if err != nil {
			return err
		}
		return work(ctx, tx, table)
	})
}

// SeedProjectModel serializes initialization per model and commits the import
// and immutable completion marker together. The trusted callback validates
// exact source/target readback on both first import and retry.
func (s *Store) SeedProjectModel(ctx context.Context, expected ProjectPolicySnapshot, pluginID, model string, schemaVersion int, digest string, count int, authorize func(ProjectPolicySnapshot) error, work func(context.Context, *sql.Tx, string, bool) error) (bool, error) {
	if schemaVersion < 1 || !validCredentialHex(digest, 32) || count < 0 || count > 4096 || work == nil {
		return false, ErrQuery
	}
	var reused bool
	err := s.WithinProjectModel(ctx, expected, pluginID, model, authorize, func(ctx context.Context, tx *sql.Tx, table string) error {
		seed, err := modelSeedScope(ctx, tx, pluginID, model, true)
		if err != nil {
			return err
		}
		caller, _ := project.CallerFromContext(ctx)
		var version, records int
		var source string
		err = tx.QueryRowContext(ctx, "SELECT schema_version,source_digest,record_count FROM "+seed+" WHERE project_id=$1 AND plugin_id=$2 AND model_name=$3", caller.ProjectID, pluginID, model).Scan(&version, &source, &records)
		if err == nil {
			if version != schemaVersion || source != digest || records != count {
				return ErrSnapshotConflict
			}
			reused = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		} else {
			var existing int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&existing); err != nil {
				return err
			}
			if existing != 0 {
				return ErrSnapshotConflict
			}
		}
		if err := work(ctx, tx, table, reused); err != nil {
			return err
		}
		if reused {
			return nil
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO "+seed+" (project_id,plugin_id,model_name,schema_version,source_digest,record_count) VALUES ($1,$2,$3,$4,$5,$6)", caller.ProjectID, pluginID, model, schemaVersion, digest, count)
		return err
	})
	if err != nil {
		return false, err
	}
	return reused, nil
}
