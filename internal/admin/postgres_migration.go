package admin

import (
	"context"
	"database/sql"
	"time"

	"brain/internal/database"
	"brain/internal/operator"
)

// SuspendDatabaseTableExposure suspends published/server table exposure before
// destructive or type-changing migrations, requiring recent operator auth.
func (s *LifecycleService) SuspendDatabaseTableExposure(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, table string, confirmed bool) (database.MigrationResult, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.MigrationResult{}, operator.ErrInvalidOperatorAction
	}
	authAt, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow)
	if err != nil {
		return database.MigrationResult{}, err
	}
	var result database.MigrationResult
	err = s.execute(actor, "database.migration.suspend", func() error {
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			Confirmed:       confirmed,
		}
		var err error
		result, err = database.SuspendTableExposure(ctx, migrationPool, projectID, table, approval)
		return err
	})
	return result, err
}

// ApplyDestructiveDatabaseMigration runs restricted destructive or column
// type-change DDL after verifying recent operator auth, confirmation, and backup.
func (s *LifecycleService) ApplyDestructiveDatabaseMigration(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID string, definition database.MigrationDefinition, mode string, backup database.BackupPrerequisite, confirmed bool) (database.MigrationResult, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.MigrationResult{}, operator.ErrInvalidOperatorAction
	}
	authAt, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow)
	if err != nil {
		return database.MigrationResult{}, err
	}
	var result database.MigrationResult
	err = s.execute(actor, "database.migration.destructive", func() error {
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			Backup:          backup,
			Confirmed:       confirmed,
		}
		var err error
		result, err = database.ApplyDestructiveMigration(ctx, migrationPool, projectID, definition, mode, approval)
		return err
	})
	return result, err
}

// RollbackDatabaseTableSuspension restores pre-suspension exposure when an
// operator aborts a suspended migration workflow.
func (s *LifecycleService) RollbackDatabaseTableSuspension(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, table, expectedFingerprint string, confirmed bool) (database.MigrationResult, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.MigrationResult{}, operator.ErrInvalidOperatorAction
	}
	authAt, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow)
	if err != nil {
		return database.MigrationResult{}, err
	}
	var result database.MigrationResult
	err = s.execute(actor, "database.migration.rollback", func() error {
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			Confirmed:       confirmed,
		}
		var err error
		result, err = database.RollbackSuspendedExposure(ctx, migrationPool, projectID, table, expectedFingerprint, approval)
		return err
	})
	return result, err
}

// RepublishDatabaseTableExposure applies a reviewed post-migration exposure
// policy and lifts suspension after verifying recent operator authentication.
func (s *LifecycleService) RepublishDatabaseTableExposure(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, table, migrationID string, expectedVersion int64, expectedFingerprint string, reviewed database.ReadExposure, confirmed bool) (database.MigrationResult, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.MigrationResult{}, operator.ErrInvalidOperatorAction
	}
	authAt, err := s.operators.RequireRecentAuth(actor, operator.DefaultRecentAuthWindow)
	if err != nil {
		return database.MigrationResult{}, err
	}
	var result database.MigrationResult
	err = s.execute(actor, "database.migration.republish", func() error {
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			Confirmed:       confirmed,
		}
		var err error
		result, err = database.RepublishSuspendedTable(ctx, migrationPool, projectID, table, migrationID, expectedVersion, expectedFingerprint, reviewed, approval)
		return err
	})
	return result, err
}

// ReviewDatabaseMigrationAudit reads paginated durable migration audit events.
func (s *LifecycleService) ReviewDatabaseMigrationAudit(ctx context.Context, actor operator.Actor, migrationPool *sql.DB, projectID, table string, afterSeq int64, limit int) (database.MigrationAuditPage, error) {
	if s == nil || s.operators == nil || migrationPool == nil {
		return database.MigrationAuditPage{}, operator.ErrInvalidOperatorAction
	}
	var page database.MigrationAuditPage
	err := s.execute(actor, "database.migration.audit", func() error {
		var err error
		page, err = database.ReviewMigrationAudit(ctx, migrationPool, projectID, table, afterSeq, limit)
		return err
	})
	return page, err
}

// ReauthenticateAndCheckRecentAuth is a convenience helper verifying recent
// auth freshness with an explicit maxAge window.
func (s *LifecycleService) RequireRecentOperatorAuth(actor operator.Actor, maxAge time.Duration) (time.Time, error) {
	if s == nil || s.operators == nil {
		return time.Time{}, operator.ErrInvalidOperatorAction
	}
	return s.operators.RequireRecentAuth(actor, maxAge)
}
