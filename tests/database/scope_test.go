package database_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func TestNamespaceIsBoundedAndProjectSpecific(t *testing.T) {
	ids := []string{"alpha", "Alpha", "beta", strings.Repeat("x", 100) + "a", strings.Repeat("x", 100) + "b", "a-b", "a_b"}
	seen := map[string]bool{}
	for _, id := range ids {
		names, err := database.Names(id)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{names.Schema, names.Runtime, names.Owner, names.Writer} {
			if len(name) > 63 || seen[name] {
				t.Fatalf("unsafe or duplicate identifier: %q", name)
			}
			seen[name] = true
			if _, err := database.QuoteIdentifier(name); err != nil {
				t.Fatal(err)
			}
		}
		again, err := database.Names(id)
		if err != nil || again != names {
			t.Fatal("namespace is not stable")
		}
	}
	for _, id := range []string{"", "a.b", "a;drop", "a/b"} {
		if _, err := database.Names(id); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("accepted project ID %q", id)
		}
	}
}

func TestIdentifierRejectsSQLAndTruncation(t *testing.T) {
	for _, value := range []string{"", "a.b", `a"b`, "a;drop", "a b", "a\x00b", strings.Repeat("x", 64), "é"} {
		if _, err := database.QuoteIdentifier(value); !errors.Is(err, database.ErrIdentifier) {
			t.Fatalf("accepted identifier %q", value)
		}
	}
	if got, err := database.QuoteIdentifier("Order"); err != nil || got != `"Order"` {
		t.Fatalf("quote = %q, %v", got, err)
	}
}

func TestTransactionRejectsMissingScopeAndCallbacks(t *testing.T) {
	var store *database.Store
	work := func(context.Context, *sql.Tx, database.Namespace) error {
		t.Fatal("work executed without database")
		return nil
	}
	if err := store.WithinProject(context.Background(), false, work, func() error { return nil }); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("missing scope = %v", err)
	}
	ctx := project.WithCaller(context.Background(), "alpha", "operator")
	if err := store.WithinProject(ctx, false, work, func() error { return nil }); !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing pool = %v", err)
	}
	if _, err := database.NewStore(nil, time.Second); !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("missing pool = %v", err)
	}
}
