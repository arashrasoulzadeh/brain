package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"brain/internal/project"
)

const DeliveryPrincipal = "system:database-delivery"

var ErrDeliveryLease = errors.New("database delivery lease missing, expired, or replaced")

type ChangeLease struct {
	Sequence      int64
	Table         string
	Operation     string
	RecordID      string
	RecordVersion int64
	OccurredAt    time.Time
	Attempt       int
	Token         string
	LeaseUntil    time.Time
	Scoped        bool
	ScopeRevision int64
	Fingerprint   string
	OldScope      *ChangeScope
	NewScope      *ChangeScope
	AsyncSource   bool
	TriggerFields json.RawMessage
}

type DeliveryOutcome struct {
	Status string // delivered, retry, dead
	Code   string // bounded category; no payloads or driver errors
}

func deliveryContext(ctx context.Context) bool {
	caller, ok := project.CallerFromContext(ctx)
	return ok && caller.ActorID == DeliveryPrincipal
}

// liveChangeLeaseDeadline rechecks the locked event after potentially slow
// catalog and authorization work. The database supplies the remaining lease
// duration, so a host with a skewed wall clock cannot extend the lease.
// Measure from before the query to conservatively include its round trip.
func liveChangeLeaseDeadline(ctx context.Context, tx *sql.Tx, outbox string, sequence int64, token string) (time.Time, error) {
	started := time.Now()
	var micros int64
	err := tx.QueryRowContext(ctx, "SELECT (EXTRACT(EPOCH FROM (lease_until-pg_catalog.clock_timestamp()))*1000000)::bigint FROM "+outbox+
		" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased'", sequence, token).Scan(&micros)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrDeliveryLease
	}
	if err != nil {
		return time.Time{}, err
	}
	deadline := started.Add(time.Duration(micros) * time.Microsecond)
	if micros <= 0 || !time.Now().Before(deadline) {
		return time.Time{}, ErrDeliveryLease
	}
	return deadline, nil
}

func validateDeliveryOutcome(outcome DeliveryOutcome) error {
	switch outcome.Status {
	case "delivered":
		if outcome.Code == "" {
			return nil
		}
	case "retry", "dead":
		switch outcome.Code {
		case "unavailable", "timeout", "denied", "invalid", "consumer_error":
			return nil
		}
	}
	return ErrQuery
}

