package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func TestProjectPolicyAdmissionAndPinBinding(t *testing.T) {
	var store *database.Store
	ctx := context.Background()
	policy := project.WithCaller(ctx, "alpha", database.ProjectPolicyPrincipal)
	actor := project.WithCaller(ctx, "alpha", "operator:fixture")
	const revision = "00000000-0000-4000-8000-000000000001"
	snapshot := database.ProjectPolicySnapshot{ProjectID: "alpha", Revision: revision, Document: json.RawMessage(`{"granted":true}`)}
	denied := errors.New("policy authority revoked")
	deny := func() error { return denied }
	unexpected := func() error {
		t.Fatal("invalid policy request reached authorization")
		return nil
	}
	assertEmpty := func(got database.ProjectPolicySnapshot, err, want error) {
		t.Helper()
		if got.ProjectID != "" || got.Revision != "" || got.Document != nil || !errors.Is(err, want) {
			t.Fatalf("policy result not denied: %+v, %v; want %v", got, err, want)
		}
	}
	for _, caller := range []context.Context{ctx, actor} {
		got, err := store.LoadProjectPolicy(caller, unexpected)
		assertEmpty(got, err, database.ErrScopeRequired)
		got, err = store.ReplaceProjectPolicy(caller, "", snapshot.Document, unexpected)
		assertEmpty(got, err, database.ErrScopeRequired)
	}
	got, err := store.LoadProjectPolicy(policy, nil)
	assertEmpty(got, err, database.ErrScopeRequired)
	got, err = store.ReplaceProjectPolicy(policy, "", snapshot.Document, nil)
	assertEmpty(got, err, database.ErrScopeRequired)
	got, err = store.LoadProjectPolicy(policy, deny)
	assertEmpty(got, err, denied)
	got, err = store.ReplaceProjectPolicy(policy, revision, snapshot.Document, deny)
	assertEmpty(got, err, denied)
	got, err = store.ReplaceProjectPolicy(policy, "invalid", snapshot.Document, unexpected)
	assertEmpty(got, err, database.ErrProjectPolicy)
	for _, bad := range []json.RawMessage{nil, json.RawMessage(`[]`), json.RawMessage(`{"nested":{"a":1,"a":2}}`), json.RawMessage{'{', '"', 0xff, '"', ':', '1', '}'}} {
		got, err := store.ReplaceProjectPolicy(policy, revision, bad, unexpected)
		assertEmpty(got, err, database.ErrProjectPolicy)
	}
	authorize := func(database.ProjectPolicySnapshot) error {
		t.Fatal("pin construction must not authorize an effect")
		return nil
	}
	for _, caller := range []context.Context{ctx, policy, project.WithCaller(ctx, "beta", "operator:fixture")} {
		if pinned, err := database.WithPinnedProjectPolicy(caller, snapshot, authorize); pinned != nil || !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("invalid policy pin admitted: %v", err)
		}
	}
	invalid := snapshot
	invalid.Revision = "invalid"
	if pinned, err := database.WithPinnedProjectPolicy(actor, invalid, authorize); pinned != nil || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("invalid revision admitted: %v", err)
	}
	if pinned, err := database.WithPinnedProjectPolicy(actor, snapshot, nil); pinned != nil || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("unguarded policy pin admitted: %v", err)
	}
	pinned, err := database.WithPinnedProjectPolicy(actor, snapshot, authorize)
	if err != nil {
		t.Fatal(err)
	}
	if replacement, err := database.WithPinnedProjectPolicy(pinned, snapshot, authorize); replacement != nil || !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("existing policy pin replaced: %v", err)
	}
	if err := store.WithinProjectPolicy(actor, snapshot, authorize, nil); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("missing work callback admitted: %v", err)
	}
	if err := store.WithinProjectPolicy(pinned, snapshot, authorize, func(context.Context, *sql.Tx, database.Namespace) error {
		t.Fatal("nested pin reached application work")
		return nil
	}); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("nested transaction policy pin admitted: %v", err)
	}
}
