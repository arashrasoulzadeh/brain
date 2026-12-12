package project_test

import (
	"errors"
	"testing"

	"brain/internal/project"
)

func TestAmbiguousProjectNamespaceFailsClosed(t *testing.T) {
	for _, active := range []bool{false, true} {
		store := project.NewStore(
			project.Project{ID: "alpha", Slug: "alpha-public", Active: true},
			project.Project{ID: "beta", Slug: "alpha", Active: active},
			project.Project{ID: "gamma", Slug: "gamma", Active: true},
		)
		assertAmbiguousNamespace(t, store)
	}
}

func assertAmbiguousNamespace(t *testing.T, store *project.Store) {
	t.Helper()
	if p, err := store.ResolveNamespace("alpha"); !errors.Is(err, project.ErrNotFound) || p.ID != "" || p.Active {
		t.Fatalf("ambiguous namespace returned identity: %+v, %v", p, err)
	}
	for namespace, id := range map[string]string{"alpha-public": "alpha", "gamma": "gamma"} {
		if p, err := store.ResolveNamespace(namespace); err != nil || p.ID != id || !p.Active {
			t.Fatalf("unambiguous namespace %q: %+v, %v", namespace, p, err)
		}
	}
	if err := store.Configure("beta", "Beta", "beta-public", nil); err != nil {
		t.Fatal(err)
	}
	if p, err := store.ResolveNamespace("alpha"); err != nil || p.ID != "alpha" || !p.Active {
		t.Fatalf("repaired namespace: %+v, %v", p, err)
	}
}
