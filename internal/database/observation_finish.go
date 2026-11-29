package database

import (
	"context"
	"database/sql"
	"errors"
)

// FinishObservation atomically acknowledges a live delivery and optionally
// retains its original stored envelope. A failed final attempt stays dead;
// the retained handoff receipt prevents a successful event from replaying.
func (s *Store) FinishObservation(ctx context.Context, key ObservationKey, token string, outcome DeliveryOutcome, persist bool, authorize func() error) error {
	if err := validateDeliveryOutcome(outcome); err != nil {
		return err
	}
	if persist && outcome.Status != "delivered" {
		return ErrQuery
	}
	return s.withObservationLease(ctx, key, token, authorize, func(ctx context.Context, tx *sql.Tx, ns Namespace, queue string) error {
		args := []any{key.TargetPlugin, key.TargetVersion, key.ID, token}
		predicate := observationLeasePredicate + " AND lease_until>pg_catalog.clock_timestamp()"
		if outcome.Status == "delivered" {
			var publisher, envelope string
			err := tx.QueryRowContext(ctx, "DELETE FROM "+queue+" WHERE "+predicate+" RETURNING publisher,delivery_json", args...).Scan(&publisher, &envelope)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrDeliveryLease
			}
			if err != nil || !persist {
				return err
			}
			receipts, err := qualifiedRelation(ns, "_brain_observation_receipts")
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO "+receipts+" (target_plugin,target_version,observation_id,publisher,delivery_json) VALUES ($1,$2,$3,$4,$5)",
				key.TargetPlugin, key.TargetVersion, key.ID, publisher, envelope)
			return err
		}
		result, err := tx.ExecContext(ctx, "UPDATE "+queue+` SET
delivery_state=CASE WHEN $5='dead' OR attempts>=3 THEN 'dead' ELSE 'pending' END,
due_at=CASE WHEN $5='retry' AND attempts<3 THEN pg_catalog.clock_timestamp()+((1 << (attempts-1))*interval '1 second') ELSE due_at END,
lease_token=NULL,lease_until=NULL,
finished_at=CASE WHEN $5='dead' OR attempts>=3 THEN pg_catalog.clock_timestamp() ELSE NULL END,
failure_code=$6 WHERE `+predicate, append(args, outcome.Status, outcome.Code)...)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrDeliveryLease
		}
		return nil
	})
}
