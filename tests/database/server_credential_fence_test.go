package database_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func TestServerCredentialFenceAdmission(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
	binding := database.ServerCredentialBinding{ProjectID: "alpha", ID: strings.Repeat("a", 32), Generation: 1}
	grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
	work := func(context.Context, *sql.Tx, database.Namespace) error {
		t.Fatal("invalid fence reached transaction work")
		return nil
	}
	guard := func() error {
		t.Fatal("invalid fence reached authorization")
		return nil
	}
	foreign := binding
	foreign.ProjectID = "beta"
	invalid := grant
	invalid.ReadColumns = nil
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		binding database.ServerCredentialBinding
		grant   database.ServerCredentialGrant
		work    func(context.Context, *sql.Tx, database.Namespace) error
		guard   func() error
		want    error
	}{
		{"nil work", ctx, binding, grant, nil, guard, database.ErrScopeRequired},
		{"nil guard", ctx, binding, grant, work, nil, database.ErrScopeRequired},
		{"foreign project", ctx, foreign, grant, work, guard, database.ErrServerCredential},
		{"invalid grant", ctx, binding, invalid, work, guard, database.ErrServerCredential},
		{"operator principal", project.WithCaller(context.Background(), "alpha", "operator:root"), binding, grant, work, guard, database.ErrScopeRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.WithinServerCredentialFence(tc.ctx, tc.binding, tc.grant, tc.work, tc.guard); !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.WithinServerCredentialFence(cancelled, binding, grant, work, guard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled fence admitted: %v", err)
	}
}
