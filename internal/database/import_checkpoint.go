package database

import (
	"context"
	"database/sql"
	"errors"
)

const LegacyImportPrincipal = "operator:legacy-import"

type ImportProgress struct {
	Source        string `json:"source"`
	Target        string `json:"target"`
	SourceDigest  string `json:"source_sha256"`
	MappingDigest string `json:"mapping_sha256"`
	SourceBytes   int64  `json:"source_bytes"`
	Fingerprint   string `json:"schema_fingerprint"`
	NextIndex     int    `json:"next_index"`
	Verified      bool   `json:"verified"`
}

func importCheckpointPlan(ns Namespace) ([]string, error) {
	progress, err := qualifiedRelation(ns, "_brain_import_progress")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	return []string{
		"CREATE TABLE IF NOT EXISTS " + progress + ` (
target_name TEXT PRIMARY KEY, source_name TEXT NOT NULL, source_digest TEXT NOT NULL, mapping_digest TEXT NOT NULL,
source_bytes BIGINT NOT NULL CHECK (source_bytes>=2), schema_fingerprint TEXT NOT NULL,
next_index INTEGER NOT NULL DEFAULT 0 CHECK (next_index BETWEEN 0 AND 1000000), verified BOOLEAN NOT NULL DEFAULT false,
updated_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"ALTER TABLE " + progress + " ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_import_read ON " + progress,
		"CREATE POLICY _brain_import_read ON " + progress + " FOR SELECT TO " + runtime + " USING (true)",
		"DROP POLICY IF EXISTS _brain_import_write ON " + progress,
		"CREATE POLICY _brain_import_write ON " + progress + " TO " + runtime + ` USING (pg_catalog.current_setting('brain.actor_id',true)='operator:legacy-import') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='operator:legacy-import')`,
		"REVOKE ALL ON " + progress + " FROM PUBLIC, " + runtime,
		"GRANT SELECT, INSERT, UPDATE (next_index,verified,updated_at) ON " + progress + " TO " + runtime,
	}, nil
}

// An incomplete import suspends ordinary application access to its target.
// The offline import principal alone can inspect the suspended target.
func verifyImportGate(ctx context.Context, tx *sql.Tx, ns Namespace, name string) error {
	progress, err := qualifiedRelation(ns, "_brain_import_progress")
	if err != nil {
		return err
	}
	var blocked bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+progress+" WHERE target_name=$1 AND NOT verified) AND COALESCE(pg_catalog.current_setting('brain.actor_id',true)<>$2,true)", name, LegacyImportPrincipal).Scan(&blocked)
	if err != nil || blocked {
		return ErrSchemaDrift
	}
	return nil
}

func readImportProgress(ctx context.Context, tx *sql.Tx, ns Namespace, target string) (ImportProgress, error) {
	table, err := qualifiedRelation(ns, "_brain_import_progress")
	if err != nil {
		return ImportProgress{}, err
	}
	result := ImportProgress{Target: target}
	err = tx.QueryRowContext(ctx, "SELECT source_name,source_digest,mapping_digest,source_bytes,schema_fingerprint,next_index,verified FROM "+table+" WHERE target_name=$1 FOR UPDATE", target).Scan(&result.Source, &result.SourceDigest, &result.MappingDigest, &result.SourceBytes, &result.Fingerprint, &result.NextIndex, &result.Verified)
	return result, err
}

func sameImport(left, right ImportProgress) bool {
	return left.Source == right.Source && left.Target == right.Target && left.SourceDigest == right.SourceDigest &&
		left.MappingDigest == right.MappingDigest && left.SourceBytes == right.SourceBytes && left.Fingerprint == right.Fingerprint
}

func beginImportProgress(ctx context.Context, tx *sql.Tx, ns Namespace, expected ImportProgress) (ImportProgress, error) {
	current, err := readImportProgress(ctx, tx, ns, expected.Target)
	if err == nil {
		if !sameImport(current, expected) {
			return ImportProgress{}, ErrSnapshotConflict
		}
		return current, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ImportProgress{}, err
	}
	target, err := qualifiedRelation(ns, expected.Target)
	if err != nil {
		return ImportProgress{}, err
	}
	var count int64
	if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.count(*) FROM "+target).Scan(&count); err != nil {
		return ImportProgress{}, err
	}
	if count != 0 {
		return ImportProgress{}, ErrSnapshotConflict
	}
	progress, _ := qualifiedRelation(ns, "_brain_import_progress")
	_, err = tx.ExecContext(ctx, "INSERT INTO "+progress+" (target_name,source_name,source_digest,mapping_digest,source_bytes,schema_fingerprint) VALUES ($1,$2,$3,$4,$5,$6)", expected.Target, expected.Source, expected.SourceDigest, expected.MappingDigest, expected.SourceBytes, expected.Fingerprint)
	return expected, err
}

func updateImportProgress(ctx context.Context, tx *sql.Tx, ns Namespace, current ImportProgress, next int, verified bool) error {
	progress, err := qualifiedRelation(ns, "_brain_import_progress")
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE "+progress+" SET next_index=$2,verified=$3,updated_at=pg_catalog.clock_timestamp() WHERE target_name=$1 AND next_index=$4 AND verified=$5", current.Target, next, verified, current.NextIndex, current.Verified)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrSnapshotConflict
	}
	return nil
}
