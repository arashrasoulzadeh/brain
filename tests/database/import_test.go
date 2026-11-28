package database_test

import (
	"testing"

	"brain/internal/database"
)

func TestLegacyIDsAreStableAndScoped(t *testing.T) {
	id := database.LegacyRecordID("alpha", "users", 0)
	if id != database.LegacyRecordID("alpha", "users", 0) || len(id) != 36 || id[14] != '8' {
		t.Fatalf("invalid deterministic UUID %q", id)
	}
	for _, other := range []string{
		database.LegacyRecordID("beta", "users", 0),
		database.LegacyRecordID("alpha", "other", 0),
		database.LegacyRecordID("alpha", "users", 1),
	} {
		if id == other {
			t.Fatal("legacy identity collision")
		}
	}
}
