package admin_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/database"
	"brain/internal/operator"
)

func TestAdminDestructiveMigrationRequiresRecentOperatorAuth(t *testing.T) {
	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	ops := operator.NewStoreWithClock(func() time.Time { return now })
	digest := func(s string) string { return "hash:" + s }
	if _, err := ops.Bootstrap("root", "secret", digest); err != nil {
		t.Fatal(err)
	}
	token, err := ops.AuthenticateSession("root", "secret", digest, func() string { return "tok-admin-mig" })
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := ops.ValidateSession(token)
	if !ok {
		t.Fatal("valid session rejected")
	}
	service := admin.NewLifecycleService(ops, nil)

	// Fresh auth passes RequireRecentOperatorAuth.
	if _, err := service.RequireRecentOperatorAuth(actor, operator.DefaultRecentAuthWindow); err != nil {
		t.Fatalf("fresh recent auth failed: %v", err)
	}

	// Stale auth (20m) blocks suspend, apply, rollback, and republish BEFORE touching DB.
	now = now.Add(20 * time.Minute)
	dummyPool := &sql.DB{}
	if _, err := service.SuspendDatabaseTableExposure(context.Background(), actor, dummyPool, "alpha", "items", true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on suspend, got %v", err)
	}
	if _, err := service.ApplyDestructiveDatabaseMigration(context.Background(), actor, dummyPool, "alpha", database.MigrationDefinition{}, "apply", database.BackupPrerequisite{}, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on apply, got %v", err)
	}
	if _, err := service.RollbackDatabaseTableSuspension(context.Background(), actor, dummyPool, "alpha", "items", "", true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on rollback, got %v", err)
	}
	if _, err := service.RepublishDatabaseTableExposure(context.Background(), actor, dummyPool, "alpha", "items", "m1", 1, "", database.ReadExposure{}, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on republish, got %v", err)
	}
}
