package operator_test

import (
	"errors"
	"testing"
	"time"

	"brain/internal/operator"
)

func TestOperatorRecentAuthWindowAndReauthentication(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	store := operator.NewStoreWithClock(func() time.Time { return now })
	digest := func(s string) string { return "hash:" + s }
	if _, err := store.Bootstrap("root", "secret-1", digest); err != nil {
		t.Fatal(err)
	}
	token, err := store.AuthenticateSession("root", "secret-1", digest, func() string { return "tok-1" })
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := store.ValidateSession(token)
	if !ok {
		t.Fatal("valid session rejected")
	}

	// Immediately after login, recent auth succeeds.
	authAt, err := store.RequireRecentAuth(actor, 15*time.Minute)
	if err != nil || !authAt.Equal(now) {
		t.Fatalf("expected fresh recent auth at %v, got %v %v", now, authAt, err)
	}

	// After 16 minutes, session is still valid (8h lifetime) but recent auth MUST fail.
	now = now.Add(16 * time.Minute)
	if _, ok := store.ValidateSession(token); !ok {
		t.Fatal("session expired prematurely")
	}
	if _, err := store.RequireRecentAuth(actor, 15*time.Minute); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired after 16m, got %v", err)
	}

	// Wrong secret fails reauthentication and does not refresh timestamp.
	if err := store.ReauthenticateSession(token, "wrong", digest); !errors.Is(err, operator.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if _, err := store.RequireRecentAuth(actor, 15*time.Minute); !errors.Is(err, operator.ErrRecentAuthRequired) {
		t.Fatalf("failed reauth refreshed timestamp: %v", err)
	}

	// Correct secret refreshes recent auth timestamp on the same session.
	if err := store.ReauthenticateSession(token, "secret-1", digest); err != nil {
		t.Fatalf("reauthentication failed: %v", err)
	}
	authAt, err = store.RequireRecentAuth(actor, 15*time.Minute)
	if err != nil || !authAt.Equal(now) {
		t.Fatalf("expected refreshed recent auth at %v, got %v %v", now, authAt, err)
	}
}
