package database_test

import (
	"strings"
	"testing"

	"brain/internal/database"
)

func TestRelationshipExposureValidationAndOwnerWritePolicies(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := database.Table{
		Name: "tasks",
		Columns: []database.Column{
			{Name: "id", Type: "uuid", Readable: true, Insertable: true},
			{Name: "_brain_version", Type: "bigint", Readable: true},
			{Name: "owner", Type: "string", Readable: true, Insertable: true},
			{Name: "project_ref", Type: "uuid", Nullable: true, Readable: true, Insertable: true, Updatable: true},
			{Name: "title", Type: "string", Readable: true, Insertable: true, Updatable: true},
			{Name: "secret", Type: "string", Readable: true, Insertable: true},
		},
	}

	policy := database.ReadExposure{
		Mode:          "owner",
		OwnerColumn:   "owner",
		ReadColumns:   []string{"id", "_brain_version", "owner", "project_ref", "title"},
		FilterColumns: []string{"project_ref", "title"},
		SortColumns:   []string{"id"},
		Writes: &database.OwnerWriteExposure{
			AllowInsert:   true,
			InsertColumns: []string{"project_ref", "title"},
			UpdateColumns: []string{"project_ref", "title"},
			AllowDelete:   true,
		},
		Relationships: []database.RelationshipExposure{
			{
				Name:           "board",
				Constraint:     "tasks_board_fk",
				Direction:      "outgoing",
				TargetTable:    "boards",
				Columns:        []string{"project_ref"},
				TargetColumns:  []string{"id"},
				ReadColumns:    []string{"id", "title"},
				AllowReference: true,
				ParentMode:     "owner",
				ParentOwnerCol: "owner",
			},
		},
	}

	plan, err := database.ReadExposurePlan(ns, table, policy)
	if err != nil {
		t.Fatalf("valid relationship exposure rejected: %v", err)
	}
	sql := strings.Join(plan, "\n")
	// Owner insert/update policies must include relationship-aware EXISTS check against boards.owner.
	for _, fragment := range []string{
		`CREATE POLICY _brain_published_insert ON "` + ns.Schema + `"."tasks" FOR INSERT`,
		`CREATE POLICY _brain_published_update ON "` + ns.Schema + `"."tasks" FOR UPDATE`,
		`EXISTS (SELECT 1 FROM "` + ns.Schema + `"."boards" AS _brain_rel_0 WHERE`,
		`_brain_rel_0."id" = "project_ref"`,
		`_brain_rel_0."owner" COLLATE pg_catalog."C" = pg_catalog.substr(`,
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing relationship-aware RLS fragment %q in:\n%s", fragment, sql)
		}
	}

	// Reject relationship alias colliding with existing column name.
	badAlias := policy
	badAlias.Relationships = []database.RelationshipExposure{{
		Name: "title", Constraint: "tasks_board_fk", Direction: "outgoing",
		TargetTable: "boards", Columns: []string{"project_ref"}, TargetColumns: []string{"id"},
		ReadColumns: []string{"id"},
	}}
	if _, err := database.ReadExposurePlan(ns, table, badAlias); err == nil {
		t.Fatal("accepted relationship alias colliding with column")
	}

	// Reject AllowReference on incoming relationship.
	badIncomingRef := policy
	badIncomingRef.Relationships = []database.RelationshipExposure{{
		Name: "children", Constraint: "children_task_fk", Direction: "incoming",
		TargetTable: "subtasks", Columns: []string{"id"}, TargetColumns: []string{"task_id"},
		ReadColumns: []string{"id"}, AllowReference: true, ParentMode: "owner", ParentOwnerCol: "owner",
	}}
	if _, err := database.ReadExposurePlan(ns, table, badIncomingRef); err == nil {
		t.Fatal("accepted AllowReference on incoming relationship")
	}

	// Reject AllowReference with owner mode but missing ParentOwnerCol.
	badParentOwner := policy
	badParentOwner.Relationships = []database.RelationshipExposure{{
		Name: "board", Constraint: "tasks_board_fk", Direction: "outgoing",
		TargetTable: "boards", Columns: []string{"project_ref"}, TargetColumns: []string{"id"},
		ReadColumns: []string{"id"}, AllowReference: true, ParentMode: "owner",
	}}
	if _, err := database.ReadExposurePlan(ns, table, badParentOwner); err == nil {
		t.Fatal("accepted owner AllowReference without parent_owner_column")
	}

	// Reject relationship referencing hidden (non-read) local column.
	badHiddenCol := policy
	badHiddenCol.Relationships = []database.RelationshipExposure{{
		Name: "hidden_ref", Constraint: "tasks_secret_fk", Direction: "outgoing",
		TargetTable: "boards", Columns: []string{"secret"}, TargetColumns: []string{"code"},
		ReadColumns: []string{"id"},
	}}
	if _, err := database.ReadExposurePlan(ns, table, badHiddenCol); err == nil {
		t.Fatal("accepted relationship on hidden local column")
	}

	// Reject relationship read_columns omitting "id".
	badReadCols := policy
	badReadCols.Relationships = []database.RelationshipExposure{{
		Name: "board", Constraint: "tasks_board_fk", Direction: "outgoing",
		TargetTable: "boards", Columns: []string{"project_ref"}, TargetColumns: []string{"id"},
		ReadColumns: []string{"title"},
	}}
	if _, err := database.ReadExposurePlan(ns, table, badReadCols); err == nil {
		t.Fatal("accepted relationship read_columns without id")
	}
}

func TestDecodeRelationshipIncludeBounds(t *testing.T) {
	valid, err := database.DecodeCommand("records.list", []byte(`{
		"table":"tasks",
		"columns":["id","title","project_ref"],
		"include":[{"name":"board","columns":["id","title"]},{"name":"subtasks","limit":5}]
	}`))
	if err != nil || len(valid.Include) != 2 || valid.Include[0].Name != "board" || *valid.Include[1].Limit != 5 {
		t.Fatalf("valid include command rejected: %#v %v", valid, err)
	}

	for _, payload := range []string{
		`{"table":"tasks","include":[]}`,
		`{"table":"tasks","include":[{"name":"_brain_secret"}]}`,
		`{"table":"tasks","include":[{"name":"board"},{"name":"board"}]}`,
		`{"table":"tasks","include":[{"name":"a"},{"name":"b"},{"name":"c"},{"name":"d"},{"name":"e"}]}`,
		`{"table":"tasks","include":[{"name":"board","limit":0}]}`,
		`{"table":"tasks","include":[{"name":"board","limit":26}]}`,
		`{"table":"tasks","include":[{"name":"board","columns":["id","id"]}]}`,
		`{"table":"tasks","include":[{"name":"board","columns":["bad;sql"]}]}`,
	} {
		if _, err := database.DecodeCommand("records.list", []byte(payload)); err == nil {
			t.Fatalf("unsafe include payload accepted: %s", payload)
		}
	}
}
