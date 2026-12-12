package project_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

func TestSQLiteNamespaceWriteConstraintFailurePreservesProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CreateWithDetails("alpha", "Alpha", "alpha-public", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("beta", "Beta", "beta-public", map[string]any{"region": "eu"}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	// Inject a real database-level constraint outside the namespace predicate
	// to exercise the fallback without timing a concurrent SQL writer.
	if _, err := raw.Exec(`CREATE UNIQUE INDEX test_projects_name_unique ON projects(name)`); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("gamma", "Alpha", "gamma-public", nil); !errors.Is(err, project.ErrDuplicate) {
		t.Fatalf("create constraint error: %v", err)
	}
	if _, err := store.ResolveNamespace("gamma-public"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("rejected create published identity: %v", err)
	}
	if err := store.Configure("beta", "Alpha", "changed", map[string]any{"region": "us"}); !errors.Is(err, project.ErrDuplicate) {
		t.Fatalf("configure constraint error: %v", err)
	}
	if p, err := store.ResolveNamespace("beta-public"); err != nil || p.ID != "beta" || p.Name != "Beta" || p.Settings["region"] != "eu" {
		t.Fatalf("rejected configuration changed project: %+v, %v", p, err)
	}
	if _, err := store.ResolveNamespace("changed"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("rejected configuration published identity: %v", err)
	}
	if p, err := store.ResolveNamespace("alpha-public"); err != nil || p.ID != "alpha" || p.Name != "Alpha" {
		t.Fatalf("unrelated project changed: %+v, %v", p, err)
	}
	if err := store.CreateWithDetails("gamma", "Gamma", "gamma-public", nil); err != nil {
		t.Fatalf("retry create: %v", err)
	}
	if err := store.Configure("beta", "Renamed", "changed", nil); err != nil {
		t.Fatalf("retry configure: %v", err)
	}
	if p, err := store.ResolveNamespace("changed"); err != nil || p.ID != "beta" || p.Name != "Renamed" || p.Settings["region"] != "eu" {
		t.Fatalf("successful retry lost settings: %+v, %v", p, err)
	}
}
