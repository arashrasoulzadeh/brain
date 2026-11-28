package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestScopedCaptureRequiresReviewedMigration(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := ownerWriteTable()
	definition := database.MigrationDefinition{ID: "scope-capture", Version: 1, Table: table.Name, ExpectedFingerprint: strings.Repeat("a", 64), Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}}}
	plan, err := database.BuildMigrationPlan(ns, table, definition)
	if err != nil || len(plan) != 2 || !strings.Contains(plan[0], `DROP TRIGGER "_brain_capture" ON`) || !strings.Contains(plan[1], `"_brain_capture_scoped_v1"()`) {
		t.Fatalf("scoped capture migration: %#v %v", plan, err)
	}
	definition.Steps[0].Name = "attacker"
	if _, err := database.BuildMigrationPlan(ns, table, definition); err == nil {
		t.Fatal("accepted capture migration with extra fields")
	}
	definition.Steps = []database.MigrationStep{{Kind: "enable_scoped_capture"}, {Kind: "rename_column", Name: "name", NewName: "label"}}
	if _, err := database.BuildMigrationPlan(ns, table, definition); err == nil {
		t.Fatal("capture migration mixed with other DDL")
	}
}

func TestCapturedScopesAreOnlyAudienceCandidates(t *testing.T) {
	cases := []struct {
		principal string
		scope     database.ChangeScope
		want      bool
	}{
		{"public", database.ChangeScope{Mode: "public"}, true},
		{"user:alpha:alice", database.ChangeScope{Mode: "public"}, false},
		{"user:alpha:alice", database.ChangeScope{Mode: "authenticated"}, true},
		{"user:beta:alice", database.ChangeScope{Mode: "authenticated"}, false},
		{"user:alpha:", database.ChangeScope{Mode: "authenticated"}, false},
		{"public", database.ChangeScope{Mode: "authenticated"}, false},
		{"user:alpha:alice", database.ChangeScope{Mode: "owner", Owner: "alpha:alice"}, true},
		{"user:alpha:bob", database.ChangeScope{Mode: "owner", Owner: "alpha:alice"}, false},
		{"user:beta:alice", database.ChangeScope{Mode: "owner", Owner: "beta:alice"}, false},
		{"user:alpha:alice", database.ChangeScope{Mode: "owner", Owner: "alpha:alice:extra"}, false},
		{"public", database.ChangeScope{Mode: "public", Owner: "alpha:alice"}, false},
		{"operator:root", database.ChangeScope{Mode: "private"}, false},
		{"user:alpha:alice", database.ChangeScope{Mode: "unknown"}, false},
	}
	for _, c := range cases {
		if got := database.ChangeScopeMatches("alpha", c.principal, &c.scope); got != c.want {
			t.Fatalf("scope candidate mismatch: %#v got %v", c, got)
		}
	}
	if database.ChangeScopeMatches("alpha", "public", nil) {
		t.Fatal("unscoped event matched an audience")
	}
}
