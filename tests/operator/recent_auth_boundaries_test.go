package operator_test

import (
	"errors"
	"testing"
	"time"

	"brain/internal/operator"
)

func TestRecentAuthRejectsUnboundRevokedAndExpiredActors(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	store := operator.NewStoreWithClock(func() time.Time { return now })
	digest := func(value string) string { return "digest:" + value }
	actor := operator.Actor{ID: "admin", Kind: operator.ActorOperator}
	assertDenied := func(actor operator.Actor, age time.Duration, want error) {
		t.Helper()
		if at, err := store.RequireRecentAuth(actor, age); !errors.Is(err, want) || !at.IsZero() {
			t.Fatalf("recent authentication: %v, %v; want zero timestamp and %v", at, err, want)
		}
	}
	window := operator.DefaultRecentAuthWindow
	assertDenied(actor, window, operator.ErrOperatorRequired)
	if err := store.ReauthenticateSession("unknown", "secret", digest); !errors.Is(err, operator.ErrInvalidCredentials) {
		t.Fatalf("uninitialized reauthentication: %v", err)
	}
	if _, err := store.Bootstrap("admin", "secret", digest); err != nil {
		t.Fatal(err)
	}
	assertDenied(actor, window, operator.ErrOperatorRequired)
	for _, invalid := range []operator.Actor{{}, {ID: "admin", Kind: operator.ActorUser}, {ID: "other", Kind: operator.ActorOperator}} {
		assertDenied(invalid, window, operator.ErrOperatorRequired)
	}
	if err := store.Authenticate("admin", "secret", digest); err != nil {
		t.Fatal(err)
	}
	if at, err := store.RequireRecentAuth(actor, window); err != nil || !at.Equal(now) {
		t.Fatalf("trusted authentication: %v, %v", at, err)
	}
	assertDenied(actor, 0, operator.ErrOperatorRequired)
	assertDenied(actor, -time.Second, operator.ErrOperatorRequired)
	first, err := store.IssueSession(func() string { return "first-token" })
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.IssueSession(func() string { return "second-token" })
	if err != nil {
		t.Fatal(err)
	}
	firstActor, firstOK := store.ValidateSession(first)
	secondActor, secondOK := store.ValidateSession(second)
	if !firstOK || !secondOK {
		t.Fatal("issued session rejected")
	}
	if err := store.ReauthenticateSession("", "secret", digest); !errors.Is(err, operator.ErrInvalidCredentials) {
		t.Fatalf("empty token reauthentication: %v", err)
	}
	if err := store.ReauthenticateSession(first, "secret", nil); !errors.Is(err, operator.ErrInvalidCredentials) {
		t.Fatalf("missing digest reauthentication: %v", err)
	}
	if err := store.RevokeSession(first); err != nil {
		t.Fatal(err)
	}
	assertDenied(firstActor, window, operator.ErrOperatorRequired)
	if err := store.ReauthenticateSession(first, "secret", digest); !errors.Is(err, operator.ErrInvalidSession) {
		t.Fatalf("revoked session reauthentication: %v", err)
	}
	if at, err := store.RequireRecentAuth(secondActor, window); err != nil || !at.Equal(now) {
		t.Fatalf("independent session affected by revocation: %v, %v", at, err)
	}
	now = now.Add(operator.DefaultSessionLifetime)
	assertDenied(secondActor, operator.DefaultSessionLifetime, operator.ErrOperatorRequired)
	if err := store.ReauthenticateSession(second, "secret", digest); !errors.Is(err, operator.ErrInvalidSession) {
		t.Fatalf("expired session reauthentication: %v", err)
	}
}

func TestRecentAuthTimeBoundariesAndSessionIsolation(t *testing.T) {
	now := time.Unix(2000, 0).UTC()
	store := operator.NewStoreWithClock(func() time.Time { return now })
	digest := func(value string) string { return "digest:" + value }
	if _, err := store.Bootstrap("admin", "secret", digest); err != nil {
		t.Fatal(err)
	}
	first, err := store.AuthenticateSession("admin", "secret", digest, func() string { return "first-token" })
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.AuthenticateSession("admin", "secret", digest, func() string { return "second-token" })
	if err != nil {
		t.Fatal(err)
	}
	firstActor, firstOK := store.ValidateSession(first)
	secondActor, secondOK := store.ValidateSession(second)
	if !firstOK || !secondOK {
		t.Fatal("issued session rejected")
	}
	issuedAt := now
	window := operator.DefaultRecentAuthWindow
	now = issuedAt.Add(-time.Nanosecond)
	if at, err := store.RequireRecentAuth(firstActor, window); !errors.Is(err, operator.ErrRecentAuthRequired) || !at.IsZero() {
		t.Fatalf("future authentication accepted: %v, %v", at, err)
	}
	now = issuedAt.Add(window)
	if at, err := store.RequireRecentAuth(firstActor, window); err != nil || !at.Equal(issuedAt) {
		t.Fatalf("exact recent-auth boundary: %v, %v", at, err)
	}
	now = now.Add(time.Nanosecond)
	if err := store.ReauthenticateSession(first, "wrong", digest); !errors.Is(err, operator.ErrInvalidCredentials) {
		t.Fatalf("wrong secret reauthentication: %v", err)
	}
	if at, err := store.RequireRecentAuth(firstActor, window); !errors.Is(err, operator.ErrRecentAuthRequired) || !at.IsZero() {
		t.Fatalf("failed reauthentication refreshed timestamp: %v, %v", at, err)
	}
	if err := store.ReauthenticateSession(first, "secret", digest); err != nil {
		t.Fatal(err)
	}
	if at, err := store.RequireRecentAuth(firstActor, window); err != nil || !at.Equal(now) {
		t.Fatalf("refreshed session: %v, %v", at, err)
	}
	if at, err := store.RequireRecentAuth(secondActor, window); !errors.Is(err, operator.ErrRecentAuthRequired) || !at.IsZero() {
		t.Fatalf("reauthentication refreshed another session: %v, %v", at, err)
	}
}
