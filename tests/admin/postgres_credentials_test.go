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

func TestAdminServerCredentialManagementRequiresRecentAuthAndConfirmation(t *testing.T) {
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	ops := operator.NewStoreWithClock(func() time.Time { return now })
	digest := func(s string) string { return "hash:" + s }
	if _, err := ops.Bootstrap("root", "secret", digest); err != nil {
		t.Fatal(err)
	}
	token, err := ops.AuthenticateSession("root", "secret", digest, func() string { return "tok-cred-mgmt" })
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := ops.ValidateSession(token)
	if !ok {
		t.Fatal("session invalid")
	}
	svc := admin.NewLifecycleService(ops, nil)
	dummyPool := &sql.DB{}

	// Unconfirmed mutation fails closed before touching DB.
	if _, _, err := svc.IssueDatabaseServerCredential(context.Background(), actor, &database.Store{}, "alpha", []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read"}}, time.Hour, false); !errors.Is(err, operator.ErrInvalidOperatorAction) {
		t.Fatalf("expected ErrInvalidOperatorAction when unconfirmed, got %v", err)
	}

	// Stale auth (>15m) fails closed on issue, rotate, revoke, reclaim.
	now = now.Add(20 * time.Minute)
	if _, _, err := svc.IssueDatabaseServerCredential(context.Background(), actor, &database.Store{}, "alpha", []database.ServerCredentialGrant{{Database: "database", Table: "items", Operation: "read"}}, time.Hour, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on issue, got %v", err)
	}
	if _, _, err := svc.RotateDatabaseServerCredential(context.Background(), actor, &database.Store{}, "alpha", database.ServerCredentialBinding{}, time.Hour, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on rotate, got %v", err)
	}
	if err := svc.RevokeDatabaseServerCredential(context.Background(), actor, dummyPool, "alpha", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on revoke, got %v", err)
	}
	if _, err := svc.ReclaimDatabaseServerCredentialReceipts(context.Background(), actor, dummyPool, "alpha", 10, true); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired on reclaim, got %v", err)
	}
}
