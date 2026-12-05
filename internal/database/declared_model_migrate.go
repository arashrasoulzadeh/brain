package database

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"brain/internal/project"
)

type DeclaredModelRecord struct {
	ID            string          `json:"id"`
	SchemaVersion int             `json:"schema_version"`
	Revision      string          `json:"revision"`
	State         string          `json:"state"`
	Fields        json.RawMessage `json:"fields"`
}

type DeclaredModelMigrationResult struct {
	PluginID    string `json:"plugin_id"`
	Model       string `json:"model"`
	FromVersion int    `json:"from_version"`
	ToVersion   int    `json:"to_version"`
	RecordCount int    `json:"record_count"`
	Digest      string `json:"digest"`
}

// MigrateProjectModelVersion atomically migrates every persisted record of one
// declared plugin model from schema version N to N+1 under an exclusive model
// advisory lock and pinned project policy revision. Any transform or constraint
// error rolls back both record rows and the _brain_model_seed version marker.
func (s *Store) MigrateProjectModelVersion(
	ctx context.Context,
	expected ProjectPolicySnapshot,
	pluginID, model string,
	fromVersion, toVersion int,
	transform func(DeclaredModelRecord) (fields json.RawMessage, state string, err error),
	authorize func(ProjectPolicySnapshot) error,
) (DeclaredModelMigrationResult, error) {
	if fromVersion < 1 || toVersion != fromVersion+1 || transform == nil {
		return DeclaredModelMigrationResult{}, ErrQuery
	}
	var out DeclaredModelMigrationResult
	err := s.WithinProjectModel(ctx, expected, pluginID, model, authorize, func(ctx context.Context, tx *sql.Tx, table string) error {
		seed, err := modelSeedScope(ctx, tx, pluginID, model, true)
		if err != nil {
			return err
		}
		caller, _ := project.CallerFromContext(ctx)
		var currentVersion int
		err = tx.QueryRowContext(ctx, "SELECT schema_version FROM "+seed+" WHERE project_id=$1 AND plugin_id=$2 AND model_name=$3",
			caller.ProjectID, pluginID, model).Scan(&currentVersion)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && currentVersion != fromVersion) {
			return ErrSnapshotConflict
		}
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT record_id, schema_version, revision, state, fields_json::text FROM "+table+" ORDER BY record_id ASC FOR UPDATE")
		if err != nil {
			return err
		}
		var records []DeclaredModelRecord
		for rows.Next() {
			var rec DeclaredModelRecord
			var rawFields string
			if err := rows.Scan(&rec.ID, &rec.SchemaVersion, &rec.Revision, &rec.State, &rawFields); err != nil {
				rows.Close()
				return err
			}
			if rec.SchemaVersion != fromVersion {
				rows.Close()
				return ErrSnapshotConflict
			}
			rec.Fields = json.RawMessage(rawFields)
			records = append(records, rec)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		hasher := sha256.New()
		for _, rec := range records {
			newFields, newState, err := transform(rec)
			if err != nil {
				return err
			}
			if !json.Valid(newFields) || len(newFields) > 131072 {
				return ErrQuery
			}
			var revBytes [16]byte
			if _, err := rand.Read(revBytes[:]); err != nil {
				return ErrUnavailable
			}
			newRev := hex.EncodeToString(revBytes[:])
			if _, err := tx.ExecContext(ctx,
				"UPDATE "+table+" SET schema_version=$1, revision=$2, state=$3, fields_json=$4::jsonb WHERE project_id=$5 AND plugin_id=$6 AND model_name=$7 AND record_id=$8",
				toVersion, newRev, newState, string(newFields), caller.ProjectID, pluginID, model, rec.ID); err != nil {
				return err
			}
			_, _ = hasher.Write([]byte(rec.ID + ":" + newState + ":"))
			_, _ = hasher.Write(newFields)
			_, _ = hasher.Write([]byte("\n"))
		}
		digest := hex.EncodeToString(hasher.Sum(nil))
		if _, err := tx.ExecContext(ctx,
			"UPDATE "+seed+" SET schema_version=$1, source_digest=$2, record_count=$3 WHERE project_id=$4 AND plugin_id=$5 AND model_name=$6",
			toVersion, digest, len(records), caller.ProjectID, pluginID, model); err != nil {
			return err
		}
		out = DeclaredModelMigrationResult{
			PluginID: pluginID, Model: model, FromVersion: fromVersion, ToVersion: toVersion,
			RecordCount: len(records), Digest: digest,
		}
		return nil
	})
	if err != nil {
		return DeclaredModelMigrationResult{}, err
	}
	return out, nil
}
