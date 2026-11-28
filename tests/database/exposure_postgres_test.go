package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyPublishedReads(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha, beta string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	table := database.TableDefinition{Name: "published_items", Columns: []database.ColumnDefinition{
		{Name: "owner", Type: "string"}, {Name: "name", Type: "string"}, {Name: "secret", Type: "string"},
	}}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, table); err != nil {
		t.Fatal(err)
	}
	allow := func() error { return nil }
	for _, user := range []string{"alice", "bob"} {
		payload := fmt.Sprintf(`{"table":"published_items","fields":{"owner":%q,"name":%q,"secret":"never returned"},"idempotency_key":%q}`, alpha+":"+user, user, user)
		if _, err := run(alpha, "operator:integration", "records.insert", payload, allow); err != nil {
			t.Fatal(err)
		}
	}
	publish := func(policy database.ReadExposure, version int64) {
		t.Helper()
		review, err := database.ReviewSchema(ctx, admin, alpha, table.Name)
		if err != nil {
			t.Fatal(err)
		}
		def := database.MigrationDefinition{ID: fmt.Sprintf("exposure-%d", version), Version: version, Table: table.Name, ExpectedFingerprint: review.Fingerprint, ReadExposure: &policy}
		if _, err := database.ApplyMigration(ctx, admin, alpha, def, "apply"); err != nil {
			t.Fatal(err)
		}
	}
	read := func(principal, payload string, guard func() error) ([]map[string]interface{}, error) {
		command, err := database.DecodeCommand("records.list", []byte(payload))
		if err != nil {
			return nil, err
		}
		raw, err := store.ReadPublished(project.WithCaller(ctx, alpha, principal), command, guard)
		if err != nil {
			return nil, err
		}
		var result struct {
			Rows []map[string]interface{} `json:"rows"`
		}
		err = json.Unmarshal(raw, &result)
		return result.Rows, err
	}
	const list = `{"table":"published_items"}`
	if _, err := read("public", list, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("private table exposed: %v", err)
	}
	policy := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", "name"}, FilterColumns: []string{"name"}, SortColumns: []string{"name"}}
	publish(policy, 1)
	alice := "user:" + alpha + ":alice"
	rows, err := read(alice, list, allow)
	if err != nil || len(rows) != 1 || rows[0]["name"] != "alice" || len(rows[0]) != 2 {
		t.Fatalf("owner isolation/projection: %#v %v", rows, err)
	}
	for _, actor := range []string{"public", "user:" + beta + ":alice", "user:" + alpha + ":"} {
		if _, err := read(actor, list, allow); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("unexpected principal admitted: %q %v", actor, err)
		}
	}
	for _, query := range []string{
		`{"table":"published_items","columns":["secret"]}`,
		`{"table":"published_items","filters":[{"column":"owner","operator":"eq","value":"x"}]}`,
		`{"table":"published_items","order_by":[{"column":"secret","direction":"asc"}]}`,
	} {
		if _, err := read(alice, query, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("hidden column inference allowed: %v", err)
		}
	}
	if _, err := run(alpha, alice, "records.list", list, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("user bypassed published command: %v", err)
	}
	// Test RLS itself, independently of the higher-level operator command gate.
	err = store.WithinProject(project.WithCaller(ctx, alpha, alice), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
		quoted, _ := database.QuoteIdentifier(ns.Schema)
		_, err := tx.ExecContext(ctx, "INSERT INTO "+quoted+`."published_items" (owner,name,secret) VALUES ($1,'bad','bad')`, alpha+":alice")
		return err
	}, allow)
	if err == nil {
		t.Fatal("published RLS permitted user insert")
	}
	calls := 0
	denied := errors.New("revoked")
	if rows, err := read(alice, list, func() error {
		calls++
		if calls == 2 {
			return denied
		}
		return nil
	}); !errors.Is(err, denied) || rows != nil {
		t.Fatalf("revoked read returned data: %#v %v", rows, err)
	}
	policy.Mode, policy.OwnerColumn = "public", ""
	publish(policy, 2)
	if rows, err := read("public", list, allow); err != nil || len(rows) != 2 {
		t.Fatalf("public read failed: %#v %v", rows, err)
	}
	publish(database.ReadExposure{Mode: "private"}, 3)
	if _, err := read("public", list, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("revoked publication still readable: %v", err)
	}
}