// ClaimChanges is a trusted host primitive, not a plugin route. Claims are
// selected from all due rows, never by a sequence watermark. A lease is
// returned only after the claim transaction and lifecycle guard commit.
// A claimed batch is returned in sequence order, not global commit order.
func (s *Store) ClaimChanges(ctx context.Context, limit int, lease time.Duration, authorizeCommit func() error) ([]ChangeLease, error) {
	if !deliveryContext(ctx) {
		return nil, ErrScopeRequired
	}
	if limit < 1 || limit > 100 || lease < time.Second || lease > 5*time.Minute {
		return nil, ErrQuery
	}
	if authorizeCommit == nil {
		return nil, ErrUnavailable
	}
	token, err := newBulkRecordID()
	if err != nil {
		return nil, err
	}
	claimed := []ChangeLease{}
	var verifyLease func() error
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		// Expired final attempts are terminal, including process crashes on
		// attempt eight. Reap only a bounded set so claims cannot monopolize a
		// transaction; the release trigger frees capacity atomically.
		if _, err := tx.ExecContext(ctx, "WITH expired AS (SELECT sequence FROM "+outbox+` WHERE delivery_state='leased' AND attempts>=8 AND lease_until<=pg_catalog.statement_timestamp()
ORDER BY lease_until,sequence LIMIT $1 FOR UPDATE SKIP LOCKED)
UPDATE `+outbox+` AS event SET delivery_state='dead', lease_token=NULL,lease_until=NULL,finished_at=pg_catalog.statement_timestamp(),failure_code='timeout'
FROM expired WHERE event.sequence=expired.sequence`, limit); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "WITH due AS (SELECT sequence FROM "+outbox+` WHERE attempts<8 AND (
(delivery_state='pending' AND next_attempt_at<=pg_catalog.statement_timestamp()) OR
(delivery_state='leased' AND lease_until<=pg_catalog.statement_timestamp()))
ORDER BY sequence LIMIT $1 FOR UPDATE SKIP LOCKED), claimed AS (
UPDATE `+outbox+` AS event SET delivery_state='leased', attempts=event.attempts+1,
lease_token=$2::uuid,lease_until=pg_catalog.statement_timestamp()+($3::bigint*interval '1 millisecond')
FROM due WHERE event.sequence=due.sequence
RETURNING event.sequence,event.table_name,event.operation,event.record_id,event.record_version,event.occurred_at,event.attempts,event.lease_token,event.lease_until,event.scope_revision,event.scope_fingerprint,event.scope_old,event.scope_new,event.async_source,event.trigger_fields)
SELECT sequence,table_name,operation,record_id,record_version,occurred_at,attempts,lease_token,lease_until,scope_revision,scope_fingerprint,scope_old,scope_new,async_source,trigger_fields
FROM claimed ORDER BY sequence`, limit, token, lease.Milliseconds())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event ChangeLease
			var revision sql.NullInt64
			var fingerprint sql.NullString
			var oldScope, newScope, triggerFields []byte
			if err := rows.Scan(&event.Sequence, &event.Table, &event.Operation, &event.RecordID, &event.RecordVersion, &event.OccurredAt, &event.Attempt, &event.Token, &event.LeaseUntil, &revision, &fingerprint, &oldScope, &newScope, &event.AsyncSource, &triggerFields); err != nil {
				return err
			}
			if len(triggerFields) > 0 && json.Valid(triggerFields) {
				event.TriggerFields = append(json.RawMessage(nil), triggerFields...)
			}
			if revision.Valid || fingerprint.Valid || oldScope != nil || newScope != nil {
				if !revision.Valid || revision.Int64 < 0 || !fingerprint.Valid || !validFingerprint(fingerprint.String) {
					return ErrSchemaDrift
				}
				event.OldScope, err = decodeChangeScope(ns, oldScope)
				if err != nil {
					return err
				}
				event.NewScope, err = decodeChangeScope(ns, newScope)
				if err != nil {
					return err
				}
				if (event.Operation != "INSERT") != (event.OldScope != nil) || (event.Operation != "DELETE") != (event.NewScope != nil) {
					return ErrSchemaDrift
				}
				event.Scoped, event.ScopeRevision, event.Fingerprint = true, revision.Int64, fingerprint.String
			}
			claimed = append(claimed, event)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(claimed) > 0 {
			// All rows in this batch share the same token and lease deadline
			// from one UPDATE statement. Their row locks survive until commit.
			verifyLease = func() error {
				_, err := liveChangeLeaseDeadline(ctx, tx, outbox, claimed[0].Sequence, token)
				return err
			}
		}
		return nil
	}, func() error {
		if err := authorizeCommit(); err != nil {
			return err
		}
		if verifyLease != nil {
			return verifyLease()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// FinishChange fences stale workers with the lease token and database time.
// A retry uses exponential backoff; the eighth failure becomes a dead letter.
// The consumer must deduplicate on (project, sequence) before acknowledging.
func (s *Store) FinishChange(ctx context.Context, sequence int64, token string, outcome DeliveryOutcome, authorizeCommit func() error) error {
	if !deliveryContext(ctx) {
		return ErrScopeRequired
	}
	if sequence < 1 || !uuidPattern.MatchString(token) {
		return ErrQuery
	}
	if err := validateDeliveryOutcome(outcome); err != nil {
		return err
	}
	if authorizeCommit == nil {
		return ErrUnavailable
	}
	var deadline time.Time
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		// Acquire the exclusive row lock before sampling the remaining
		// lease. A wait on another transaction must not extend its authority.
		var locked int64
		err = tx.QueryRowContext(ctx, "SELECT sequence FROM "+outbox+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp() FOR UPDATE", sequence, token).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		deadline, err = liveChangeLeaseDeadline(ctx, tx, outbox, sequence, token)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "UPDATE "+outbox+` SET
delivery_state=CASE WHEN $3='delivered' THEN 'delivered' WHEN $3='dead' OR attempts>=8 THEN 'dead' ELSE 'pending' END,
next_attempt_at=CASE WHEN $3='retry' AND attempts<8 THEN pg_catalog.statement_timestamp()+((1 << attempts)*interval '1 second') ELSE next_attempt_at END,
lease_token=NULL,lease_until=NULL,
finished_at=CASE WHEN $3='delivered' OR $3='dead' OR attempts>=8 THEN pg_catalog.statement_timestamp() ELSE NULL END,
failure_code=NULLIF($4,'')
WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp()`, sequence, token, outcome.Status, outcome.Code)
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
	}, func() error {
		if err := authorizeCommit(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return ErrDeliveryLease
		}
		return nil
	})
}

// PurgeDelivered removes only acknowledged events older than the requested
// retention window. Pending, leased, historical and dead rows are preserved.
func (s *Store) PurgeDelivered(ctx context.Context, retentionDays, limit int, authorizeCommit func() error) (int64, error) {
	if !deliveryContext(ctx) {
		return 0, ErrScopeRequired
	}
	if retentionDays < 7 || retentionDays > 365 || limit < 1 || limit > 1000 {
		return 0, ErrQuery
	}
	var count int64
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "WITH old AS (SELECT sequence FROM "+outbox+` WHERE delivery_state='delivered' AND finished_at<pg_catalog.statement_timestamp()-($1::integer*interval '1 day')
ORDER BY finished_at,sequence LIMIT $2 FOR UPDATE SKIP LOCKED)
DELETE FROM `+outbox+" AS event USING old WHERE event.sequence=old.sequence", retentionDays, limit)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		return err
	}, authorizeCommit)
	if err != nil {
		return 0, err
	}
	return count, nil
}
