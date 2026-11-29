package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// RenewChangeLease extends a live delivery claim without consuming another
// attempt or replacing its fencing token. Only trusted delivery hosts may
// renew; expired, terminal and replaced claims must be reclaimed instead.
func (s *Store) RenewChangeLease(ctx context.Context, sequence int64, token string, lease time.Duration, authorizeCommit func() error) (time.Time, error) {
	if !deliveryContext(ctx) {
		return time.Time{}, ErrScopeRequired
	}
	if sequence < 1 || !uuidPattern.MatchString(token) || lease < time.Second || lease > 5*time.Minute {
		return time.Time{}, ErrQuery
	}
	if authorizeCommit == nil {
		return time.Time{}, ErrUnavailable
	}
	var previousDeadline, renewedUntil time.Time
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		// Serialize renewal with finishing and reclaiming. Sample database
		// time only after acquiring the lock, not before a possible wait.
		var locked int64
		err = tx.QueryRowContext(ctx, "SELECT sequence FROM "+outbox+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp() FOR UPDATE", sequence, token).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		previousDeadline, err = liveChangeLeaseDeadline(ctx, tx, outbox, sequence, token)
		if err != nil {
			return err
		}
		// A shorter request must not shorten an existing live claim.
		err = tx.QueryRowContext(ctx, "UPDATE "+outbox+
			" SET lease_until=GREATEST(lease_until,pg_catalog.clock_timestamp()+($3::bigint*interval '1 millisecond'))"+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp() RETURNING lease_until",
			sequence, token, lease.Milliseconds()).Scan(&renewedUntil)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		return err
	}, func() error {
		if err := authorizeCommit(); err != nil {
			return err
		}
		// Authorization must still complete within the original lease.
		// The tentative extension does not grant itself authority.
		if !time.Now().Before(previousDeadline) {
			return ErrDeliveryLease
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return renewedUntil, nil
}
