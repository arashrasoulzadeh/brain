package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
)

// fenceServerCredentialPolicyLocked serializes this host-only PostgreSQL
// command with changes to the shared SQLite lifecycle and access rule store.
// Callers hold the local lifecycle, readiness and installation read locks.
// This deliberately uses SQLite's single-writer reservation: it is a
// conservative bridge until the policy authority moves into PostgreSQL.
// It is not a distributed fence across independent SQLite databases.
func (r *Registry) fenceServerCredentialPolicyLocked(ctx context.Context, projectID string) (func(), error) {
	return r.fenceRelationalPolicyLocked(ctx, projectID, true)
}

// fenceRelationalPolicyLocked keeps durable project lifecycle, access rules
// and session/account state stable until the PostgreSQL transaction finishes.
// Readiness and installation read locks must already be held. For ordinary
// database routes include all project installations, since function calls
// and authenticated routes can depend on additional plugin policy.
func (r *Registry) fenceRelationalPolicyLocked(ctx context.Context, projectID string, credentialOnly bool) (func(), error) {
	tx, err := r.reserveRelationalPolicyLocked(ctx, projectID, credentialOnly)
	if err != nil {
		return nil, err
	}
	return func() { _ = tx.Rollback() }, nil
}

// reserveRelationalPolicyLocked also lets watch and observation operations
// commit their SQLite effects in the reservation instead of nesting a writer.
func (r *Registry) reserveRelationalPolicyLocked(ctx context.Context, projectID string, credentialOnly bool) (*sql.Tx, error) {
	storage, ok := r.storage.(*SQLiteStorage)
	if !ok || storage == nil || storage.db == nil {
		return nil, ErrActorDenied
	}
	// Cancellation must not release the reservation before PostgreSQL has
	// actually finished committing or rolling back. The caller owns its
	// lifetime and defers rollback; all admission SQL uses the request
	// context, and the PostgreSQL store has its own bounded transaction.
	tx, err := storage.db.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return nil, ErrLifecycleStorage
	}
	release := func() { _ = tx.Rollback() }
	failed := true
	defer func() {
		if failed {
			release()
		}
	}()
	// An UPDATE acquires the writer reservation without publishing any
	// change. SQLite allows committed reads while it is held. Ordinary
	// relational commands roll it back; watch and observation commands may
	// commit their own effects with this unchanged policy snapshot.
	result, err := tx.ExecContext(ctx, `UPDATE plugin_state SET value_json=value_json
WHERE project_id='' AND namespace='registry' AND state_key='lifecycle'`)
	if err != nil {
		return nil, ErrLifecycleStorage
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return nil, ErrLifecycleStorage
	}
	var encoded []byte
	if err := tx.QueryRowContext(ctx, `SELECT value_json FROM plugin_state
WHERE project_id='' AND namespace='registry' AND state_key='lifecycle'`).Scan(&encoded); err != nil {
		return nil, ErrLifecycleStorage
	}
	if err := r.verifyPolicySnapshotLocked(encoded, projectID, credentialOnly); err != nil {
		return nil, err
	}
	failed = false
	return tx, nil
}

// verifyPolicySnapshotLocked compares the relevant installations and their
// readiness. The caller holds the local readiness and installation locks.
func (r *Registry) verifyPolicySnapshotLocked(encoded []byte, projectID string, credentialOnly bool) error {
	var persisted persistedRegistryState
	if err := json.Unmarshal(encoded, &persisted); err != nil {
		return ErrLifecycleStorage
	}
	// A stale local registry must not retain an old capability, resource,
	// configuration, promotion or provider readiness after another host
	// changes the durable state. Unrelated projects need not match.
	snapshot := func(installations map[string]Installation, readiness map[string]bool) ([]byte, error) {
		state := persistedRegistryState{Installations: map[string]Installation{}, Readiness: map[string]bool{}}
		for key, installation := range installations {
			if installation.ProjectID != projectID || (credentialOnly && installation.PluginID != "database" && installation.PluginID != accessPluginID) {
				continue
			}
			state.Installations[key] = installation
			manifestKey := installation.PluginID + "@" + installation.Version
			state.Readiness[manifestKey] = readiness[manifestKey]
		}
		return json.Marshal(state)
	}
	durable, err := snapshot(persisted.Installations, persisted.Readiness)
	if err != nil {
		return ErrLifecycleStorage
	}
	local, err := snapshot(r.installations, r.readiness)
	if err != nil || !bytes.Equal(local, durable) {
		return ErrActorDenied
	}
	return nil
}
