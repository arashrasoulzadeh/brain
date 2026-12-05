package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

const maxModelSeedRecords = 4096
const maxModelSeedBytes = 8 << 20

type DeclaredModelSeedResult struct {
	ProjectID     string `json:"project_id"`
	PluginID      string `json:"plugin_id"`
	Model         string `json:"model"`
	SchemaVersion int    `json:"schema_version"`
	Records       int    `json:"records"`
	SHA256        string `json:"sha256"`
	Reused        bool   `json:"reused"`
}

type declaredModelSeed struct {
	records []modelRecord
	digest  string
}

func modelSeedSnapshot(rows *sql.Rows, spec ModelSpec) (declaredModelSeed, error) {
	defer rows.Close()
	snapshot := declaredModelSeed{records: []modelRecord{}}
	hash := sha256.New()
	size := 0
	for rows.Next() {
		record, err := scanModel(rows, spec)
		if err != nil {
			return declaredModelSeed{}, err
		}
		revision, err := hex.DecodeString(record.Revision)
		validState := record.State == spec.Initial
		for _, transition := range spec.Transitions {
			validState = validState || record.State == transition.From || record.State == transition.To
		}
		if err != nil || len(revision) != 16 || hex.EncodeToString(revision) != record.Revision || !recordIDPattern.MatchString(record.ID) || !validState {
			return declaredModelSeed{}, ErrModelSchema
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return declaredModelSeed{}, err
		}
		size += len(encoded) + 1
		if size > maxModelSeedBytes || len(snapshot.records) >= maxModelSeedRecords {
			return declaredModelSeed{}, ErrLifecycleStorage
		}
		hash.Write(encoded)
		hash.Write([]byte{10})
		snapshot.records = append(snapshot.records, record)
	}
	if err := rows.Err(); err != nil {
		return declaredModelSeed{}, err
	}
	snapshot.digest = hex.EncodeToString(hash.Sum(nil))
	return snapshot, nil
}

