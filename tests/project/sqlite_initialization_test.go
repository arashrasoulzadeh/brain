package project_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"brain/internal/project"
)

func TestSQLiteProjectInitializationRejectsIncompatibleSchema(t *testing.T) {
	for _, tc := range []struct {
		name, reason  string
		setup, repair []string
	}{
		{
			name: "view instead of table", reason: "view",
			setup: []string{
				`CREATE TABLE legacy_projects(id TEXT PRIMARY KEY, active INTEGER NOT NULL)`,
				`INSERT INTO legacy_projects VALUES ('alpha',1),('beta',0)`,
				`CREATE VIEW projects AS SELECT id,active FROM legacy_projects`,
			},
			repair: []string{`DROP VIEW projects`, `ALTER TABLE legacy_projects RENAME TO projects`},
		},
		{
			name: "duplicate persisted slugs", reason: "UNIQUE constraint failed",
			setup: []string{
				`CREATE TABLE projects(id TEXT PRIMARY KEY, active INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '', slug TEXT NOT NULL DEFAULT '', settings TEXT NOT NULL DEFAULT '{}')`,
				`INSERT INTO projects(id,active,name,slug) VALUES ('alpha',1,'Alpha','shared'),('beta',0,'Beta','shared')`,
			},
			repair: []string{`UPDATE projects SET slug=id`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "projects.sqlite")
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			for _, statement := range tc.setup {
				if _, err := raw.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			store, err := project.NewSQLiteStore(path)
			if store != nil {
				_ = store.Close()
				t.Fatal("incompatible schema returned a usable store")
			}
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected initialization failure containing %q, got %v", tc.reason, err)
			}
			for id, want := range map[string]bool{"alpha": true, "beta": false} {
				var active bool
				if err := raw.QueryRow(`SELECT active FROM projects WHERE id=?`, id).Scan(&active); err != nil || active != want {
					t.Fatalf("initialization changed existing project %q: active=%v, err=%v", id, active, err)
				}
			}
			for _, statement := range tc.repair {
				if _, err := raw.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			store, err = project.NewSQLiteStore(path)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			if p, err := store.ResolveNamespace("alpha"); err != nil || p.ID != "alpha" || !p.Active {
				t.Fatalf("active project after repair: %+v, %v", p, err)
			}
			if _, err := store.ResolveNamespace("beta"); !errors.Is(err, project.ErrInactive) {
				t.Fatalf("inactive project after repair: %v", err)
			}
			if got := store.List(); len(got) != 2 || got[0].ID != "alpha" || got[1].ID != "beta" {
				t.Fatalf("unexpected inventory after repair: %+v", got)
			}
			if err := store.CreateWithDetails("gamma", "Gamma", "alpha", nil); !errors.Is(err, project.ErrDuplicate) {
				t.Fatalf("repaired namespace accepted a collision: %v", err)
			}
		})
	}
}
