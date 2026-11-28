package database

import (
	"context"
	"database/sql"
	"errors"

	"brain/internal/project"
)

// WithTerminalChange proves the original event is terminal before releasing
// an external handoff receipt. Missing rows, reused sequences, historical
// events and active leases are not proof. Retention must follow reclamation.
func (s *Store) WithTerminalChange(ctx context.Context, sequence int64, id string, authorize func() error, release func(context.Context) error) error {
	if !deliveryContext(ctx) || authorize == nil || release == nil {
		return ErrScopeRequired
	}
	if sequence < 1 || !validFingerprint(id) {
		return ErrQuery
	}
	caller, _ := project.CallerFromContext(ctx)
	if err := authorize(); err != nil {
		return err
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		var event ChangeLease
		err = tx.QueryRowContext(ctx, "SELECT sequence,table_name,operation,record_id,record_version,occurred_at FROM "+outbox+
			" WHERE sequence=$1 AND delivery_state IN ('delivered','dead') AND finished_at IS NOT NULL FOR SHARE", sequence).
			Scan(&event.Sequence, &event.Table, &event.Operation, &event.RecordID, &event.RecordVersion, &event.OccurredAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		actual, err := StableChangeID(caller.ProjectID, event)
		if err != nil || actual != id {
			return ErrSchemaDrift
		}
		if err := authorize(); err != nil {
			return err
		}
		return release(ctx)
	}, authorize)
}
