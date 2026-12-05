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

func verifyCompositeCascades(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, run func(string, string, string, string, func() error) (map[string]interface{}, error)) {
	t.Helper()
	t.Run("composite_constraints_and_restricted_cascades", func(t *testing.T) {
		allow := func() error { return nil }
		actor := "operator:integration"

		// Parent table with composite unique key (tenant, code) and composite CHECK.
		parent := database.TableDefinition{
			Name: "cascade_parents",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "string"},
				{Name: "code", Type: "string"},
				{Name: "min_qty", Type: "integer"},
				{Name: "max_qty", Type: "integer"},
			},
			UniqueConstraints: []database.UniqueDefinition{
				{Name: "cascade_parents_tenant_code_uq", Columns: []string{"tenant", "code"}},
			},
			Checks: []database.CheckDefinition{
				{Name: "cascade_parents_qty_range", Column: "min_qty", Operator: "lte", RightColumn: "max_qty"},
				{
					Name:       "cascade_parents_qty_bounds",
					Combinator: "and",
					Conditions: []database.CheckCondition{
						{Column: "min_qty", Operator: "gte", Value: json.RawMessage(`0`)},
						{Column: "max_qty", Operator: "lte", Value: json.RawMessage(`1000`)},
					},
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, parent); err != nil {
			t.Fatalf("create cascade_parents: %v", err)
		}

		// Reject composite FK referencing non-unique columns.
		badNonUnique := database.TableDefinition{
			Name: "cascade_bad_target",
			Columns: []database.ColumnDefinition{
				{Name: "min_qty", Type: "integer"},
				{Name: "max_qty", Type: "integer"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{Name: "bad_fk", Columns: []string{"min_qty", "max_qty"}, ReferenceTable: "cascade_parents", ReferenceColumns: []string{"min_qty", "max_qty"}, OnDelete: "cascade"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, badNonUnique); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("expected ErrQuery for non-unique FK target, got %v", err)
		}

		// Reject composite FK with mismatched column type.
		badType := database.TableDefinition{
			Name: "cascade_bad_type",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "integer"},
				{Name: "code", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{Name: "bad_type_fk", Columns: []string{"tenant", "code"}, ReferenceTable: "cascade_parents", ReferenceColumns: []string{"tenant", "code"}, OnDelete: "cascade"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, badType); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("expected ErrQuery for mismatched FK type, got %v", err)
		}

		// Child table with composite ON DELETE CASCADE ON UPDATE CASCADE.
		child := database.TableDefinition{
			Name: "cascade_children",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "string"},
				{Name: "parent_code", Type: "string"},
				{Name: "note", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{
					Name:             "cascade_children_parent_fk",
					Columns:          []string{"tenant", "parent_code"},
					ReferenceTable:   "cascade_parents",
					ReferenceColumns: []string{"tenant", "code"},
					OnDelete:         "cascade",
					OnUpdate:         "cascade",
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, child); err != nil {
			t.Fatalf("create cascade_children: %v", err)
		}

		// Notes table gets a composite SET NULL FK via add_foreign_key migration.
		notes := database.TableDefinition{
			Name: "cascade_notes",
			Columns: []database.ColumnDefinition{
				{Name: "tenant", Type: "string", Nullable: true},
				{Name: "parent_code", Type: "string", Nullable: true},
				{Name: "body", Type: "string"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, notes); err != nil {
			t.Fatalf("create cascade_notes: %v", err)
		}
		notesReview, err := database.ReviewSchema(ctx, admin, projectID, notes.Name)
		if err != nil {
			t.Fatal(err)
		}
		addFKMigration := database.MigrationDefinition{
			ID:                  "add-notes-composite-fk",
			Version:             1,
			Table:               notes.Name,
			ExpectedFingerprint: notesReview.Fingerprint,
			Steps: []database.MigrationStep{
				{Kind: "add_foreign_key", ForeignKey: &database.ForeignKeyDefinition{
					Name:             "cascade_notes_parent_fk",
					Columns:          []string{"tenant", "parent_code"},
					ReferenceTable:   "cascade_parents",
					ReferenceColumns: []string{"tenant", "code"},
					OnDelete:         "set_null",
					OnUpdate:         "cascade",
				}},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, addFKMigration, "apply"); err != nil {
			t.Fatalf("add_foreign_key migration: %v", err)
		}

		// Cycle rejection: adding a cascading FK from cascade_parents back to cascade_children must fail.
		parentReview, err := database.ReviewSchema(ctx, admin, projectID, parent.Name)
		if err != nil {
			t.Fatal(err)
		}
		cycleMigration := database.MigrationDefinition{
			ID:                  "cycle-fk",
			Version:             1,
			Table:               parent.Name,
			ExpectedFingerprint: parentReview.Fingerprint,
			Steps: []database.MigrationStep{
				{Kind: "add_column", Column: &database.ColumnDefinition{Name: "child_id", Type: "uuid", Nullable: true}},
				{Kind: "add_foreign_key", ForeignKey: &database.ForeignKeyDefinition{
					Name:             "parent_to_child_cycle_fk",
					Columns:          []string{"child_id"},
					ReferenceTable:   "cascade_children",
					ReferenceColumns: []string{"id"},
					OnDelete:         "cascade",
				}},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, cycleMigration, "apply"); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("expected ErrQuery for cyclic cascade migration, got %v", err)
		}

		// tables.describe must expose on_delete and on_update actions.
		desc, err := run(projectID, actor, "tables.describe", `{"table":"cascade_children"}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		foundFK := false
		for _, item := range desc["constraints"].([]interface{}) {
			entry := item.(map[string]interface{})
			if entry["name"] == "cascade_children_parent_fk" {
				foundFK = true
				if entry["on_delete"] != "cascade" || entry["on_update"] != "cascade" {
					t.Fatalf("unexpected FK actions in describe: %#v", entry)
				}
			}
		}
		if !foundFK {
			t.Fatalf("cascade_children_parent_fk missing from describe: %#v", desc)
		}

		// Composite CHECK rejects min_qty > max_qty.
		if _, err := run(projectID, actor, "records.insert", `{"table":"cascade_parents","fields":{"tenant":"t1","code":"c1","min_qty":10,"max_qty":5},"idempotency_key":"bad-check"}`, allow); err == nil {
			t.Fatal("composite CHECK accepted min_qty > max_qty")
		}

		// Insert valid parent, child, and note.
		pRes, err := run(projectID, actor, "records.insert", `{"table":"cascade_parents","fields":{"tenant":"t1","code":"c1","min_qty":1,"max_qty":10},"idempotency_key":"p1"}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		parentID := pRes["record"].(map[string]interface{})["id"].(string)
		cRes, err := run(projectID, actor, "records.insert", `{"table":"cascade_children","fields":{"tenant":"t1","parent_code":"c1","note":"hello"},"idempotency_key":"c1"}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		childID := cRes["record"].(map[string]interface{})["id"].(string)
		nRes, err := run(projectID, actor, "records.insert", `{"table":"cascade_notes","fields":{"tenant":"t1","parent_code":"c1","body":"linked"},"idempotency_key":"n1"}`, allow)
		if err != nil {
			t.Fatal(err)
		}
		noteID := nRes["record"].(map[string]interface{})["id"].(string)

		// Verify CommandCascadeAuthorizations resolves both children on parent update/delete.
		updCmd, err := database.DecodeCommand("records.update", []byte(fmt.Sprintf(`{"table":"cascade_parents","id":%q,"version":"1","fields":{"code":"c2"},"idempotency_key":"u1"}`, parentID)))
		if err != nil {
			t.Fatal(err)
		}
		var resolved []database.Authorization
		if err := store.WithinProject(project.WithCaller(ctx, projectID, actor), true, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			var err error
			resolved, err = database.CommandCascadeAuthorizations(ctx, tx, ns, updCmd)
			return err
		}, allow); err != nil {
			t.Fatal(err)
		}
		if len(resolved) != 2 || resolved[0] != (database.Authorization{Kind: "records.update", Table: "cascade_children"}) || resolved[1] != (database.Authorization{Kind: "records.update", Table: "cascade_notes"}) {
			t.Fatalf("unexpected update cascade auths: %#v", resolved)
		}

		// Update parent composite key: must cascade to child and note, incrementing _brain_version on both.
		if _, err := run(projectID, actor, "records.update", fmt.Sprintf(`{"table":"cascade_parents","id":%q,"version":"1","fields":{"code":"c2"},"idempotency_key":"u1"}`, parentID), allow); err != nil {
			t.Fatalf("cascading parent update failed: %v", err)
		}
		gotChild, err := run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"cascade_children","id":%q}`, childID), allow)
		if err != nil {
			t.Fatal(err)
		}
		childRec := gotChild["record"].(map[string]interface{})
		if childRec["parent_code"] != "c2" || childRec["_brain_version"] != "2" {
			t.Fatalf("child update cascade or version trigger failed: %#v", childRec)
		}

		// Atomicity: a denied commit guard must roll back both parent delete and child cascades.
		denyErr := errors.New("denied at commit")
		if _, err := run(projectID, actor, "records.delete", fmt.Sprintf(`{"table":"cascade_parents","id":%q,"version":"2","idempotency_key":"d-rollback"}`, parentID), func() error { return denyErr }); !errors.Is(err, denyErr) {
			t.Fatalf("expected commit guard denial, got %v", err)
		}
		if _, err := run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"cascade_children","id":%q}`, childID), allow); err != nil {
			t.Fatalf("rolled-back delete removed child row: %v", err)
		}

		// Authorized parent delete cascades DELETE to cascade_children and SET NULL to cascade_notes atomically.
		if _, err := run(projectID, actor, "records.delete", fmt.Sprintf(`{"table":"cascade_parents","id":%q,"version":"2","idempotency_key":"d1"}`, parentID), allow); err != nil {
			t.Fatalf("cascading parent delete failed: %v", err)
		}
		if _, err := run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"cascade_children","id":%q}`, childID), allow); !errors.Is(err, database.ErrConflict) {
			t.Fatalf("child was not cascade-deleted: %v", err)
		}
		gotNote, err := run(projectID, actor, "records.get", fmt.Sprintf(`{"table":"cascade_notes","id":%q}`, noteID), allow)
		if err != nil {
			t.Fatal(err)
		}
		noteRec := gotNote["record"].(map[string]interface{})
		if noteRec["parent_code"] != nil || noteRec["tenant"] != nil || noteRec["_brain_version"] != "3" {
			t.Fatalf("note SET NULL cascade or version trigger failed: %#v", noteRec)
		}
	})
}
