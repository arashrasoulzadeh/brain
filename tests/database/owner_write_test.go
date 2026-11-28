package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func ownerWriteTable() database.Table {
	return database.Table{Name: "items", Columns: []database.Column{
		{Name: "id", Type: "uuid", Readable: true, Insertable: true},
		{Name: database.VersionColumn, Type: "bigint", Readable: true},
		{Name: "owner", Type: "string", Readable: true, Insertable: true, Updatable: true},
		{Name: "name", Type: "string", Readable: true, Insertable: true, Updatable: true},
		{Name: "secret", Type: "string", Readable: true, Insertable: true, Updatable: true},
	}}
}

func TestOwnerWritePlanAndMutationAllowlist(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := ownerWriteTable()
	policy := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "name"}, Writes: &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"name"}, UpdateColumns: []string{"name"}, AllowDelete: true}}
	plan, err := database.ReadExposurePlan(ns, table, policy)
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.Join(plan, "\n")
	for _, fragment := range []string{"_brain_published_insert", "FOR INSERT TO", "_brain_published_update", "FOR UPDATE TO", "_brain_published_delete", "FOR DELETE TO", `"owner" COLLATE pg_catalog."C"`} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing %q: %s", fragment, sql)
		}
	}
	insert, err := database.DecodeCommand("records.insert", []byte(`{"table":"items","fields":{"name":"x'; DROP TABLE items; --"},"idempotency_key":"retry"}`))
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := database.BuildOwnerMutation(ns, table, policy, "user:alpha:alice", insert)
	if err != nil || !strings.Contains(stmt.SQL, `("name", "owner") VALUES ($1, $2)`) || len(stmt.Args) != 2 || stmt.Args[1] != "alpha:alice" || strings.Contains(stmt.SQL, "DROP TABLE") {
		t.Fatalf("owner insert: %#v %v", stmt, err)
	}
	for _, bad := range []string{
		`{"table":"items","fields":{"owner":"alpha:bob"},"idempotency_key":"retry"}`,
		`{"table":"items","fields":{"id":"00000000-0000-4000-8000-000000000001"},"idempotency_key":"retry"}`,
		`{"table":"items","fields":{"secret":"x"},"idempotency_key":"retry"}`,
	} {
		cmd, err := database.DecodeCommand("records.insert", []byte(bad))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.BuildOwnerMutation(ns, table, policy, "user:alpha:alice", cmd); err == nil {
			t.Fatalf("accepted unauthorized field: %s", bad)
		}
	}
	for _, actor := range []string{"public", "operator:root", "user:beta:alice", "user:alpha:"} {
		if _, err := database.BuildOwnerMutation(ns, table, policy, actor, insert); err == nil {
			t.Fatalf("accepted actor %q", actor)
		}
	}
	update, err := database.DecodeCommand("records.update", []byte(`{"table":"items","id":"00000000-0000-4000-8000-000000000001","version":"7","fields":{"name":"changed"},"idempotency_key":"update"}`))
	if err != nil {
		t.Fatal(err)
	}
	stmt, err = database.BuildOwnerMutation(ns, table, policy, "user:alpha:alice", update)
	if err != nil || !strings.Contains(stmt.SQL, `"_brain_version" = $3`) || !strings.Contains(stmt.SQL, `RETURNING "id", "_brain_version"`) {
		t.Fatalf("owner update: %#v %v", stmt, err)
	}
	policy.Writes.UpdateColumns = nil
	if _, err := database.BuildOwnerMutation(ns, table, policy, "user:alpha:alice", update); err == nil {
		t.Fatal("disabled update admitted")
	}
}

func TestOwnerWritePolicyRejectsUnsafeConfiguration(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := ownerWriteTable()
	base := database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "name"}}
	for _, writes := range []*database.OwnerWriteExposure{
		{},
		{InsertColumns: []string{"name"}},
		{AllowInsert: true, InsertColumns: []string{"owner"}},
		{AllowInsert: true, InsertColumns: []string{"id"}},
		{UpdateColumns: []string{database.VersionColumn}},
		{UpdateColumns: []string{"name", "name"}},
		{UpdateColumns: []string{"missing"}},
	} {
		policy := base
		policy.Writes = writes
		if _, err := database.ReadExposurePlan(ns, table, policy); err == nil {
			t.Fatalf("accepted invalid policy: %#v", writes)
		}
	}
	base.Writes = &database.OwnerWriteExposure{AllowDelete: true}
	base.ReadColumns = []string{"id"}
	if _, err := database.ReadExposurePlan(ns, table, base); err == nil {
		t.Fatal("write policy omitted version projection")
	}
	base.ReadColumns = []string{"id", database.VersionColumn}
	base.Mode, base.OwnerColumn = "public", ""
	if _, err := database.ReadExposurePlan(ns, table, base); err == nil {
		t.Fatal("anonymous write policy admitted")
	}
}
