package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestWatchMatchesOwnershipTransferAndPublicationIdentity(t *testing.T) {
	scope := database.WatchScope{Revision: 3, Fingerprint: strings.Repeat("a", 64), Mode: "owner"}
	event := database.ChangeLease{Scoped: true, ScopeRevision: 3, Fingerprint: scope.Fingerprint, Operation: "UPDATE",
		OldScope: &database.ChangeScope{Mode: "owner", Owner: "alpha:alice"},
		NewScope: &database.ChangeScope{Mode: "owner", Owner: "alpha:bob"}}
	for _, principal := range []string{"user:alpha:alice", "user:alpha:bob"} {
		if !database.WatchMatchesChange("alpha", principal, scope, event) {
			t.Fatalf("transfer missed %s", principal)
		}
	}
	for _, principal := range []string{"user:alpha:charlie", "user:beta:alice", "public", "operator:root"} {
		if database.WatchMatchesChange("alpha", principal, scope, event) {
			t.Fatalf("unrelated audience %s", principal)
		}
	}
	older := scope
	older.Revision--
	if database.WatchMatchesChange("alpha", "user:alpha:alice", older, event) {
		t.Fatal("stale publication admitted")
	}
	event.NewScope.Mode = "authenticated"
	if database.WatchMatchesChange("alpha", "user:alpha:alice", scope, event) {
		t.Fatal("mixed publication modes admitted")
	}
	event.NewScope = nil
	if database.WatchMatchesChange("alpha", "user:alpha:alice", scope, event) {
		t.Fatal("malformed update admitted")
	}
}

func TestWatchMatchesAuthenticatedAndPrivateChanges(t *testing.T) {
	scope := database.WatchScope{Revision: 0, Fingerprint: strings.Repeat("b", 64), Mode: "authenticated"}
	event := database.ChangeLease{Scoped: true, ScopeRevision: 0, Fingerprint: scope.Fingerprint, Operation: "INSERT",
		NewScope: &database.ChangeScope{Mode: "authenticated"}}
	if !database.WatchMatchesChange("alpha", "user:alpha:alice", scope, event) || database.WatchMatchesChange("alpha", "public", scope, event) {
		t.Fatal("authenticated audience mismatch")
	}
	event.NewScope.Mode = "private"
	if database.WatchMatchesChange("alpha", "user:alpha:alice", scope, event) {
		t.Fatal("private change leaked")
	}
	event.NewScope.Mode = "authenticated"
	event.Scoped = false
	if database.WatchMatchesChange("alpha", "user:alpha:alice", scope, event) {
		t.Fatal("legacy event leaked")
	}
}
