package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"brain/internal/database"
	"brain/internal/project"
)

const maxLegacyLifecycleBytes = 16 << 20
const maxLegacyPolicyBytes = 1 << 20
const maxLegacyPolicyRules = 4096

// projectPolicyDocument is the versioned project-local migration format.
// It preserves the original lifecycle, capability and access-rule semantics.
// Sessions and other runtime state have separate migration boundaries.
type projectPolicyDocument struct {
	SchemaVersion int                     `json:"schema_version"`
	ProjectID     string                  `json:"project_id"`
	Active        bool                    `json:"active"`
	Installations map[string]Installation `json:"installations"`
	Readiness     map[string]bool         `json:"readiness"`
	AccessRules   []modelRecord           `json:"access_rules"`
}

// LegacyProjectPolicy pins a coherent, validated source snapshot. It retains
// the source handle for a fresh comparison at PostgreSQL admission and commit.
// The caller must freeze legacy writers and verify backups before migration.
type LegacyProjectPolicy struct {
	source   *sql.DB
	document []byte
	result   ProjectPolicySeedResult
}

type ProjectPolicySeedResult struct {
	ProjectID     string `json:"project_id"`
	Revision      string `json:"revision"`
	SHA256        string `json:"sha256"`
	Installations int    `json:"installations"`
	AccessRules   int    `json:"access_rules"`
	Active        bool   `json:"active"`
	Reused        bool   `json:"reused"`
}

func canonicalProjectPolicy(encoded []byte) ([]byte, error) {
	if len(encoded) > maxLegacyPolicyBytes {
		return nil, ErrLifecycleStorage
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil || fields == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, ErrLifecycleStorage
	}
	result, err := json.Marshal(fields)
	if err != nil || len(result) > maxLegacyPolicyBytes {
		return nil, ErrLifecycleStorage
	}
	return result, nil
}

// PrepareLegacyProjectPolicy reads one project in a single SQLite snapshot.
// It never initializes the legacy schema or changes the source file.
func PrepareLegacyProjectPolicy(ctx context.Context, source *sql.DB, projectID string) (*LegacyProjectPolicy, error) {
	if source == nil || project.ValidateID(projectID) != nil {
		return nil, ErrProjectInvalid
	}
	tx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	document := projectPolicyDocument{SchemaVersion: 1, ProjectID: projectID, Installations: map[string]Installation{}, Readiness: map[string]bool{}, AccessRules: []modelRecord{}}
	if err := tx.QueryRowContext(ctx, "SELECT active FROM projects WHERE id=?", projectID).Scan(&document.Active); err != nil {
		return nil, ErrProjectInvalid
	}
	var encoded []byte
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(value_json AS BLOB))<=? THEN value_json ELSE NULL END
FROM plugin_state WHERE project_id='' AND namespace='registry' AND state_key='lifecycle'`, maxLegacyLifecycleBytes).Scan(&encoded); err != nil {
		return nil, ErrLifecycleStorage
	}
	var lifecycle persistedRegistryState
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&lifecycle); err != nil || decoder.Decode(new(any)) != io.EOF || lifecycle.Installations == nil || lifecycle.Readiness == nil {
		return nil, ErrLifecycleStorage
	}
	promoted := map[string]bool{}
	for key, installation := range lifecycle.Installations {
		if installation.ProjectID != projectID {
			continue
		}
		if installation.PluginID == "" || installation.Version == "" || key != projectID+":"+installation.PluginID+"@"+installation.Version ||
			(installation.Promoted && promoted[installation.PluginID]) {
			return nil, ErrLifecycleStorage
		}
		if installation.Promoted {
			promoted[installation.PluginID] = true
		}
		document.Installations[key] = installation
		manifestKey := installation.PluginID + "@" + installation.Version
		document.Readiness[manifestKey] = lifecycle.Readiness[manifestKey]
	}
	rows, err := tx.QueryContext(ctx, `SELECT record_id,schema_version,revision,state,
CASE WHEN length(CAST(fields_json AS BLOB))<=16384 THEN fields_json ELSE NULL END
FROM plugin_model_records WHERE project_id=? AND plugin_id=? AND model_name=? ORDER BY record_id LIMIT ?`,
		projectID, accessPluginID, accessRuleModel, maxLegacyPolicyRules+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		record, err := scanModel(rows, accessRuleSpec)
		if err != nil {
			return nil, err
		}
		if !validProjectPolicyRule(record) {
			return nil, ErrModelSchema
		}
		document.AccessRules = append(document.AccessRules, record)
		if len(document.AccessRules) > maxLegacyPolicyRules {
			return nil, ErrLifecycleStorage
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	canonical, err := canonicalProjectPolicy(raw)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(canonical)
	return &LegacyProjectPolicy{source: source, document: canonical, result: ProjectPolicySeedResult{
		ProjectID: projectID, SHA256: hex.EncodeToString(digest[:]), Installations: len(document.Installations), AccessRules: len(document.AccessRules), Active: document.Active,
	}}, nil
}

func validProjectPolicyRule(record modelRecord) bool {
	revision, err := hex.DecodeString(record.Revision)
	return recordIDPattern.MatchString(record.ID) && err == nil && len(revision) == 16 && hex.EncodeToString(revision) == record.Revision &&
		(record.State == "active" || record.State == "revoked") && modelFieldsValid(accessRuleSpec, record.Fields) &&
		validAccessPrincipal(record.Fields["principal"].(string))
}

// Seed initializes only an empty PostgreSQL policy row. Identical repeated
// imports return the existing revision; conflicting state is never replaced.
// The source must remain frozen through this operation and later cutover.
func (p *LegacyProjectPolicy) Seed(ctx context.Context, store *database.Store, authorize func() error) (ProjectPolicySeedResult, error) {
	if p == nil || p.source == nil || store == nil || authorize == nil {
		return ProjectPolicySeedResult{}, ErrLifecycleStorage
	}
	guard := func() error {
		if err := authorize(); err != nil {
			return err
		}
		current, err := PrepareLegacyProjectPolicy(ctx, p.source, p.result.ProjectID)
		if err != nil || !bytes.Equal(current.document, p.document) {
			return database.ErrSnapshotConflict
		}
		return nil
	}
	caller := project.WithCaller(ctx, p.result.ProjectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(caller, guard)
	reused := err == nil
	if errors.Is(err, database.ErrProjectPolicy) {
		snapshot, err = store.ReplaceProjectPolicy(caller, "", p.document, guard)
	}
	if err != nil {
		return ProjectPolicySeedResult{}, err
	}
	actual, err := canonicalProjectPolicy(snapshot.Document)
	if err != nil || !bytes.Equal(actual, p.document) {
		return ProjectPolicySeedResult{}, database.ErrSnapshotConflict
	}
	result := p.result
	result.Revision = snapshot.Revision
	result.Reused = reused
	return result, nil
}
