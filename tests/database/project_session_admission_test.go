package database_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func TestPersistedSessionAdmission(t *testing.T) {
	var store *database.Store
	ctx := context.Background()
	auth := project.WithCaller(ctx, "alpha", database.ProjectSessionPrincipal)
	operator := project.WithCaller(ctx, "alpha", "operator:fixture")
	user := project.WithCaller(ctx, "alpha", "user:alpha:alice")
	digest := strings.Repeat("a", 64)
	snapshot := database.ProjectPolicySnapshot{ProjectID: "alpha", Revision: "00000000-0000-4000-8000-000000000001"}
	unexpected := func(database.ProjectPolicySnapshot) error {
		t.Fatal("invalid session request reached policy authorization")
		return nil
	}
	for _, tc := range []struct {
		name      string
		caller    context.Context
		digest    string
		authorize func(database.ProjectPolicySnapshot) error
	}{
		{"no caller", ctx, digest, unexpected},
		{"nil context", nil, digest, unexpected},
		{"operator", operator, digest, unexpected},
		{"user", user, digest, unexpected},
		{"missing digest", auth, "", unexpected},
		{"short digest", auth, digest[:63], unexpected},
		{"uppercase digest", auth, strings.ToUpper(digest), unexpected},
		{"nonhex digest", auth, strings.Repeat("g", 64), unexpected},
		{"missing guard", auth, digest, nil},
	} {
		t.Run("authenticate/"+tc.name, func(t *testing.T) {
			binding, err := store.AuthenticateProjectSession(tc.caller, snapshot, tc.digest, tc.authorize)
			if binding != (database.ProjectSessionBinding{}) || !errors.Is(err, database.ErrScopeRequired) {
				t.Fatalf("invalid authentication returned a binding: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name      string
		caller    context.Context
		username  string
		suspend   bool
		authorize func(database.ProjectPolicySnapshot) error
	}{
		{"no caller", ctx, "alice", false, unexpected},
		{"session principal", auth, "alice", false, unexpected},
		{"user", user, "alice", false, unexpected},
		{"empty operator", project.WithCaller(ctx, "alpha", "operator:"), "alice", false, unexpected},
		{"oversized operator", project.WithCaller(ctx, "alpha", "operator:"+strings.Repeat("a", 504)), "alice", false, unexpected},
		{"empty username", operator, "", false, unexpected},
		{"invalid username", operator, "alice/bob", false, unexpected},
		{"oversized username", operator, strings.Repeat("a", 129), false, unexpected},
		{"guest suspension", operator, "guest-fixture", true, unexpected},
		{"missing guard", operator, "alice", false, nil},
	} {
		t.Run("revoke/"+tc.name, func(t *testing.T) {
			if count, err := store.RevokeProjectUserSessions(tc.caller, snapshot, tc.username, tc.suspend, tc.authorize); count != 0 || !errors.Is(err, database.ErrScopeRequired) {
				t.Fatalf("invalid revocation returned %d, %v", count, err)
			}
		})
	}
	// Public identity fields alone must never create a verified session pin.
	forged := database.ProjectSessionBinding{ProjectID: "alpha", Username: "alice"}
	for _, caller := range []context.Context{nil, ctx, user, operator, project.WithCaller(ctx, "beta", "user:beta:alice")} {
		if pinned, err := database.WithPinnedProjectSession(caller, forged); pinned != nil || !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("unauthenticated session pin admitted: %v", err)
		}
	}
}
