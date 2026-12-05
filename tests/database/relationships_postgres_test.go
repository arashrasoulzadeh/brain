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

func verifyRelationshipsAndOwnerWrites(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string) {
	t.Helper()
	t.Run("authorized_relationships_and_owner_write_inference_protection", func(t *testing.T) {
		allow := func() error { return nil }
		allowRelated := func(table, kind string) error { return nil }

		// Parent table: rel_boards with owner-scoped composite unique (owner, slug)
		// and composite unique (owner, id) so child FKs can bind owner-to-owner.
		boards := database.TableDefinition{
			Name: "rel_boards",
			Columns: []database.ColumnDefinition{
				{Name: "owner", Type: "string"},
				{Name: "slug", Type: "string"},
				{Name: "title", Type: "string"},
				{Name: "secret", Type: "string", Nullable: true},
			},
			UniqueConstraints: []database.UniqueDefinition{
				{Name: "rel_boards_owner_slug_uq", Columns: []string{"owner", "slug"}},
				{Name: "rel_boards_owner_id_uq", Columns: []string{"owner", "id"}},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, boards); err != nil {
			t.Fatalf("create rel_boards: %v", err)
		}

		// Child table: rel_tasks referencing rel_boards(id) via board_id.
		tasks := database.TableDefinition{
			Name: "rel_tasks",
			Columns: []database.ColumnDefinition{
				{Name: "owner", Type: "string"},
				{Name: "board_id", Type: "uuid", Nullable: true},
				{Name: "title", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{
					Name:             "rel_tasks_board_fk",
					Columns:          []string{"board_id"},
					ReferenceTable:   "rel_boards",
					ReferenceColumns: []string{"id"},
					OnDelete:         "no_action",
					OnUpdate:         "no_action",
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, tasks); err != nil {
			t.Fatalf("create rel_tasks: %v", err)
		}

		// Owner-deletable parent with a NON-owner-scoped incoming FK must fail closed
		// (prevents hidden-child existence oracle via 23503 on delete).
		boardsReview, err := database.ReviewSchema(ctx, admin, projectID, boards.Name)
		if err != nil {
			t.Fatal(err)
		}
		unsafeBoardDelete := database.MigrationDefinition{
			ID: "rel-boards-unsafe-delete", Version: 1, Table: boards.Name, ExpectedFingerprint: boardsReview.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode: "owner", OwnerColumn: "owner",
				ReadColumns: []string{"id", "_brain_version", "owner", "slug", "title"},
				Writes:      &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"slug", "title"}, AllowDelete: true},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, unsafeBoardDelete, "apply"); !errors.Is(err, database.ErrSchemaDrift) {
			t.Fatalf("expected ErrSchemaDrift for deletable owner parent with non-owner-scoped incoming FK, got %v", err)
		}

		// Without AllowDelete and without updating referenced id, owner-scoped unique (owner, slug) is safe!
		safeBoards := database.MigrationDefinition{
			ID: "rel-boards-expose", Version: 1, Table: boards.Name, ExpectedFingerprint: boardsReview.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode: "owner", OwnerColumn: "owner",
				ReadColumns:   []string{"id", "_brain_version", "owner", "slug", "title"},
				FilterColumns: []string{"slug", "title"},
				SortColumns:   []string{"id"},
				Writes: &database.OwnerWriteExposure{
					AllowInsert:   true,
					InsertColumns: []string{"slug", "title"},
					UpdateColumns: []string{"title"},
				},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, safeBoards, "apply"); err != nil {
			t.Fatalf("safe owner-scoped board exposure failed: %v", err)
		}

		// Unreviewed outgoing FK on owner-writable tasks must fail closed!
		tasksReview, err := database.ReviewSchema(ctx, admin, projectID, tasks.Name)
		if err != nil {
			t.Fatal(err)
		}
		unreviewedTasks := database.MigrationDefinition{
			ID: "rel-tasks-unreviewed-fk", Version: 1, Table: tasks.Name, ExpectedFingerprint: tasksReview.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode: "owner", OwnerColumn: "owner",
				ReadColumns: []string{"id", "_brain_version", "owner", "board_id", "title"},
				Writes:      &database.OwnerWriteExposure{AllowInsert: true, InsertColumns: []string{"board_id", "title"}},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, unreviewedTasks, "apply"); !errors.Is(err, database.ErrSchemaDrift) {
			t.Fatalf("expected ErrSchemaDrift for unreviewed outgoing FK on owner-writable table, got %v", err)
		}

		// Reviewed outgoing FK with AllowReference + ParentMode=owner + ReadColumns succeeds!
		reviewedTasks := database.MigrationDefinition{
			ID: "rel-tasks-expose", Version: 1, Table: tasks.Name, ExpectedFingerprint: tasksReview.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode: "owner", OwnerColumn: "owner",
				ReadColumns:   []string{"id", "_brain_version", "owner", "board_id", "title"},
				FilterColumns: []string{"board_id", "title"},
				SortColumns:   []string{"id"},
				Writes: &database.OwnerWriteExposure{
					AllowInsert:   true,
					InsertColumns: []string{"board_id", "title"},
					UpdateColumns: []string{"board_id", "title"},
					AllowDelete:   true,
				},
				Relationships: []database.RelationshipExposure{
					{
						Name:           "board",
						Constraint:     "rel_tasks_board_fk",
						Direction:      "outgoing",
						TargetTable:    "rel_boards",
						Columns:        []string{"board_id"},
						TargetColumns:  []string{"id"},
						ReadColumns:    []string{"id", "slug", "title"},
						AllowReference: true,
						ParentMode:     "owner",
						ParentOwnerCol: "owner",
					},
				},
			},
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, reviewedTasks, "apply"); err != nil {
			t.Fatalf("reviewed relationship exposure failed: %v", err)
		}

		aliceCtx := database.WithRelatedTableAuthorizer(project.WithCaller(ctx, projectID, "user:"+projectID+":alice"), allowRelated)
		bobCtx := database.WithRelatedTableAuthorizer(project.WithCaller(ctx, projectID, "user:"+projectID+":bob"), allowRelated)

		// Owner-scoped unique key (owner, slug): Alice and Bob can both insert slug "home".
		insertBoard := func(callerCtx context.Context, key, slug, title string) string {
			cmd, err := database.DecodeCommand("records.insert", []byte(fmt.Sprintf(`{"table":"rel_boards","fields":{"slug":%q,"title":%q},"idempotency_key":%q}`, slug, title, key)))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := store.WritePublished(callerCtx, cmd, allow)
			if err != nil {
				t.Fatalf("insert board (%s): %v", key, err)
			}
			var out struct{ Record struct{ ID string } }
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			return out.Record.ID
		}
		aliceBoardID := insertBoard(aliceCtx, "alice-board-1", "home", "Alice Home")
		bobBoardID := insertBoard(bobCtx, "bob-board-1", "home", "Bob Home")

		// Duplicate slug for Alice fails with normalized ErrConflict.
		dupCmd, _ := database.DecodeCommand("records.insert", []byte(`{"table":"rel_boards","fields":{"slug":"home","title":"Dup"},"idempotency_key":"alice-dup"}`))
		if _, err := store.WritePublished(aliceCtx, dupCmd, allow); !errors.Is(err, database.ErrConflict) {
			t.Fatalf("expected ErrConflict for duplicate owner-scoped slug, got %v", err)
		}

		// Alice can insert a task referencing Alice's own board.
		aliceTaskCmd, _ := database.DecodeCommand("records.insert", []byte(fmt.Sprintf(`{"table":"rel_tasks","fields":{"board_id":%q,"title":"Alice Task"},"idempotency_key":"alice-task-1"}`, aliceBoardID)))
		rawTask, err := store.WritePublished(aliceCtx, aliceTaskCmd, allow)
		if err != nil {
			t.Fatalf("alice insert task referencing own board failed: %v", err)
		}
		var taskReceipt struct{ Record struct{ ID string } }
		_ = json.Unmarshal(rawTask, &taskReceipt)

		// Hidden-parent inference defense: Alice referencing Bob's board MUST return
		// the exact same ErrConflict as referencing a non-existent random UUID!
		bobRefCmd, _ := database.DecodeCommand("records.insert", []byte(fmt.Sprintf(`{"table":"rel_tasks","fields":{"board_id":%q,"title":"Cross Owner"},"idempotency_key":"alice-probe-bob"}`, bobBoardID)))
		missingRefCmd, _ := database.DecodeCommand("records.insert", []byte(`{"table":"rel_tasks","fields":{"board_id":"00000000-0000-4000-8000-000000009999","title":"Missing"},"idempotency_key":"alice-probe-missing"}`))
		errBob, errMissing := func() (error, error) {
			_, e1 := store.WritePublished(aliceCtx, bobRefCmd, allow)
			_, e2 := store.WritePublished(aliceCtx, missingRefCmd, allow)
			return e1, e2
		}()
		if !errors.Is(errBob, database.ErrConflict) || !errors.Is(errMissing, database.ErrConflict) {
			t.Fatalf("hidden-parent oracle mismatch: bob=%v missing=%v", errBob, errMissing)
		}

		// Missing cross-table authorization denies relationship-aware owner write.
		denyRelated := errors.New("denied related table")
		deniedAliceCtx := database.WithRelatedTableAuthorizer(project.WithCaller(ctx, projectID, "user:"+projectID+":alice"), func(table, kind string) error {
			return denyRelated
		})
		deniedWriteCmd, _ := database.DecodeCommand("records.insert", []byte(fmt.Sprintf(`{"table":"rel_tasks","fields":{"board_id":%q,"title":"No Grant"},"idempotency_key":"alice-task-denied"}`, aliceBoardID)))
		if _, err := store.WritePublished(deniedAliceCtx, deniedWriteCmd, allow); !errors.Is(err, denyRelated) {
			t.Fatalf("expected cross-table authorization error, got %v", err)
		}

		// Authorized relationship traversal: Alice reads tasks with include board (omitting board_id from root columns!).
		listCmd, err := database.DecodeCommand("records.list", []byte(`{"table":"rel_tasks","columns":["id","title"],"include":[{"name":"board","columns":["id","title"]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		rawPage, err := store.ReadPublished(aliceCtx, listCmd, allow)
		if err != nil {
			t.Fatalf("published relationship traversal failed: %v", err)
		}
		var page struct {
			Rows []map[string]interface{} `json:"rows"`
		}
		if err := json.Unmarshal(rawPage, &page); err != nil || len(page.Rows) != 1 {
			t.Fatalf("unexpected traversal page: %s %v", string(rawPage), err)
		}
		if _, leakedJoinCol := page.Rows[0]["board_id"]; leakedJoinCol {
			t.Fatalf("internal join column leaked into projection: %#v", page.Rows[0])
		}
		nested, ok := page.Rows[0]["board"].(map[string]interface{})
		if !ok || nested["id"] != aliceBoardID || nested["title"] != "Alice Home" || len(nested) != 2 {
			t.Fatalf("unexpected nested board row: %#v", page.Rows[0]["board"])
		}

		// Requesting a hidden column ("secret") on included board fails closed.
		hiddenColCmd, _ := database.DecodeCommand("records.list", []byte(`{"table":"rel_tasks","include":[{"name":"board","columns":["id","secret"]}]}`))
		if _, err := store.ReadPublished(aliceCtx, hiddenColCmd, allow); !errors.Is(err, database.ErrQuery) {
			t.Fatalf("expected ErrQuery for hidden included column, got %v", err)
		}

		// Requesting traversal when cross-table authorization denies target table fails closed.
		if _, err := store.ReadPublished(deniedAliceCtx, listCmd, allow); !errors.Is(err, denyRelated) {
			t.Fatalf("expected cross-table denial on traversal, got %v", err)
		}

		// Owner-scoped composite incoming FK allows AllowDelete on parent!
		ownerChild := database.TableDefinition{
			Name: "rel_owner_notes",
			Columns: []database.ColumnDefinition{
				{Name: "owner", Type: "string"},
				{Name: "board_id", Type: "uuid"},
				{Name: "body", Type: "string"},
			},
			ForeignKeys: []database.ForeignKeyDefinition{
				{
					Name:             "rel_owner_notes_board_fk",
					Columns:          []string{"owner", "board_id"},
					ReferenceTable:   "rel_boards",
					ReferenceColumns: []string{"owner", "id"},
					OnDelete:         "cascade",
				},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, ownerChild); err != nil {
			t.Fatalf("create rel_owner_notes: %v", err)
		}
		notesReview, _ := database.ReviewSchema(ctx, admin, projectID, ownerChild.Name)
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "rel-owner-notes-expose", Version: 1, Table: ownerChild.Name, ExpectedFingerprint: notesReview.Fingerprint,
			ReadExposure: &database.ReadExposure{
				Mode: "owner", OwnerColumn: "owner",
				ReadColumns: []string{"id", "_brain_version", "owner", "board_id", "body"},
			},
		}, "apply"); err != nil {
			t.Fatalf("expose rel_owner_notes: %v", err)
		}
	})
}
