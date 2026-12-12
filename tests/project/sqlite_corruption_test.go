package project_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

func TestSQLiteProjectCorruptedSettingsFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CreateWithDetails("alpha", "Alpha", "alpha-public", map[string]any{"region": "a"}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("beta", "Beta", "beta-public", map[string]any{"region": "b"}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, tc := range []struct {
		name, payload string
		syntax        bool
	}{
		{"malformed JSON", `{"broken":`, true},
		{"wrong JSON shape", `[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := raw.Exec(`UPDATE projects SET settings=? WHERE id=?`, tc.payload, "alpha"); err != nil {
				t.Fatal(err)
			}
			assertDecodeError := func(err error) {
				t.Helper()
				var syntax *json.SyntaxError
				var shape *json.UnmarshalTypeError
				if (tc.syntax && !errors.As(err, &syntax)) || (!tc.syntax && !errors.As(err, &shape)) {
					t.Fatalf("expected settings decode error, got %v", err)
				}
			}
			for _, resolve := range []func() (project.Project, error){
				func() (project.Project, error) { return store.Resolve("alpha") },
				func() (project.Project, error) { return store.ResolveNamespace("alpha-public") },
			} {
				p, err := resolve()
				assertDecodeError(err)
				if p.ID != "" || p.Active || p.Settings != nil {
					t.Fatalf("corrupt project exposed partial identity: %+v", p)
				}
			}
			assertDecodeError(store.Configure("alpha", "Changed", "changed", map[string]any{"region": "replacement"}))
			var name, slug, settings string
			var active bool
			if err := raw.QueryRow(`SELECT name,slug,settings,active FROM projects WHERE id=?`, "alpha").Scan(&name, &slug, &settings, &active); err != nil {
				t.Fatal(err)
			}
			if name != "Alpha" || slug != "alpha-public" || settings != tc.payload || !active {
				t.Fatalf("rejected configuration changed corrupt row: %q %q %q %v", name, slug, settings, active)
			}
			if p, err := store.ResolveNamespace("beta-public"); err != nil || p.ID != "beta" || p.Settings["region"] != "b" {
				t.Fatalf("healthy neighbor unavailable: %+v, %v", p, err)
			}
			if projects := store.List(); len(projects) != 1 || projects[0].ID != "beta" {
				t.Fatalf("corrupt project included in inventory: %+v", projects)
			}
		})
	}
	if _, err := raw.Exec(`UPDATE projects SET settings=? WHERE id=?`, `{"region":"a"}`, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := store.Configure("alpha", "Repaired", "repaired", nil); err != nil {
		t.Fatal(err)
	}
	if p, err := store.ResolveNamespace("repaired"); err != nil || p.ID != "alpha" || p.Settings["region"] != "a" {
		t.Fatalf("repaired project unavailable: %+v, %v", p, err)
	}
	if _, err := store.ResolveNamespace("alpha-public"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("old namespace remains visible after repair: %v", err)
	}
}

func TestSQLiteProjectClosedStoreNamespaceAndConfigure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("alpha", "Alpha", "alpha-public", nil); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if p, err := store.ResolveNamespace("alpha-public"); err == nil || errors.Is(err, project.ErrNotFound) || p.ID != "" {
		t.Fatalf("closed store namespace lookup: %+v, %v", p, err)
	}
	if err := store.Configure("alpha", "Changed", "changed", nil); err == nil || errors.Is(err, project.ErrNotFound) {
		t.Fatalf("closed store configuration: %v", err)
	}
	reopened, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if p, err := reopened.ResolveNamespace("alpha-public"); err != nil || p.ID != "alpha" || p.Name != "Alpha" {
		t.Fatalf("failed configuration affected durable state: %+v, %v", p, err)
	}
	if _, err := reopened.ResolveNamespace("changed"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("failed configuration published namespace: %v", err)
	}
}
