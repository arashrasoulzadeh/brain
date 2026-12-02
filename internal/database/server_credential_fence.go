package database

import (
	"context"
	"database/sql"
	"slices"
)

// WithinServerCredentialFence serializes a trusted host transaction with
// credential rotation and revocation. Its callback is host code only and must
// use the same transaction for every effect. The credential management actor
// remains unchanged; this primitive does not confer access to application rows
// or replace the broker's independent authorization of the complete footprint.
func (s *Store) WithinServerCredentialFence(ctx context.Context, binding ServerCredentialBinding, request ServerCredentialGrant, work func(context.Context, *sql.Tx, Namespace) error, guard func() error) error {
	if work == nil || guard == nil {
		return ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) || !validServerCredentialGrant(request) {
		return ErrServerCredential
	}
	// The footprint must remain fixed through both authorization checks.
	request.ReadColumns = slices.Clone(request.ReadColumns)
	request.WriteColumns = slices.Clone(request.WriteColumns)
	ns, err := Names(binding.ProjectID)
	if err != nil {
		return err
	}
	var recheck func() error
	// PostgreSQL row locks require a read-write transaction. FOR SHARE
	// conflicts with updates to revoked, generation and expiration fields.
	return s.withServerCredentials(ctx, false, func() error {
		if err := guard(); err != nil {
			return err
		}
		if recheck != nil {
			return recheck()
		}
		return nil
	}, func(ctx context.Context, tx *sql.Tx, table string) error {
		if err := checkServerCredentialRow(ctx, tx, table, binding, request, true); err != nil {
			return err
		}
		// The lock is retained until commit/rollback. Recheck expiry and scope
		// after the external commit guard, without executing the work twice.
		recheck = func() error {
			return checkServerCredentialRow(ctx, tx, table, binding, request, false)
		}
		return work(ctx, tx, ns)
	})
}