func readLegacyModelSeed(ctx context.Context, source *sql.DB, projectID, pluginID, version, name string, spec ModelSpec) (declaredModelSeed, error) {
	tx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return declaredModelSeed{}, err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT active FROM projects WHERE id=?", projectID).Scan(&active); err != nil {
		return declaredModelSeed{}, ErrProjectInvalid
	}
	var lifecycle []byte
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(value_json AS BLOB))<=? THEN value_json ELSE NULL END FROM plugin_state WHERE project_id='' AND namespace='registry' AND state_key='lifecycle'`, maxLegacyLifecycleBytes).Scan(&lifecycle); err != nil {
		return declaredModelSeed{}, ErrLifecycleStorage
	}
	var state persistedRegistryState
	if json.Unmarshal(lifecycle, &state) != nil {
		return declaredModelSeed{}, ErrLifecycleStorage
	}
	installation, ok := state.Installations[projectID+":"+pluginID+"@"+version]
	if !ok || installation.ProjectID != projectID || installation.PluginID != pluginID || installation.Version != version {
		return declaredModelSeed{}, ErrNotInstalled
	}
	rows, err := tx.QueryContext(ctx, `SELECT record_id,schema_version,revision,state,CASE WHEN length(CAST(fields_json AS BLOB))<=131072 THEN fields_json ELSE NULL END FROM plugin_model_records WHERE project_id=? AND plugin_id=? AND model_name=? ORDER BY record_id COLLATE BINARY LIMIT ?`, projectID, pluginID, name, maxModelSeedRecords+1)
	if err != nil {
		return declaredModelSeed{}, err
	}
	snapshot, err := modelSeedSnapshot(rows, spec)
	if err != nil {
		return declaredModelSeed{}, err
	}
	if err := tx.Commit(); err != nil {
		return declaredModelSeed{}, err
	}
	return snapshot, nil
}

// SeedLegacyDeclaredModel imports one frozen source model against a reviewed
// project policy revision. It never writes SQLite, never overwrites target rows
// and verifies the source again at admission and commit. A repeat succeeds
// only if both the source and the actual target records are still identical.
func (r *Registry) SeedLegacyDeclaredModel(ctx context.Context, source *sql.DB, store *database.Store, expected, pluginID, version, model string, authorize func() error) (DeclaredModelSeedResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || source == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) {
		return DeclaredModelSeedResult{}, ErrActorDenied
	}
	if expected == "" || pluginID == accessPluginID {
		return DeclaredModelSeedResult{}, ErrGrantDenied
	}
	policy, err := store.LoadProjectPolicy(project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal), authorize)
	if err != nil {
		return DeclaredModelSeedResult{}, relationalError(err)
	}
	if policy.Revision != expected {
		return DeclaredModelSeedResult{}, ErrModelConflict
	}
	// Inactive policies may be seeded during offline migration, but they
	// are never admitted by the online model adapter.
	var document projectPolicyDocument
	if err := json.Unmarshal(policy.Document, &document); err != nil || document.ProjectID != caller.ProjectID || document.SchemaVersion != 1 {
		return DeclaredModelSeedResult{}, ErrLifecycleStorage
	}
	installation, ok := document.Installations[caller.ProjectID+":"+pluginID+"@"+version]
	if !ok || installation.ProjectID != caller.ProjectID || installation.PluginID != pluginID || installation.Version != version {
		return DeclaredModelSeedResult{}, ErrNotInstalled
	}
	r.readinessMu.RLock()
	manifest, exists := r.registered[pluginID+"@"+version]
	r.readinessMu.RUnlock()
	spec, declared := manifest.Manifest.Models[model]
	if !exists || !declared || !validModels(manifest.Manifest.Models) {
		return DeclaredModelSeedResult{}, ErrModelSchema
	}
	snapshot, err := readLegacyModelSeed(ctx, source, caller.ProjectID, pluginID, version, model, spec)
	if err != nil {
		return DeclaredModelSeedResult{}, err
	}
	guard := func(current database.ProjectPolicySnapshot) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		if current.Revision != expected || !bytes.Equal(current.Document, policy.Document) {
			return database.ErrSnapshotConflict
		}
		fresh, err := readLegacyModelSeed(ctx, source, caller.ProjectID, pluginID, version, model, spec)
		if err != nil || fresh.digest != snapshot.digest || len(fresh.records) != len(snapshot.records) {
			return database.ErrSnapshotConflict
		}
		return nil
	}
	reused, err := store.SeedProjectModel(ctx, policy, pluginID, model, spec.Version, snapshot.digest, len(snapshot.records), guard, func(ctx context.Context, tx *sql.Tx, table string, reused bool) error {
		if !reused {
			for _, record := range snapshot.records {
				fields, err := json.Marshal(record.Fields)
				if err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, "INSERT INTO "+table+" (project_id,plugin_id,model_name,record_id,schema_version,revision,state,fields_json) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb)", caller.ProjectID, pluginID, model, record.ID, spec.Version, record.Revision, record.State, string(fields))
				if err != nil {
					return err
				}
			}
		}
		rows, err := tx.QueryContext(ctx, "SELECT record_id,schema_version,revision,state,fields_json FROM "+table+" WHERE project_id=$1 AND plugin_id=$2 AND model_name=$3 ORDER BY record_id LIMIT $4", caller.ProjectID, pluginID, model, maxModelSeedRecords+1)
		if err != nil {
			return err
		}
		actual, err := modelSeedSnapshot(rows, spec)
		if err != nil || actual.digest != snapshot.digest || len(actual.records) != len(snapshot.records) {
			return database.ErrSnapshotConflict
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, database.ErrSnapshotConflict) {
			return DeclaredModelSeedResult{}, err
		}
		return DeclaredModelSeedResult{}, relationalError(err)
	}
	return DeclaredModelSeedResult{ProjectID: caller.ProjectID, PluginID: pluginID, Model: model, SchemaVersion: spec.Version, Records: len(snapshot.records), SHA256: snapshot.digest, Reused: reused}, nil
}
