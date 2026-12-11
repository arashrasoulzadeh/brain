package database_test

import (
	"errors"
	"fmt"
	"testing"

	"brain/internal/database"
)

func TestMutationBuildersRejectUnusableMetadata(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	base := database.WritableRelation{Relation: database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", database.VersionColumn, "value"}}, InsertColumns: []string{"id", "value"}, UpdateColumns: []string{"value"}}
	fields := map[string]interface{}{"value": "changed"}
	builders := []struct {
		name  string
		build func(database.WritableRelation) (database.Statement, error)
	}{
		{"insert", func(r database.WritableRelation) (database.Statement, error) {
			return database.BuildInsert(ns, r, fields)
		}},
		{"update", func(r database.WritableRelation) (database.Statement, error) {
			return database.BuildUpdate(ns, r, "record", 1, fields)
		}},
		{"delete", func(r database.WritableRelation) (database.Statement, error) {
			return database.BuildDelete(ns, r, "record", 1)
		}},
		{"upsert", func(r database.WritableRelation) (database.Statement, error) {
			return database.BuildUpsert(ns, r, "record", 1, fields)
		}},
	}
	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			if stmt, err := b.build(base); err != nil || stmt.SQL == "" {
				t.Fatalf("valid metadata: %v", err)
			}
			for _, tc := range []struct {
				name   string
				modify func(*database.WritableRelation)
				want   error
			}{
				{"invalid table", func(r *database.WritableRelation) { r.Name = "invalid.table" }, database.ErrIdentifier},
				{"unreadable key", func(r *database.WritableRelation) { r.ReadColumns = []string{database.VersionColumn, "value"} }, database.ErrQuery},
				{"version as key", func(r *database.WritableRelation) { r.PrimaryKey = database.VersionColumn }, database.ErrQuery},
				{"unreadable version", func(r *database.WritableRelation) { r.ReadColumns = []string{"id", "value"} }, database.ErrQuery},
			} {
				t.Run(tc.name, func(t *testing.T) {
					r := base
					tc.modify(&r)
					stmt, err := b.build(r)
					if !errors.Is(err, tc.want) || stmt.SQL != "" || len(stmt.Args) != 0 {
						t.Fatalf("invalid metadata produced statement: %v", err)
					}
				})
			}
		})
	}
	for _, tc := range []struct {
		name   string
		modify func(*database.WritableRelation)
	}{
		{"key not insertable", func(r *database.WritableRelation) { r.InsertColumns = []string{"value"} }},
		{"field not updatable", func(r *database.WritableRelation) { r.UpdateColumns = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.modify(&r)
			stmt, err := database.BuildUpsert(ns, r, "record", 1, fields)
			if !errors.Is(err, database.ErrQuery) || stmt.SQL != "" || len(stmt.Args) != 0 {
				t.Fatalf("upsert accepted one-sided permission: %v", err)
			}
		})
	}
	oversized := make(map[string]interface{}, 129)
	r := base
	r.InsertColumns = nil
	for i := 0; i < 129; i++ {
		key := fmt.Sprintf("field_%d", i)
		oversized[key] = i
		r.InsertColumns = append(r.InsertColumns, key)
	}
	if stmt, err := database.BuildInsert(ns, r, oversized); !errors.Is(err, database.ErrQuery) || stmt.SQL != "" || len(stmt.Args) != 0 {
		t.Fatalf("oversized mutation accepted: %v", err)
	}
}
