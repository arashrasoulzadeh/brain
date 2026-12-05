package plugin

import (
	"database/sql"
	"encoding/json"
	"time"
)

func (s *SQLiteStorage) initializeObservationStorage() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS plugin_observation_queue (
  project_id TEXT NOT NULL, target_plugin TEXT NOT NULL, target_version TEXT NOT NULL,
  observation_id TEXT NOT NULL, delivery_json TEXT NOT NULL, attempts INTEGER NOT NULL,
  due_at INTEGER NOT NULL, PRIMARY KEY(project_id, target_plugin, target_version, observation_id)
);
CREATE INDEX IF NOT EXISTS plugin_observation_due ON plugin_observation_queue(due_at);
CREATE TABLE IF NOT EXISTS plugin_observation_receipts (
  project_id TEXT NOT NULL, plugin_id TEXT NOT NULL, observation_id TEXT NOT NULL,
  delivered_at INTEGER NOT NULL, payload_json TEXT NOT NULL,
  PRIMARY KEY(project_id, plugin_id, observation_id)
);
CREATE INDEX IF NOT EXISTS plugin_observation_receipts_time ON plugin_observation_receipts(project_id, plugin_id, delivered_at);
CREATE TABLE IF NOT EXISTS plugin_observation_handoffs (
  project_id TEXT NOT NULL, publisher TEXT NOT NULL, observation_id TEXT NOT NULL,
  digest TEXT NOT NULL, created_at INTEGER NOT NULL,
  source_sequence INTEGER NOT NULL DEFAULT 0 CHECK (source_sequence>=0),
  reclaim_after INTEGER NOT NULL DEFAULT 0 CHECK (reclaim_after>=0),
  PRIMARY KEY(project_id, publisher, observation_id)
);
`)
	if err != nil {
		return err
	}
	return s.initializeObservationHandoffMetadata()
}

func (s *SQLiteStorage) enqueueObservation(delivery observationDelivery, now time.Time) error {
	return enqueueSQLiteObservation(s.db, delivery, now)
}

func enqueueSQLiteObservation(db sqliteExecutor, delivery observationDelivery, now time.Time) error {
	encoded, err := json.Marshal(delivery)
	if err != nil {
		return err
	}
	// The guarded INSERT is one statement: concurrent publishers cannot race
	// separate capacity checks and overfill the durable queue.
	result, err := db.Exec(`INSERT INTO plugin_observation_queue
