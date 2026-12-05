package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

const maxLegacySessionSeedRecords = 4096

// decodeLegacyAuthRow accepts only the existing scalar auth record schema.
// Duplicate, null, unknown and trailing values are rejected before migration.
func decodeLegacyAuthRow(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return ErrModelSchema
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return ErrModelSchema
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return ErrModelSchema
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || decoder.Decode(new(any)) != io.EOF {
		return ErrModelSchema
	}
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return ErrModelSchema
	}
	return nil
}

// readLegacySessionSeed reads account suspension and access-session digests
// in one SQLite snapshot. Password hashes and refresh credentials are not
// copied into the native session authority or included in its checksum.
func readLegacySessionSeed(ctx context.Context, source *sql.DB, projectID string) (database.ProjectSessionSeed, error) {
	if source == nil || !isValidProjectID(projectID) {
		return database.ProjectSessionSeed{}, ErrProjectInvalid
	}
	tx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return database.ProjectSessionSeed{}, err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT active FROM projects WHERE id=?", projectID).Scan(&active); err != nil {
		return database.ProjectSessionSeed{}, ErrProjectInvalid
	}
	result := database.ProjectSessionSeed{Accounts: []database.ProjectSessionAccount{}, Sessions: []database.ProjectAccessSession{}}
	accounts := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT state_key,CASE WHEN length(CAST(value_json AS BLOB))<=4096 THEN value_json ELSE NULL END
FROM plugin_state WHERE project_id=? AND namespace=? ORDER BY state_key COLLATE BINARY LIMIT ?`, projectID, authAccountsNamespace, maxLegacySessionSeedRecords+1)
	if err != nil {
		return database.ProjectSessionSeed{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		var account durableAuthAccount
		if err := rows.Scan(&key, &raw); err != nil || decodeLegacyAuthRow(raw, &account) != nil ||
			!authUsername(key) || strings.HasPrefix(key, "guest-") || account.Username != key || account.UserID != projectID+":"+key || accounts[key] {
			return database.ProjectSessionSeed{}, ErrModelSchema
		}
		accounts[key] = true
		result.Accounts = append(result.Accounts, database.ProjectSessionAccount{Username: key, Suspended: account.Suspended})
		if len(result.Accounts) > maxLegacySessionSeedRecords {
			return database.ProjectSessionSeed{}, ErrLifecycleStorage
		}
	}
	if err := rows.Err(); err != nil {
		return database.ProjectSessionSeed{}, err
	}
	if err := rows.Close(); err != nil {
		return database.ProjectSessionSeed{}, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT state_key,CASE WHEN length(CAST(value_json AS BLOB))<=4096 THEN value_json ELSE NULL END
FROM plugin_state WHERE project_id=? AND namespace=? ORDER BY state_key COLLATE BINARY LIMIT ?`, projectID, authSessionsNamespace, maxLegacySessionSeedRecords+1)
	if err != nil {
		return database.ProjectSessionSeed{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		var session durableAuthSession
		if err := rows.Scan(&key, &raw); err != nil || decodeLegacyAuthRow(raw, &session) != nil ||
			!validAuthCredential(key) || session.ProjectID != projectID || !authUsername(session.Username) || session.ExpiresAt <= 0 {
			return database.ProjectSessionSeed{}, ErrModelSchema
		}
		if !accounts[session.Username] {
			if !strings.HasPrefix(session.Username, "guest-") {
				return database.ProjectSessionSeed{}, ErrModelSchema
			}
			accounts[session.Username] = true
			result.Accounts = append(result.Accounts, database.ProjectSessionAccount{Username: session.Username})
		}
		result.Sessions = append(result.Sessions, database.ProjectAccessSession{Digest: key, Username: session.Username, ExpiresAtMS: session.ExpiresAt})
		if len(result.Accounts) > maxLegacySessionSeedRecords || len(result.Sessions) > maxLegacySessionSeedRecords {
			return database.ProjectSessionSeed{}, ErrLifecycleStorage
		}
	}
	if err := rows.Err(); err != nil {
		return database.ProjectSessionSeed{}, err
	}
	if err := rows.Close(); err != nil {
		return database.ProjectSessionSeed{}, err
	}
	sort.Slice(result.Accounts, func(i, j int) bool { return result.Accounts[i].Username < result.Accounts[j].Username })
	if err := tx.Commit(); err != nil {
		return database.ProjectSessionSeed{}, err
	}
	return result, nil
}

// SeedLegacyProjectSessions is an offline trusted host adapter. It checks
// the reviewed policy revision and the exact projected source at admission
// and commit. Legacy writers must remain frozen and backups verified.
func SeedLegacyProjectSessions(ctx context.Context, source *sql.DB, store *database.Store, expected string, authorize func() error) (database.ProjectSessionSeedResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if source == nil || store == nil || authorize == nil || !ok || !isValidProjectID(caller.ProjectID) ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) {
		return database.ProjectSessionSeedResult{}, ErrActorDenied
	}
	if expected == "" {
		return database.ProjectSessionSeedResult{}, ErrModelConflict
	}
	policy, err := store.LoadProjectPolicy(project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal), authorize)
	if err != nil {
		return database.ProjectSessionSeedResult{}, relationalError(err)
	}
	if policy.Revision != expected {
		return database.ProjectSessionSeedResult{}, ErrModelConflict
	}
	var document projectPolicyDocument
	if err := json.Unmarshal(policy.Document, &document); err != nil || document.ProjectID != caller.ProjectID || document.SchemaVersion != 1 {
		return database.ProjectSessionSeedResult{}, ErrLifecycleStorage
	}
	installed := false
	for key, installation := range document.Installations {
		if installation.ProjectID == caller.ProjectID && installation.PluginID == "auth" && installation.Version != "" &&
			key == caller.ProjectID+":auth@"+installation.Version {
			installed = true
		}
	}
	if !installed {
		return database.ProjectSessionSeedResult{}, ErrNotInstalled
	}
	seed, err := readLegacySessionSeed(ctx, source, caller.ProjectID)
	if err != nil {
		return database.ProjectSessionSeedResult{}, err
	}
	encoded, err := json.Marshal(seed)
	if err != nil {
		return database.ProjectSessionSeedResult{}, err
	}
	result, err := store.SeedProjectSessionAuthority(ctx, policy, seed, func(current database.ProjectPolicySnapshot) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		if current.Revision != expected || !bytes.Equal(current.Document, policy.Document) {
			return database.ErrSnapshotConflict
		}
		fresh, err := readLegacySessionSeed(ctx, source, caller.ProjectID)
		if err != nil {
			return database.ErrSnapshotConflict
		}
		actual, err := json.Marshal(fresh)
		if err != nil || !bytes.Equal(actual, encoded) {
			return database.ErrSnapshotConflict
		}
		return nil
	})
	if errors.Is(err, database.ErrSnapshotConflict) {
		return database.ProjectSessionSeedResult{}, err
	}
	if err != nil {
		return database.ProjectSessionSeedResult{}, relationalError(err)
	}
	return result, nil
}
