package database_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"brain/internal/database"
)

func TestMergeServerCredentialFootprints(t *testing.T) {
	read := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name", "id"}}
	update := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"name"}}
	other := database.ServerCredentialGrant{Database: "tables", Table: "items", Operation: "read", ReadColumns: []string{"id"}}
	remove := database.ServerCredentialGrant{Database: "database", Table: "other", Operation: "delete", ReadColumns: []string{"id"}}
	inputs := []database.ServerCredentialGrant{other, update, read, remove,
		{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"rank", "name"}},
		{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"_brain_version", "id"}, WriteColumns: []string{"rank", "name"}},
	}
	want := []database.ServerCredentialGrant{
		{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name", "rank"}},
		{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"_brain_version", "id"}, WriteColumns: []string{"name", "rank"}},
		remove, other,
	}
	got, err := database.MergeServerCredentialFootprints(inputs)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("merged scope = %+v, %v", got, err)
	}
	for i, j := 0, len(inputs)-1; i < j; i, j = i+1, j-1 {
		inputs[i], inputs[j] = inputs[j], inputs[i]
	}
	reversed, err := database.MergeServerCredentialFootprints(inputs)
	if err != nil || !reflect.DeepEqual(reversed, want) {
		t.Fatalf("noncanonical scope: %+v, %v", reversed, err)
	}
	// Neither the input nor the output may share mutable column storage.
	got[0].ReadColumns[0] = "changed"
	if read.ReadColumns[0] != "name" || read.ReadColumns[1] != "id" {
		t.Fatal("merge mutated input")
	}
	read.ReadColumns[0] = "changed"
	if !reflect.DeepEqual(reversed[0].ReadColumns, []string{"id", "name", "rank"}) {
		t.Fatal("input changed merged scope")
	}
}

func TestMergeServerCredentialFootprintsRejectsInvalidUnion(t *testing.T) {
	read := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id"}}
	invalid := read
	invalid.ReadColumns = []string{"id", "id"}
	oversized := read
	oversized.ReadColumns = make([]string, 128)
	for i := range oversized.ReadColumns {
		oversized.ReadColumns[i] = fmt.Sprintf("column_%d", i)
	}
	many := make([]database.ServerCredentialGrant, 129)
	for i := range many {
		many[i] = read
	}
	badWrite := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "update", WriteColumns: []string{"id"}}
	for _, tc := range []struct {
		name   string
		grants []database.ServerCredentialGrant
	}{
		{"empty", nil}, {"too many operations", many}, {"invalid individual grant", []database.ServerCredentialGrant{read, invalid}}, {"forbidden write", []database.ServerCredentialGrant{read, badWrite}}, {"union exceeds column limit", []database.ServerCredentialGrant{read, oversized}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := database.MergeServerCredentialFootprints(tc.grants)
			if !errors.Is(err, database.ErrServerCredential) || got != nil {
				t.Fatalf("invalid union returned %v, %v", got, err)
			}
		})
	}
	got, err := database.MergeServerCredentialFootprints([]database.ServerCredentialGrant{oversized, oversized})
	if err != nil || len(got) != 1 || len(got[0].ReadColumns) != 128 {
		t.Fatalf("exact column limit denied: %v", err)
	}
}
