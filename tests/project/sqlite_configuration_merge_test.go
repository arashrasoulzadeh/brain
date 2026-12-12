package project_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

// The marshaler runs after Configure reads the old row and before it writes.
// A second independent store can therefore update the omitted fields without
// relying on goroutine scheduling or sleeps to reproduce the lost update.
type configureInterleavingSetting struct {
	beforeWrite func() error
}

func (s configureInterleavingSetting) MarshalJSON() ([]byte, error) {
	if err := s.beforeWrite(); err != nil {
		return nil, err
	}
	return json.Marshal("new")
}

func TestSQLiteConfigurePreservesConcurrentOmittedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	first, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := first.CreateWithDetails("alpha", "Original", "original", map[string]any{"value": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := second.Create("beta"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	setting := configureInterleavingSetting{beforeWrite: func() error {
		calls++
		if err := second.Configure("alpha", "Renamed", "renamed", nil); err != nil {
			return err
		}
		// The previous slug is now free for a different project. A stale
		// collision check would reject the first store's settings-only update.
		return second.Configure("beta", "", "original", nil)
	}}
	if err := first.Configure("alpha", "", "", map[string]any{"value": setting}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected one interleaved configuration, got %d", calls)
	}
	if p, err := first.ResolveNamespace("renamed"); err != nil || p.ID != "alpha" || p.Name != "Renamed" || p.Settings["value"] != "new" {
		t.Fatalf("concurrent configuration was lost: %+v, %v", p, err)
	}
	if p, err := second.ResolveNamespace("original"); err != nil || p.ID != "beta" {
		t.Fatalf("previous slug did not retain its new owner: %+v, %v", p, err)
	}
	if err := first.Configure("alpha", "", "original", nil); !errors.Is(err, project.ErrDuplicate) {
		t.Fatalf("explicit conflicting slug: %v", err)
	}
	if err := first.Configure("alpha", "Final", "", nil); err != nil {
		t.Fatal(err)
	}
	if p, err := second.Resolve("alpha"); err != nil || p.Name != "Final" || p.Slug != "renamed" || p.Settings["value"] != "new" {
		t.Fatalf("omitted settings or slug changed: %+v, %v", p, err)
	}
}
