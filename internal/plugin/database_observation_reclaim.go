package plugin

import (
	"context"
	"errors"
	"time"

	"brain/internal/database"
)

const databaseReclaimBatch = 4
const databaseReclaimDelay = 5 * time.Minute

type databaseHandoffReceipt struct {
	ID       string
	Sequence int64
}

// A retry time, not a sequence watermark, keeps a missing source event
// from blocking reclamation of unrelated terminal events.
func (s *SQLiteStorage) dueDatabaseHandoffs(ctx context.Context, projectID string, now time.Time) ([]databaseHandoffReceipt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT observation_id,source_sequence FROM plugin_observation_handoffs
WHERE project_id=? AND publisher='database' AND source_sequence>0 AND reclaim_after<=?
ORDER BY reclaim_after,created_at,observation_id LIMIT ?`, projectID, now.UnixMilli(), databaseReclaimBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]databaseHandoffReceipt, 0, databaseReclaimBatch)
	for rows.Next() {
		var receipt databaseHandoffReceipt
		if err := rows.Scan(&receipt.ID, &receipt.Sequence); err != nil {
			return nil, err
		}
		if !durableObservationID.MatchString(receipt.ID) || receipt.Sequence < 1 {
			return nil, ErrInvalidWorkerRequest
		}
		result = append(result, receipt)
	}
	return result, rows.Err()
}

// Reclamation uses the same policy -> PostgreSQL lock order as delivery.
// A separate transaction per receipt bounds the shared writer reservation.
func (r *Registry) reclaimDatabaseHandoffs(ctx context.Context, source *database.Store, queue *SQLiteStorage, projectID string, authorize func() error) error {
	now := time.Now()
	receipts, err := queue.dueDatabaseHandoffs(ctx, projectID, now)
	if err != nil {
		return err
	}
	for _, receipt := range receipts {
		if err := r.reclaimDatabaseHandoff(ctx, source, projectID, receipt, now, authorize); err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) reclaimDatabaseHandoff(ctx context.Context, source *database.Store, projectID string, receipt databaseHandoffReceipt, now time.Time, authorize func() error) error {
	tx, err := r.reserveRelationalPolicyLocked(ctx, projectID, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := authorize(); err != nil {
		return err
	}
	// The initial batch is only a candidate list. Another host may have
	// already removed or deferred a receipt before this reservation.
	var due bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_observation_handoffs
WHERE project_id=? AND publisher='database' AND observation_id=? AND source_sequence=? AND reclaim_after<=?)`,
		projectID, receipt.ID, receipt.Sequence, now.UnixMilli()).Scan(&due); err != nil {
		return err
	}
	if !due {
		return nil
	}
	err = source.WithTerminalChange(ctx, receipt.Sequence, receipt.ID, authorize, func(ctx context.Context) error {
		// The native terminal row cannot acquire a new lease. Stage the
		// deletion in the reservation; never open a nested SQLite writer.
		_, err := tx.ExecContext(ctx, `DELETE FROM plugin_observation_handoffs
WHERE project_id=? AND publisher='database' AND observation_id=? AND source_sequence=?`, projectID, receipt.ID, receipt.Sequence)
		return err
	})
	if err != nil {
		if !errors.Is(err, database.ErrDeliveryLease) && !errors.Is(err, database.ErrSchemaDrift) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE plugin_observation_handoffs SET reclaim_after=?
WHERE project_id=? AND publisher='database' AND observation_id=? AND source_sequence=?`, now.Add(databaseReclaimDelay).UnixMilli(), projectID, receipt.ID, receipt.Sequence); err != nil {
			return err
		}
	}
	if err := authorize(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

// Preserve identities in earlier SQLite development snapshots. Receipts
// without a verified source sequence are never reclaimed automatically.
func (s *SQLiteStorage) initializeObservationHandoffMetadata() error {
	rows, err := s.db.Query("PRAGMA table_info(plugin_observation_handoffs)")
	if err != nil {
		return err
	}
	found := map[string]bool{}
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			rows.Close()
			return err
		}
		found[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, column := range []string{"source_sequence", "reclaim_after"} {
		if !found[column] {
			if _, err := s.db.Exec("ALTER TABLE plugin_observation_handoffs ADD COLUMN " + column + " INTEGER NOT NULL DEFAULT 0 CHECK (" + column + ">=0)"); err != nil {
				return err
			}
		}
	}
	_, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS plugin_observation_handoffs_reclaim ON plugin_observation_handoffs(project_id,publisher,reclaim_after,created_at,observation_id)`)
	return err
}
