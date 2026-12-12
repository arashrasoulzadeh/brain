package project_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"brain/internal/project"
)

func TestDefaultProjectNamespacePreservesIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store, err := project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("alpha", "Alpha", "", map[string]any{"region": "a"}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateWithDetails("beta", "Beta", "beta-public", map[string]any{"region": "b"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alpha", "beta-public"} {
		if err := store.CreateWithDetails(id, "Collision", "", nil); !errors.Is(err, project.ErrDuplicate) {
			t.Fatalf("default namespace collision %q: %v", id, err)
		}
	}
	if err := store.CreateWithDetails(strings.Repeat("a", 64), "Too long", "", nil); !errors.Is(err, project.ErrInvalidID) {
		t.Fatalf("oversized default slug: %v", err)
	}
	store, err = project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	alpha, err := store.ResolveNamespace("alpha")
	if err != nil || alpha.ID != "alpha" || alpha.Slug != "alpha" || alpha.Name != "Alpha" || alpha.Settings["region"] != "a" {
		t.Fatalf("default namespace after reopen: %#v, %v", alpha, err)
	}
	beta, err := store.ResolveNamespace("beta-public")
	if err != nil || beta.ID != "beta" || beta.Settings["region"] != "b" {
		t.Fatalf("explicit namespace after reopen: %#v, %v", beta, err)
	}
	if len(store.List()) != 2 {
		t.Fatal("rejected namespace creation changed durable project inventory")
	}
	if err := store.SetActive("alpha", false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveNamespace("alpha"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("inactive default namespace resolved: %v", err)
	}
	if got, err := store.ResolveNamespace("beta-public"); err != nil || got.ID != "beta" {
		t.Fatalf("unrelated project was affected: %#v, %v", got, err)
	}
}
