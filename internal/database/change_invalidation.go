package database

import (
	"context"
	"database/sql"
	"errors"

	"brain/internal/project"
)

// TableInvalidation deliberately omits record IDs, contents, old/new
// owners, versions, and the global outbox sequence. Clients must requery
// through the current published read policy.
type TableInvalidation struct {
	Table string `json:"table"`
}

// PrepareInvalidation resolves the actual leased event under the delivery
// principal and checks the current publication. authorize must recheck the
// recipient's live session, broker operation, and exact table grant. This
// is a host primitive; it is not itself a transport or a subscription ticket.
func (s *Store) PrepareInvalidation(ctx context.Context, sequence int64, token, principal string, authorize func(table string) error) (TableInvalidation, error) {
	if !deliveryContext(ctx) || authorize == nil {
		return TableInvalidation{}, ErrScopeRequired
	}
	if sequence < 1 || !uuidPattern.MatchString(token) {
		return TableInvalidation{}, ErrQuery
	}
	caller, _ := project.CallerFromContext(ctx)
	var result TableInvalidation
	var verifyLease func() error
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		outbox, err := qualifiedRelation(ns, "_brain_outbox")
		if err != nil {
			return err
		}
		var table, operation string
		var revision sql.NullInt64
		var fingerprint sql.NullString
		var oldRaw, newRaw []byte
		err = tx.QueryRowContext(ctx, "SELECT table_name,operation,scope_revision,scope_fingerprint,scope_old,scope_new FROM "+outbox+
			" WHERE sequence=$1 AND lease_token=$2::uuid AND delivery_state='leased' AND lease_until>pg_catalog.clock_timestamp() FOR SHARE", sequence, token).
			Scan(&table, &operation, &revision, &fingerprint, &oldRaw, &newRaw)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		if !revision.Valid || revision.Int64 < 0 || !fingerprint.Valid || !validFingerprint(fingerprint.String) {
			return ErrScopeRequired
		}
		oldScope, err := decodeChangeScope(ns, oldRaw)
		if err != nil {
			return err
		}
		newScope, err := decodeChangeScope(ns, newRaw)
		if err != nil {
			return err
		}
		if (operation != "INSERT") != (oldScope != nil) || (operation != "DELETE") != (newScope != nil) {
			return ErrSchemaDrift
		}
		if !ChangeScopeMatches(caller.ProjectID, principal, oldScope) && !ChangeScopeMatches(caller.ProjectID, principal, newScope) {
			return ErrScopeRequired
		}
		current, err := Inspect(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		version, actual, err := registeredFingerprint(ctx, tx, ns, table)
		if err != nil || version != revision.Int64 || actual != fingerprint.String {
			return ErrSchemaDrift
		}
		policy, err := storedReadExposure(ctx, tx, ns, current)
		if err != nil {
			return err
		}
		if policy.Mode == "private" {
			return ErrScopeRequired
		}
		for _, scope := range []*ChangeScope{oldScope, newScope} {
			if scope != nil && scope.Mode != "private" && scope.Mode != policy.Mode {
				return ErrSchemaDrift
			}
		}
		if err := authorize(table); err != nil {
			return err
		}
		verifyLease = func() error {
			_, err := liveChangeLeaseDeadline(ctx, tx, outbox, sequence, token)
			return err
		}
		if err := verifyLease(); err != nil {
			return err
		}
		result.Table = table
		return nil
	}, func() error {
		if err := authorize(result.Table); err != nil {
			return err
		}
		return verifyLease()
	})
	if err != nil {
		return TableInvalidation{}, err
	}
	return result, nil
}
