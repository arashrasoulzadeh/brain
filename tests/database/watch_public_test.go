package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestWatchMatchesPublicAuthenticatedAndOwnerModes(t *testing.T) {
	fp := strings.Repeat("a", 64)
	pubEvent := database.ChangeLease{
		Table:         "announcements",
		Operation:     "INSERT",
		Scoped:        true,
		ScopeRevision: 1,
		Fingerprint:   fp,
		NewScope:      &database.ChangeScope{Mode: "public"},
	}
	pubScope := database.WatchScope{Revision: 1, Fingerprint: fp, Mode: "public"}
	if !database.WatchMatchesChange("alpha", "public", pubScope, pubEvent) {
		t.Fatal("public watch did not match public change")
	}
	// Authenticated user watch scope must not match public mode mismatch.
	authScope := database.WatchScope{Revision: 1, Fingerprint: fp, Mode: "authenticated"}
	if database.WatchMatchesChange("alpha", "user:alpha:alice", authScope, pubEvent) {
		t.Fatal("authenticated watch matched public change mode")
	}
	// Stale revision must not match public watch.
	stale := pubEvent
	stale.ScopeRevision = 2
	if database.WatchMatchesChange("alpha", "public", pubScope, stale) {
		t.Fatal("public watch matched stale revision")
	}
	// Private event must not match public watch.
	priv := pubEvent
	priv.NewScope = &database.ChangeScope{Mode: "private"}
	if database.WatchMatchesChange("alpha", "public", pubScope, priv) {
		t.Fatal("public watch matched private change")
	}
}
