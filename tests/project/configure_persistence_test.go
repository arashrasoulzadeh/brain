package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

func TestProjectConfigureRollsBackOnPersistenceFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store, err := project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("project-a", "Original", "original", map[string]any{"region": "eu"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Configure("project-a", "Updated", "updated", map[string]any{"region": "us"}); err == nil {
		t.Fatal("configuration reported success despite unavailable temporary file")
	}
	assertOriginal := func(s *project.Store) {
		t.Helper()
		p, err := s.ResolveNamespace("original")
		if err != nil || p.ID != "project-a" || p.Name != "Original" || p.Slug != "original" || !p.Active || p.Settings["region"] != "eu" {
			t.Fatalf("original project not preserved: %+v, %v", p, err)
		}
		if _, err := s.ResolveNamespace("updated"); !errors.Is(err, project.ErrNotFound) {
			t.Fatalf("failed rename became visible: %v", err)
		}
	}
	assertOriginal(store)
	reopened, err := project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	assertOriginal(reopened)
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := store.Configure("project-a", "Updated", "updated", map[string]any{"region": "us"}); err != nil {
		t.Fatalf("retry after storage repair: %v", err)
	}
	reopened, err = project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := reopened.ResolveNamespace("updated")
	if err != nil || p.ID != "project-a" || p.Name != "Updated" || p.Settings["region"] != "us" || !p.Active {
		t.Fatalf("repaired configuration did not persist: %+v, %v", p, err)
	}
	if _, err := reopened.ResolveNamespace("original"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("old namespace remained visible after successful rename: %v", err)
	}
}

func TestProjectCreateRejectsUnserializableSettings(t *testing.T) {
	store := project.NewStore()
	if err := store.CreateWithDetails("bad/id", "", "", nil); !errors.Is(err, project.ErrInvalidID) {
		t.Fatalf("invalid project ID: %v", err)
	}
	if err := store.CreateWithDetails("project-a", "Alpha", "alpha", map[string]any{"invalid": make(chan int)}); err == nil {
		t.Fatal("unserializable settings accepted")
	}
	if _, err := store.ResolveNamespace("alpha"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("failed configuration was published: %v", err)
	}
	if err := store.CreateWithDetails("project-a", "Alpha", "alpha", nil); err != nil {
		t.Fatalf("failed creation reserved namespace: %v", err)
	}
}
