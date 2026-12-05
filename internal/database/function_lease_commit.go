package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"brain/internal/project"
)

const MaxFunctionLeaseCommands = 16

type FunctionLeaseCommitResult struct {
	JobID   string            `json:"job_id"`
	Results []json.RawMessage `json:"results"`
}

// CommitFunctionJobWithDatabaseEffects atomically executes staged, host-validated
// database commands and completes the leased _brain_function_jobs row in ONE
// PostgreSQL transaction pinned to the authoritative project policy revision.
//
// Transaction guarantees:
//  1. The job row is locked FOR UPDATE while verifying lease_token and lease_until > clock_timestamp().
//  2. brain.async_function_origin is set to '1' transaction-locally so scoped capture
//     still emits _brain_outbox watch invalidations while suppressing recursive record triggers.
//  3. Each staged command runs under the authorized executionActor, then brain.actor_id
//     is restored to FunctionTriggerPrincipal to mark the job completed in the same tx.
//  4. If the lease expires, policy changes, or any write/guard fails, BOTH database effects
//     and job completion roll back together.
func (s *Store) CommitFunctionJobWithDatabaseEffects(
	ctx context.Context,
	jobID, leaseToken, executionActor string,
	commands []Command,
	guard func() error,
) (FunctionLeaseCommitResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != FunctionTriggerPrincipal || guard == nil ||
		jobID == "" || !uuidPattern.MatchString(leaseToken) || executionActor == "" ||
		len(commands) > MaxFunctionLeaseCommands {
		return FunctionLeaseCommitResult{}, ErrScopeRequired
	}
	if strings.HasPrefix(executionActor, "system:") {
		return FunctionLeaseCommitResult{}, ErrScopeRequired
	}
	var out FunctionLeaseCommitResult
	var leaseDeadline time.Time
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		started := time.Now()
		var micros int64
		err = tx.QueryRowContext(ctx, `SELECT (EXTRACT(EPOCH FROM (lease_until - pg_catalog.clock_timestamp())) * 1000000)::bigint
 FROM `+jobsTbl+` WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp() FOR UPDATE`,
			jobID, leaseToken).Scan(&micros)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		leaseDeadline = started.Add(time.Duration(micros) * time.Microsecond)
		if micros <= 0 || !time.Now().Before(leaseDeadline) {
			return ErrDeliveryLease
		}

		results := make([]json.RawMessage, 0, len(commands))
		if len(commands) > 0 {
			// Mark async origin so _brain_capture_scoped_v1 still notifies realtime watches
			// while suppressing recursive record-change trigger fanout.
			if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.async_function_origin','1',true),
 pg_catalog.set_config('brain.actor_id',$1,true)`, executionActor); err != nil {
				return err
			}
			for _, cmd := range commands {
				raw, err := cmd.Execute(ctx, tx, ns, executionActor)
				if err != nil {
					return err
				}
				results = append(results, raw)
			}
			if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.actor_id',$1,true),
 pg_catalog.set_config('brain.async_function_origin','',true)`, FunctionTriggerPrincipal); err != nil {
				return err
			}
		}

		res, err := tx.ExecContext(ctx, `UPDATE `+jobsTbl+`
 SET state='completed', lease_token=NULL, lease_until=NULL, finished_at=pg_catalog.clock_timestamp(), failure_code=NULL
 WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp()`,
			jobID, leaseToken)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			return ErrDeliveryLease
		}
		out = FunctionLeaseCommitResult{JobID: jobID, Results: results}
		return nil
	}, func() error {
		if err := guard(); err != nil {
			return err
		}
		if !time.Now().Before(leaseDeadline) {
			return ErrDeliveryLease
		}
		return nil
	})
	if err != nil {
		return FunctionLeaseCommitResult{}, err
	}
	return out, nil
}