(project_id,target_plugin,target_version,observation_id,delivery_json,attempts,due_at)
SELECT ?,?,?,?,?,0,? WHERE
(SELECT count(*) FROM plugin_observation_queue) < ? AND
(SELECT count(*) FROM plugin_observation_queue WHERE project_id=?) < ?`,
		delivery.Target.ProjectID, delivery.Target.PluginID, delivery.Target.Version, delivery.ID,
		string(encoded), now.UnixMilli(), maxPendingObservations, delivery.Target.ProjectID, maxPendingProjectObservations)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrObservationCapacity
	}
	return nil
}

func (s *SQLiteStorage) dueObservations(now time.Time, limit int) ([]observationDelivery, error) {
	rows, err := s.db.Query(`SELECT project_id,target_plugin,target_version,observation_id,delivery_json,attempts FROM plugin_observation_queue WHERE due_at<=? ORDER BY due_at,observation_id,project_id,target_plugin,target_version LIMIT ?`, now.UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deliveries := make([]observationDelivery, 0, limit)
	for rows.Next() {
		var projectID, pluginID, version, observationID, encoded string
		var attempts int
		if err := rows.Scan(&projectID, &pluginID, &version, &observationID, &encoded, &attempts); err != nil {
			return nil, err
		}
		var delivery observationDelivery
		if err := json.Unmarshal([]byte(encoded), &delivery); err != nil {
			return nil, err
		}
		// Never dispatch a payload under a different queue identity or
		// consume corrupt retry state. Validate the entire selected batch
		// before returning any work to the caller.
		if delivery.Target.ProjectID != projectID || delivery.Publisher.ProjectID != projectID ||
			delivery.Target.PluginID != pluginID || delivery.Target.Version != version ||
			delivery.ID != observationID || attempts < 0 || attempts >= maxObservationAttempts {
			return nil, ErrInvalidWorkerRequest
		}
		delivery.Attempts = attempts
		deliveries = append(deliveries, delivery)
	}
	return deliveries, rows.Err()
}

// Defer without consuming an attempt: the scheduler had no compatible
// Neuron before invocation. Do not use this for an unknown execution outcome.
func (s *SQLiteStorage) deferObservation(delivery observationDelivery, due time.Time) error {
	target := delivery.Target
	_, err := s.db.Exec(`UPDATE plugin_observation_queue SET due_at=? WHERE project_id=? AND target_plugin=? AND target_version=? AND observation_id=?`,
		due.UnixMilli(), target.ProjectID, target.PluginID, target.Version, delivery.ID)
	return err
}

func (s *SQLiteStorage) retryObservation(delivery observationDelivery, now time.Time) error {
	target := delivery.Target
	delay := time.Second * time.Duration(1<<uint(delivery.Attempts))
	_, err := s.db.Exec(`UPDATE plugin_observation_queue SET attempts=?,due_at=? WHERE project_id=? AND target_plugin=? AND target_version=? AND observation_id=?`,
		delivery.Attempts+1, now.Add(delay).UnixMilli(), target.ProjectID, target.PluginID, target.Version, delivery.ID)
	return err
}

func (s *SQLiteStorage) finishObservation(delivery observationDelivery, persist bool, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := finishObservationTx(tx, delivery, persist, now); err != nil {
		return err
	}
	return tx.Commit()
}

func finishObservationTx(tx *sql.Tx, delivery observationDelivery, persist bool, now time.Time) error {
	target := delivery.Target
	if persist {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO plugin_observation_receipts(project_id,plugin_id,observation_id,delivered_at,payload_json) VALUES(?,?,?,?,?)`,
			target.ProjectID, target.PluginID, delivery.ID, now.UnixMilli(), string(target.Payload)); err != nil {
			return err
		}
		if delivery.DurableHost && delivery.Publisher.PluginID == "database" && target.PluginID == "subscriptions" && target.Operation == "@observe/database/"+databaseObservationEvent {
			// Bound control-plane invalidation retention without deleting
			// handoff deduplication receipts or unrelated observer history.
			if _, err := tx.Exec(`DELETE FROM plugin_observation_receipts WHERE project_id=? AND plugin_id=? AND observation_id IN (
SELECT observation_id FROM plugin_observation_receipts WHERE project_id=? AND plugin_id=?
AND json_extract(payload_json,'$.pluginId')='database' AND json_extract(payload_json,'$.event')='tableChanged'
ORDER BY delivered_at DESC,observation_id DESC LIMIT -1 OFFSET 1000)`, target.ProjectID, target.PluginID, target.ProjectID, target.PluginID); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM plugin_observation_queue WHERE project_id=? AND target_plugin=? AND target_version=? AND observation_id=?`,
		target.ProjectID, target.PluginID, target.Version, delivery.ID); err != nil {
		return err
	}
	return nil
}

// ObservationReceipts returns only the named project's retained, explicitly
// persisted observer envelopes. Callers must authorize access before exposing
// this host storage primitive outside the registry.
func (s *SQLiteStorage) ObservationReceipts(projectID, pluginID string, limit int) ([]Observation, error) {
	if !isValidProjectID(projectID) || pluginID == "" || limit < 1 || limit > 1000 {
		return nil, ErrInvalidWorkerRequest
	}
	rows, err := s.db.Query(`SELECT payload_json FROM plugin_observation_receipts WHERE project_id=? AND plugin_id=? ORDER BY delivered_at DESC, observation_id DESC LIMIT ?`, projectID, pluginID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Observation, 0)
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return nil, err
		}
		var event Observation
		if err := json.Unmarshal([]byte(encoded), &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
