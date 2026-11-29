package database

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"brain/internal/project"
)

// WithLeasedChange holds the actual PostgreSQL event row and shared project
// migration lock through an idempotent external handoff. This does not mark
// the event delivered. The caller must acknowledge only after the external
// durable transaction succeeds, using the existing fenced FinishChange.
func (s *Store) WithLeasedChange(ctx context.Context, expected ChangeLease, authorize func() error, handoff func(context.Context) error) error {
	if !deliveryContext(ctx) || authorize == nil || handoff == nil {
		return ErrScopeRequired
	}
	if !expected.Scoped || !validFingerprint(expected.Fingerprint) || !uuidPattern.MatchString(expected.Token) || expected.ScopeRevision < 0 {
		return ErrScopeRequired
	}
	caller, _ := project.CallerFromContext(ctx)
	id, err := StableChangeID(caller.ProjectID, expected)
	if err != nil {
		return err
	}
	if err := authorize(); err != nil {
		return err
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		var actual ChangeLease
		var revision sql.NullInt64
		var fingerprint sql.NullString
		var oldRaw, newRaw []byte
		err = tx.QueryRowContext(ctx, "SELECT sequence,table_name,operation,record_id,record_version,occurred_at,scope_revision,scope_fingerprint,scope_old,scope_new FROM "+outbox+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp() FOR SHARE", expected.Sequence, expected.Token).
			Scan(&actual.Sequence, &actual.Table, &actual.Operation, &actual.RecordID, &actual.RecordVersion, &actual.OccurredAt, &revision, &fingerprint, &oldRaw, &newRaw)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		actualID, err := StableChangeID(caller.ProjectID, actual)
		if err != nil || actualID != id || !revision.Valid || revision.Int64 != expected.ScopeRevision || !fingerprint.Valid || fingerprint.String != expected.Fingerprint {
			return ErrSchemaDrift
		}
		oldScope, err := decodeChangeScope(ns, oldRaw)
		if err != nil {
			return err
		}
		newScope, err := decodeChangeScope(ns, newRaw)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(oldScope, expected.OldScope) || !reflect.DeepEqual(newScope, expected.NewScope) ||
			(actual.Operation != "INSERT") != (oldScope != nil) || (actual.Operation != "DELETE") != (newScope != nil) {
			return ErrSchemaDrift
		}
		table, err := Inspect(ctx, tx, ns, actual.Table)
		if err != nil {
			return err
		}
		policy, err := storedReadExposure(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		for _, scope := range []*ChangeScope{oldScope, newScope} {
			if scope != nil && scope.Mode != "private" && scope.Mode != policy.Mode {
				return ErrSchemaDrift
			}
		}
		version, current, err := registeredFingerprint(ctx, tx, ns, actual.Table)
		if err != nil || version != revision.Int64 || current != fingerprint.String {
			return ErrSchemaDrift
		}
		if err := authorize(); err != nil {
			return err
		}
		deadline, err := liveChangeLeaseDeadline(ctx, tx, outbox, actual.Sequence, expected.Token)
		if err != nil {
			return err
		}
		handoffCtx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		if err := handoffCtx.Err(); err != nil {
			return err
		}
		return handoff(handoffCtx)
	}, authorize)
}
