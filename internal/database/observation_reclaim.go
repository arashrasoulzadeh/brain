package database

import (
	"context"
	"database/sql"
	"time"

	"brain/internal/project"
)

type DeadLetterObservation struct {
	Publisher     string    `json:"publisher"`
	ObservationID string    `json:"observation_id"`
	TargetPlugin  string    `json:"target_plugin"`
	TargetVersion string    `json:"target_version"`
	Attempts      int       `json:"attempts"`
	FailureCode   string    `json:"failure_code,omitempty"`
	FinishedAt    time.Time `json:"finished_at,omitempty"`
}

type ObservationReclaimResult struct {
	ReceiptsDeleted int64 `json:"receipts_deleted"`
	HandoffsDeleted int64 `json:"handoffs_deleted"`
}

// ReclaimObservationState purges expired observation receipts and orphaned
// completed handoffs (with zero remaining queue rows) under the PostgreSQL clock.
func (s *Store) ReclaimObservationState(ctx context.Context, retentionDays, limit int, guard func() error) (ObservationReclaimResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ObservationQueuePrincipal || guard == nil || retentionDays < 1 || retentionDays > 365 || limit < 1 || limit > 1000 {
		return ObservationReclaimResult{}, ErrQuery
	}
	var out ObservationReclaimResult
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		handoffs, err := qualifiedRelation(ns, "_brain_observation_handoffs")
		if err != nil {
			return err
		}
		queue, err := qualifiedRelation(ns, "_brain_observation_queue")
		if err != nil {
			return err
		}
		receipts, err := qualifiedRelation(ns, "_brain_observation_receipts")
		if err != nil {
			return err
		}
		rRes, err := tx.ExecContext(ctx, `WITH doomed AS (
 SELECT target_plugin, target_version, observation_id FROM `+receipts+`
 WHERE delivered_at < pg_catalog.clock_timestamp() - ($1::bigint * interval '1 day')
 ORDER BY delivered_at ASC LIMIT $2
) DELETE FROM `+receipts+` r USING doomed d
 WHERE r.target_plugin=d.target_plugin AND r.target_version=d.target_version AND r.observation_id=d.observation_id`, retentionDays, limit)
		if err != nil {
			return err
		}
		out.ReceiptsDeleted, _ = rRes.RowsAffected()

		hRes, err := tx.ExecContext(ctx, `WITH doomed AS (
 SELECT h.publisher, h.observation_id FROM `+handoffs+` h
 WHERE h.created_at < pg_catalog.clock_timestamp() - ($1::bigint * interval '1 day')
 AND NOT EXISTS (SELECT 1 FROM `+queue+` q WHERE q.publisher=h.publisher AND q.observation_id=h.observation_id)
 ORDER BY h.created_at ASC LIMIT $2
) DELETE FROM `+handoffs+` h USING doomed d
 WHERE h.publisher=d.publisher AND h.observation_id=d.observation_id`, retentionDays, limit)
		if err != nil {
			return err
		}
		out.HandoffsDeleted, _ = hRes.RowsAffected()
		return nil
	}, guard)
	if err != nil {
		return ObservationReclaimResult{}, err
	}
	return out, nil
}

// ListDeadLetterObservations returns bounded dead-lettered queue entries for operator inspection.
func (s *Store) ListDeadLetterObservations(ctx context.Context, limit int, guard func() error) ([]DeadLetterObservation, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ObservationQueuePrincipal || guard == nil || limit < 1 || limit > 100 {
		return nil, ErrQuery
	}
	var items []DeadLetterObservation
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		queue, err := qualifiedRelation(ns, "_brain_observation_queue")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT publisher, observation_id, target_plugin, target_version, attempts, COALESCE(failure_code,''), finished_at
 FROM `+queue+` WHERE delivery_state='dead' ORDER BY finished_at ASC NULLS LAST, observation_id ASC LIMIT $1`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item DeadLetterObservation
			var finished sql.NullTime
			if err := rows.Scan(&item.Publisher, &item.ObservationID, &item.TargetPlugin, &item.TargetVersion, &item.Attempts, &item.FailureCode, &finished); err != nil {
				return err
			}
			if finished.Valid {
				item.FinishedAt = finished.Time.UTC()
			}
			items = append(items, item)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	return items, nil
}

// RequeueDeadLetterObservation explicitly resets a dead-lettered observation
// back to pending (attempts=0) after operator review.
func (s *Store) RequeueDeadLetterObservation(ctx context.Context, targetPlugin, targetVersion, observationID string, guard func() error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ObservationQueuePrincipal || guard == nil ||
		targetPlugin == "" || targetVersion == "" || !validCredentialHex(observationID, 32) {
		return ErrQuery
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		queue, err := qualifiedRelation(ns, "_brain_observation_queue")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE `+queue+`
 SET delivery_state='pending', attempts=0, due_at=pg_catalog.clock_timestamp(), lease_token=NULL, lease_until=NULL, finished_at=NULL, failure_code=NULL
 WHERE target_plugin=$1 AND target_version=$2 AND observation_id=$3 AND delivery_state='dead'`,
			targetPlugin, targetVersion, observationID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return ErrConflict
		}
		return nil
	}, guard)
}
