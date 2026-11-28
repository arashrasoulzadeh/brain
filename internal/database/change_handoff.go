package database

import (
	"context"
	"database/sql"
	"errors"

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
		err = tx.QueryRowContext(ctx, "SELECT sequence,table_name,operation,record_id,record_version,occurred_at,scope_revision,scope_fingerprint FROM "+outbox+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.statement_timestamp() FOR SHARE", expected.Sequence, expected.Token).
			Scan(&actual.Sequence, &actual.Table, &actual.Operation, &actual.RecordID, &actual.RecordVersion, &actual.OccurredAt, &revision, &fingerprint)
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
		if _, err := Inspect(ctx, tx, ns, actual.Table); err != nil {
			return err
		}
		version, current, err := registeredFingerprint(ctx, tx, ns, actual.Table)
		if err != nil || version != revision.Int64 || current != fingerprint.String {
			return ErrSchemaDrift
		}
		if err := authorize(); err != nil {
			return err
		}
		return handoff(ctx)
	}, authorize)
}
