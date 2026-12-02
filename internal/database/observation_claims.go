package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"brain/internal/project"
)

type ObservationKey struct {
	TargetPlugin  string
	TargetVersion string
	ID            string
}

type ObservationLease struct {
	Key        ObservationKey
	Publisher  string
	Envelope   json.RawMessage
	Attempt    int
	Token      string
	LeaseUntil time.Time
}

func observationQueueContext(ctx context.Context) bool {
	caller, ok := project.CallerFromContext(ctx)
	return ok && caller.ActorID == ObservationQueuePrincipal
}

func validObservationKey(key ObservationKey) bool {
	return keyPattern.MatchString(key.TargetPlugin) && key.TargetVersion != "" &&
		len(key.TargetVersion) <= 128 && utf8.ValidString(key.TargetVersion) &&
		!strings.ContainsRune(key.TargetVersion, 0) && validFingerprint(key.ID)
}

// ClaimObservations acquires project-scoped work using the database clock.
// An expired final attempt is retained as a dead letter, never dispatched.
// Return each claimed batch in due-time and stable identity order; UPDATE
// RETURNING alone does not preserve the order of the candidate selection.
func (s *Store) ClaimObservations(ctx context.Context, limit int, lease time.Duration, authorize func() error) ([]ObservationLease, error) {
	if !observationQueueContext(ctx) {
		return nil, ErrScopeRequired
	}
	if limit < 1 || limit > 32 || lease < time.Second || lease > 5*time.Minute {
		return nil, ErrQuery
	}
	if authorize == nil {
		return nil, ErrUnavailable
	}
	token, err := newBulkRecordID()
	if err != nil {
		return nil, err
	}
	claimed := []ObservationLease{}
	var verify func() error
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		queue, err := qualifiedRelation(ns, "_brain_observation_queue")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "WITH expired AS (SELECT target_plugin,target_version,observation_id FROM "+queue+`
WHERE delivery_state='leased' AND attempts>=3 AND lease_until<=pg_catalog.statement_timestamp()
ORDER BY lease_until,observation_id,target_plugin,target_version LIMIT $1 FOR UPDATE SKIP LOCKED)
UPDATE `+queue+` AS q SET delivery_state='dead',lease_token=NULL,lease_until=NULL,
finished_at=pg_catalog.statement_timestamp(),failure_code='timeout'
FROM expired AS e WHERE (q.target_plugin,q.target_version,q.observation_id)=(e.target_plugin,e.target_version,e.observation_id)`, limit); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "WITH due AS (SELECT target_plugin,target_version,observation_id FROM "+queue+`
WHERE attempts<3 AND ((delivery_state='pending' AND due_at<=pg_catalog.statement_timestamp())
OR (delivery_state='leased' AND lease_until<=pg_catalog.statement_timestamp()))
ORDER BY due_at,observation_id,target_plugin,target_version LIMIT $1 FOR UPDATE SKIP LOCKED), claimed AS (
UPDATE `+queue+` AS q SET delivery_state='leased',attempts=q.attempts+1,
lease_token=$2::uuid,lease_until=pg_catalog.statement_timestamp()+($3::bigint*interval '1 millisecond')
FROM due AS d WHERE (q.target_plugin,q.target_version,q.observation_id)=(d.target_plugin,d.target_version,d.observation_id)
RETURNING q.target_plugin,q.target_version,q.observation_id,q.publisher,q.delivery_json,q.attempts,q.lease_token,q.lease_until,q.due_at)
SELECT target_plugin,target_version,observation_id,publisher,delivery_json,attempts,lease_token,lease_until
FROM claimed ORDER BY due_at,observation_id,target_plugin,target_version`, limit, token, lease.Milliseconds())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item ObservationLease
			var envelope string
			if err := rows.Scan(&item.Key.TargetPlugin, &item.Key.TargetVersion, &item.Key.ID, &item.Publisher, &envelope, &item.Attempt, &item.Token, &item.LeaseUntil); err != nil {
				return err
			}
			if !validObservationKey(item.Key) || !keyPattern.MatchString(item.Publisher) ||
				item.Publisher == item.Key.TargetPlugin || item.Attempt < 1 || item.Attempt > 3 ||
				len(envelope) > maxObservationEnvelopeBytes || !json.Valid([]byte(envelope)) {
				return ErrSchemaDrift
			}
			item.Envelope = json.RawMessage(envelope)
			claimed = append(claimed, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(claimed) > 0 {
			verify = func() error {
				_, err := observationLeaseDeadline(ctx, tx, queue, claimed[0].Key, token)
				return err
			}
		}
		return nil
	}, func() error {
		if err := authorize(); err != nil {
			return err
		}
		if verify != nil {
			return verify()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

const observationLeasePredicate = "target_plugin=$1 AND target_version=$2 AND observation_id=$3 AND lease_token=$4::uuid AND delivery_state='leased'"

func observationLeaseDeadline(ctx context.Context, tx *sql.Tx, queue string, key ObservationKey, token string) (time.Time, error) {
	started := time.Now()
	var micros int64
	err := tx.QueryRowContext(ctx, "SELECT (EXTRACT(EPOCH FROM (lease_until-pg_catalog.clock_timestamp()))*1000000)::bigint FROM "+queue+
		" WHERE "+observationLeasePredicate, key.TargetPlugin, key.TargetVersion, key.ID, token).Scan(&micros)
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

// Lock the actual claim before measuring its remaining time. Renewal and
// completion must both pass authorization before that original deadline.
func (s *Store) withObservationLease(ctx context.Context, key ObservationKey, token string, authorize func() error, work func(context.Context, *sql.Tx, Namespace, string) error) error {
	if !observationQueueContext(ctx) {
		return ErrScopeRequired
	}
	if !validObservationKey(key) || !uuidPattern.MatchString(token) {
		return ErrQuery
	}
	if authorize == nil {
		return ErrUnavailable
	}
	var deadline time.Time
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		queue, err := qualifiedRelation(ns, "_brain_observation_queue")
		if err != nil {
			return err
		}
		var locked string
		err = tx.QueryRowContext(ctx, "SELECT observation_id FROM "+queue+" WHERE "+observationLeasePredicate+
			" AND lease_until>pg_catalog.clock_timestamp() FOR UPDATE", key.TargetPlugin, key.TargetVersion, key.ID, token).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		deadline, err = observationLeaseDeadline(ctx, tx, queue, key, token)
		if err != nil {
			return err
		}
		return work(ctx, tx, ns, queue)
	}, func() error {
		if err := authorize(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return ErrDeliveryLease
		}
		return nil
	})
}

// RenewObservation extends a live claim without consuming another attempt.
func (s *Store) RenewObservation(ctx context.Context, key ObservationKey, token string, lease time.Duration, authorize func() error) (time.Time, error) {
	if lease < time.Second || lease > 5*time.Minute {
		return time.Time{}, ErrQuery
	}
	var until time.Time
	err := s.withObservationLease(ctx, key, token, authorize, func(ctx context.Context, tx *sql.Tx, _ Namespace, queue string) error {
		err := tx.QueryRowContext(ctx, "UPDATE "+queue+" SET lease_until=GREATEST(lease_until,pg_catalog.clock_timestamp()+($5::bigint*interval '1 millisecond')) WHERE "+
			observationLeasePredicate+" AND lease_until>pg_catalog.clock_timestamp() RETURNING lease_until", key.TargetPlugin, key.TargetVersion, key.ID, token, lease.Milliseconds()).Scan(&until)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		return err
	})
	if err != nil {
		return time.Time{}, err
	}
	return until, nil
}
