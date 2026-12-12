package project_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

func TestSQLiteAmbiguousProjectNamespaceFailsClosed(t *testing.T) {
	for _, active := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "projects.sqlite")
		store, err := project.NewSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = raw.Close() })
		if _, err := raw.Exec(`INSERT INTO projects(id,active,name,slug) VALUES ('alpha',1,'Alpha','alpha-public'),('beta',?,'Beta','alpha'),('gamma',1,'Gamma','gamma')`, active); err != nil {
			t.Fatal(err)
		}
		assertAmbiguousNamespace(t, store)
	}
}
