package project_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"brain/internal/project"
)

func TestSQLiteNamespaceWritesAcrossStores(t *testing.T) {
	for _, kind := range []string{"create-create", "create-configure", "configure-configure"} {
		t.Run(kind, func(t *testing.T) {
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
			for i := 0; i < 16; i++ {
				alpha := fmt.Sprintf("alpha-%d", i)
				beta := fmt.Sprintf("beta-%d", i)
				shared := fmt.Sprintf("shared-%d", i)
				var left, right func() error
				switch kind {
				case "create-create":
					left = func() error { return first.CreateWithDetails(alpha, alpha, beta, nil) }
					right = func() error { return second.CreateWithDetails(beta, beta, shared, nil) }
				case "create-configure":
					if err := second.Create(beta); err != nil {
						t.Fatal(err)
					}
					left = func() error { return first.CreateWithDetails(alpha, alpha, shared, nil) }
					right = func() error { return second.Configure(beta, beta, alpha, nil) }
				case "configure-configure":
					if err := first.Create(alpha); err != nil {
						t.Fatal(err)
					}
					if err := second.Create(beta); err != nil {
						t.Fatal(err)
					}
					left = func() error { return first.Configure(alpha, alpha, shared, nil) }
					right = func() error { return second.Configure(beta, beta, shared, nil) }
				}
				start := make(chan struct{})
				var wg sync.WaitGroup
				var a, b error
				wg.Add(2)
				go func() { defer wg.Done(); <-start; a = left() }()
				go func() { defer wg.Done(); <-start; b = right() }()
				close(start)
				wg.Wait()
				if !((a == nil && errors.Is(b, project.ErrDuplicate)) || (b == nil && errors.Is(a, project.ErrDuplicate))) {
					t.Fatalf("iteration %d: want one success and one duplicate, got %v and %v", i, a, b)
				}
				// Check the entire committed inventory, not merely the winning request.
				owners := map[string]string{}
				for _, p := range first.List() {
					for _, namespace := range []string{p.ID, p.Slug} {
						if owner, ok := owners[namespace]; ok && owner != p.ID {
							t.Fatalf("namespace %q is shared by %q and %q", namespace, owner, p.ID)
						}
						owners[namespace] = p.ID
					}
				}
				for namespace, owner := range owners {
					if p, err := second.ResolveNamespace(namespace); err != nil || p.ID != owner {
						t.Fatalf("committed namespace %q: %+v, %v; want %q", namespace, p, err, owner)
					}
				}
			}
		})
	}
}
