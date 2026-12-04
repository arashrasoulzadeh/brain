package database

import (
	"context"
	"database/sql"
)

// WithinServerCredentialFence serializes a trusted host transaction with
// credential rotation and revocation for one operation footprint.
func (s *Store) WithinServerCredentialFence(ctx context.Context, binding ServerCredentialBinding, request ServerCredentialGrant, work func(context.Context, *sql.Tx, Namespace) error, guard func() error) error {
	return s.WithinServerCredentialScope(ctx, binding, []ServerCredentialGrant{request}, work, guard)
}

// WithinServerCredentialScope checks all distinct operation footprints against
// one locked durable credential row before executing any work. The callback
// is trusted host code only and must use this transaction for every effect.
// This primitive does not itself confer application row access or replace
// independent broker authorization. Repeated operations on one resource must
// be merged into one complete footprint by the caller before admission.
func (s *Store) WithinServerCredentialScope(ctx context.Context, binding ServerCredentialBinding, requests []ServerCredentialGrant, work func(context.Context, *sql.Tx, Namespace) error, guard func() error) error {
	if work == nil || guard == nil {
		return ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) || !validateServerCredentialScope(requests) {
		return ErrServerCredential
	}
	requests = cloneServerCredentialScope(requests)
	return s.withinPreparedServerCredentialScope(ctx, binding, func(context.Context, *sql.Tx, Namespace, []byte) ([]ServerCredentialGrant, error) {
		return requests, nil
	}, work, guard)
}

// withinPreparedServerCredentialScope locks the live credential before catalog
// preparation, authorizes the resulting immutable footprint, then runs work.
// Preparation is trusted host code and must not perform application effects.
func (s *Store) withinPreparedServerCredentialScope(ctx context.Context, binding ServerCredentialBinding, prepare func(context.Context, *sql.Tx, Namespace, []byte) ([]ServerCredentialGrant, error), work func(context.Context, *sql.Tx, Namespace) error, guard func() error) error {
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
		encoded, err := readServerCredentialRow(ctx, tx, table, binding, true)
		if err != nil {
			return err
		}
		requests, err := prepare(ctx, tx, ns, encoded)
		if err != nil {
			return err
		}
		if !validateServerCredentialScope(requests) || !allowsStoredServerCredentialScope(encoded, requests) {
			return ErrServerCredential
		}
		requests = cloneServerCredentialScope(requests)
		// Receipt rows have an additional restrictive policy. Bind the
		// logical ID only after validating the live credential and scope.
		if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.credential_receipt_id',$1,true)", binding.ID); err != nil {
			return ErrUnavailable
		}
		// Recheck the exact same immutable footprint, without repeating work.
		recheck = func() error {
			return checkServerCredentialRow(ctx, tx, table, binding, requests, false)
		}
		return work(ctx, tx, ns)
	})
}

// WithinServerCredentialBatch merges repeated host-compiled operation
// footprints before entering the same durable credential fence. No work may
// run until the entire union is authorized. This does not grant application
// row access; the caller must independently authorize all effects and use
// only the supplied transaction for trusted host work.
func (s *Store) WithinServerCredentialBatch(ctx context.Context, binding ServerCredentialBinding, operations []ServerCredentialGrant, work func(context.Context, *sql.Tx, Namespace) error, guard func() error) error {
	if work == nil || guard == nil {
		return ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return ErrServerCredential
	}
	requests, err := MergeServerCredentialFootprints(operations)
	if err != nil {
		return err
	}
	return s.WithinServerCredentialScope(ctx, binding, requests, work, guard)
}
