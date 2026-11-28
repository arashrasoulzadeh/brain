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

func verifyOwnerWrites(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha, beta string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	table := database.TableDefinition{Name: "owner_notes", Columns: []database.ColumnDefinition{
		{Name: "owner", Type: "string"}, {Name: "name", Type: "string"}, {Name: "secret", Type: "string", Nullable: true},
	}}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, table); err != nil {
		t.Fatal(err)
	}
	policy := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "name"}, Writes: &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"name"}, UpdateColumns: []string{"name"}, AllowDelete: true}}
	publish := func(name string, version int64, id string, policy database.ReadExposure) error {
		review, err := database.ReviewSchema(ctx, admin, alpha, name)
		if err != nil {
			return err
		}
		_, err = database.ApplyMigration(ctx, admin, alpha, database.MigrationDefinition{ID: id, Version: version, Table: name, ExpectedFingerprint: review.Fingerprint, ReadExposure: &policy}, "apply")
		return err
	}
	allow := func() error { return nil }
	alice, bob := "user:"+alpha+":alice", "user:"+alpha+":bob"
	write := func(principal, kind, payload string, guard func() error) (map[string]interface{}, error) {
		command, err := database.DecodeCommand(kind, []byte(payload))
		if err != nil {
			return nil, err
		}
		raw, err := store.WritePublished(project.WithCaller(ctx, alpha, principal), command, guard)
		if err != nil {
			return nil, err
		}
		var response struct {
			Table  string                 `json:"table"`
			Record map[string]interface{} `json:"record"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return nil, err
		}
		if response.Table != table.Name || len(response.Record) != 2 {
			t.Fatalf("unexpected owner write receipt: %s", raw)
		}
		return response.Record, nil
	}
	const insert = `{"table":"owner_notes","fields":{"name":"first"},"idempotency_key":"owner-insert"}`
	if _, err := write(alice, "records.insert", insert, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("unpublished owner write: %v", err)
	}
	if err := publish(table.Name, 1, "owner-notes-publish", policy); err != nil {
		t.Fatal(err)
	}
	for _, principal := range []string{"public", "operator:root", "user:" + beta + ":alice"} {
		if _, err := write(principal, "records.insert", insert, allow); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("unexpected owner-write principal %q: %v", principal, err)
		}
	}
	for _, payload := range []string{
		`{"table":"owner_notes","fields":{"owner":"forged","name":"bad"},"idempotency_key":"forge"}`,
		`{"table":"owner_notes","fields":{"secret":"bad","name":"bad"},"idempotency_key":"secret"}`,
		`{"table":"owner_notes","fields":{"id":"00000000-0000-4000-8000-000000000001","name":"bad"},"idempotency_key":"id"}`,
	} {
		if _, err := write(alice, "records.insert", payload, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("unapproved field admitted: %v", err)
		}
	}
	first, err := write(alice, "records.insert", insert, allow)
	if err != nil || first[database.VersionColumn] != "1" {
		t.Fatalf("owner insert: %#v %v", first, err)
	}
	id := first["id"].(string)
	if replay, err := write(alice, "records.insert", insert, allow); err != nil || replay["id"] != id || replay[database.VersionColumn] != "1" {
		t.Fatalf("owner insert replay: %#v %v", replay, err)
	}
	stored, err := run(alpha, "operator:integration", "records.get", fmt.Sprintf(`{"table":"owner_notes","id":%q}`, id), allow)
	if err != nil || stored["record"].(map[string]interface{})["owner"] != alpha+":alice" {
		t.Fatalf("owner was not derived from session: %#v %v", stored, err)
	}
	update := fmt.Sprintf(`{"table":"owner_notes","id":%q,"version":"1","fields":{"name":"second"},"idempotency_key":"owner-update"}`, id)
	if _, err := write(bob, "records.update", update, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("other owner update: %v", err)
	}
	if updated, err := write(alice, "records.update", update, allow); err != nil || updated[database.VersionColumn] != "2" {
		t.Fatalf("owner update: %#v %v", updated, err)
	}
	stale := fmt.Sprintf(`{"table":"owner_notes","id":%q,"version":"1","fields":{"name":"stale"},"idempotency_key":"owner-stale"}`, id)
	if _, err := write(alice, "records.update", stale, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("stale owner update: %v", err)
	}
	// Direct SQL through the trusted test runtime must still obey ownership.
	err = store.WithinProject(project.WithCaller(ctx, alpha, alice), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
		schema, _ := database.QuoteIdentifier(ns.Schema)
		_, err := tx.ExecContext(ctx, "UPDATE "+schema+`."owner_notes" SET owner=$1 WHERE id=$2`, alpha+":bob", id)
		return err
	}, allow)
	if err == nil {
		t.Fatal("RLS permitted a user ownership transfer")
	}
	calls := 0
	denied := errors.New("revoked")
	revoke := fmt.Sprintf(`{"table":"owner_notes","id":%q,"version":"2","fields":{"name":"rollback"},"idempotency_key":"owner-revoked"}`, id)
	if _, err := write(alice, "records.update", revoke, func() error {
		calls++
		if calls == 2 {
			return denied
		}
		return nil
	}); !errors.Is(err, denied) {
		t.Fatalf("revoked owner mutation: %v", err)
	}
	transfer := fmt.Sprintf(`{"table":"owner_notes","id":%q,"version":"2","fields":{"owner":%q},"idempotency_key":"operator-transfer"}`, id, alpha+":bob")
	if _, err := run(alpha, "operator:integration", "records.update", transfer, allow); err != nil {
		t.Fatalf("revoked mutation failed rollback: %v", err)
	}
	if _, err := write(alice, "records.insert", insert, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("former owner replay returned receipt: %v", err)
	}
	if _, err := write(alice, "records.update", update, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("former owner update replay returned receipt: %v", err)
	}
	remove := fmt.Sprintf(`{"table":"owner_notes","id":%q,"version":"3","idempotency_key":"owner-delete"}`, id)
	if _, err := write(alice, "records.delete", remove, allow); !errors.Is(err, database.ErrConflict) {
		t.Fatalf("former owner delete: %v", err)
	}
	if deleted, err := write(bob, "records.delete", remove, allow); err != nil || deleted["id"] != id || deleted[database.VersionColumn] != "3" {
		t.Fatalf("new owner delete: %#v %v", deleted, err)
	}
	if deleted, err := write(bob, "records.delete", remove, allow); err != nil || deleted["id"] != id {
		t.Fatalf("delete replay: %#v %v", deleted, err)
	}
	policy.Writes = nil
	if err := publish(table.Name, 2, "owner-notes-revoke", policy); err != nil {
		t.Fatal(err)
	}
	if _, err := write(bob, "records.delete", remove, allow); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatalf("revoked write receipt was returned: %v", err)
	}

	// Unique keys on hidden data are not an allowed owner-facing write
	// surface. Migration validation must roll back this publication.
	table.Name = "unsafe_owner_notes"
	table.UniqueConstraints = []database.UniqueDefinition{{Name: "unsafe_owner_notes_secret_key", Columns: []string{"secret"}}}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, table); err != nil {
		t.Fatal(err)
	}
	policy.Writes = &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"name"}}
	if err := publish(table.Name, 1, "unsafe-owner-publish", policy); !errors.Is(err, database.ErrSchemaDrift) {
		t.Fatalf("unsafe unique-key publication accepted: %v", err)
	}
	review, err := database.ReviewSchema(ctx, admin, alpha, table.Name)
	if err != nil || review.Version != 0 || review.Drifted {
		t.Fatalf("unsafe publication did not roll back: %#v %v", review, err)
	}
}
