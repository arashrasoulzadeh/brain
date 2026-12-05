package admin

import (
	"context"
	"database/sql"
	"time"

	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/project"
)

// IssueDatabaseServerCredential mints a host-only database server credential
// after verifying recent operator authentication and explicit confirmation.
func (s *LifecycleService) IssueDatabaseServerCredential(ctx context.Context, actor operator.Actor, store *database.Store, projectID string, scope []database.ServerCredentialGrant, ttl time.Duration, confirmed bool) (database.ServerCredentialBinding, string, error) {
	if s == nil || s.operators == nil || store == nil || !confirmed {
		return database.ServerCredentialBinding{}, "", operator.ErrInvalidOperatorAction
	}
	if _, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow); err != nil {
		return database.ServerCredentialBinding{}, "", err
	}
	var binding database.ServerCredentialBinding
	var bearer string
	err := s.execute(actor, "database.credential.issue", func() error {
		var err error
		binding, bearer, err = store.IssueServerCredential(project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal), scope, ttl, func() error {
			return s.operators.AuthorizeAction(actor, "database.credential.issue")
		})
		return err
	})
	return binding, bearer, err
}

// RotateDatabaseServerCredential replaces the secret of an active server
// credential atomically with no overlap, requiring recent operator auth.
func (s *LifecycleService) RotateDatabaseServerCredential(ctx context.Context, actor operator.Actor, store *database.Store, projectID string, current database.ServerCredentialBinding, ttl time.Duration, confirmed bool) (database.ServerCredentialBinding, string, error) {
	if s == nil || s.operators == nil || store == nil || !confirmed {
		return database.ServerCredentialBinding{}, "", operator.ErrInvalidOperatorAction
	}
	if _, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow); err != nil {
		return database.ServerCredentialBinding{}, "", err
	}
	var rotated database.ServerCredentialBinding
	var bearer string
	err := s.execute(actor, "database.credential.rotate", func() error {
		var err error
		rotated, bearer, err = store.RotateServerCredential(project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal), current, ttl, func() error {
			return s.operators.AuthorizeAction(actor, "database.credential.rotate")
		})
		return err
	})
	return rotated, bearer, err
}

// RevokeDatabaseServerCredential permanently revokes the reviewed credential
// generation under the separate migration connection.
func (s *LifecycleService) RevokeDatabaseServerCredential(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, credentialID string, expectedGeneration int64, confirmed bool) error {
	if s == nil || s.operators == nil || migrationPool == nil || !confirmed {
		return operator.ErrInvalidOperatorAction
	}
	if _, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow); err != nil {
		return err
	}
	return s.execute(actor, "database.credential.revoke", func() error {
		return database.RevokeOfflineServerCredential(ctx, migrationPool, projectID, credentialID, expectedGeneration)
	})
}

// ReviewDatabaseServerCredentialInventory lists non-secret credential metadata.
func (s *LifecycleService) ReviewDatabaseServerCredentialInventory(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, after string, limit int) (database.ServerCredentialInventoryPage, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.ServerCredentialInventoryPage{}, operator.ErrInvalidOperatorAction
	}
	var page database.ServerCredentialInventoryPage
	err := s.execute(actor, "database.credential.inventory", func() error {
		var err error
		page, err = database.ReviewServerCredentialInventory(ctx, migrationPool, projectID, after, limit)
		return err
	})
	return page, err
}

// ReviewDatabaseServerCredentialAudit lists non-secret credential lifecycle events.
func (s *LifecycleService) ReviewDatabaseServerCredentialAudit(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, credentialID string, after int64, limit int) (database.ServerCredentialAuditPage, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.ServerCredentialAuditPage{}, operator.ErrInvalidOperatorAction
	}
	var page database.ServerCredentialAuditPage
	err := s.execute(actor, "database.credential.audit", func() error {
		var err error
		page, err = database.ReviewServerCredentialAudit(ctx, migrationPool, projectID, credentialID, after, limit)
		return err
	})
	return page, err
}

// ReclaimDatabaseServerCredentialReceipts reclaims idempotency receipts for
// revoked server credentials after verifying recent operator authentication.
func (s *LifecycleService) ReclaimDatabaseServerCredentialReceipts(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID string, limit int, confirmed bool) (int64, error) {
	if s == nil || s.operators == nil || migrationPool == nil || !confirmed {
		return 0, operator.ErrInvalidOperatorAction
	}
	if _, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow); err != nil {
		return 0, err
	}
	var count int64
	err := s.execute(actor, "database.credential.reclaim", func() error {
		var err error
		count, err = database.ReclaimRevokedServerCredentialReceipts(ctx, migrationPool, projectID, limit)
		return err
	})
	return count, err
}
