package database_test

import (
	"encoding/json"
	"strings"
	"testing"

	"brain/internal/database"
)

func TestCompositeConstraintsAndRestrictedCascadesPlan(t *testing.T) {
	ns, _ := database.Names("alpha")
	def := database.TableDefinition{
		Name: "order_lines",
		Columns: []database.ColumnDefinition{
			{Name: "tenant_code", Type: "string"},
			{Name: "order_code", Type: "string"},
			{Name: "parent_tenant", Type: "string", Nullable: true},
			{Name: "parent_code", Type: "string", Nullable: true},
			{Name: "fallback_tenant", Type: "string", Default: json.RawMessage(`"default"`)},
			{Name: "fallback_code", Type: "string", Default: json.RawMessage(`"none"`)},
			{Name: "min_qty", Type: "integer"},
			{Name: "max_qty", Type: "integer"},
			{Name: "unit_price", Type: "decimal"},
		},
		UniqueConstraints: []database.UniqueDefinition{
			{Name: "order_lines_composite_key", Columns: []string{"tenant_code", "order_code"}},
		},
		ForeignKeys: []database.ForeignKeyDefinition{
			{
				Name:             "order_lines_order_fk",
				Columns:          []string{"tenant_code", "order_code"},
				ReferenceTable:   "orders",
				ReferenceColumns: []string{"tenant_code", "code"},
				OnDelete:         "cascade",
				OnUpdate:         "cascade",
			},
			{
				Name:             "order_lines_parent_fk",
				Columns:          []string{"parent_tenant", "parent_code"},
				ReferenceTable:   "orders",
				ReferenceColumns: []string{"tenant_code", "code"},
				OnDelete:         "set_null",
				OnUpdate:         "restrict",
			},
			{
				Name:             "order_lines_fallback_fk",
				Columns:          []string{"fallback_tenant", "fallback_code"},
				ReferenceTable:   "orders",
				ReferenceColumns: []string{"tenant_code", "code"},
				OnDelete:         "set_default",
				OnUpdate:         "no_action",
			},
		},
		Checks: []database.CheckDefinition{
			{
				Name:        "qty_range",
				Column:      "min_qty",
				Operator:    "lte",
				RightColumn: "max_qty",
			},
			{
				Name:       "qty_and_price_valid",
				Combinator: "and",
				Conditions: []database.CheckCondition{
					{Column: "min_qty", Operator: "gte", Value: json.RawMessage(`1`)},
					{Column: "min_qty", Operator: "lte", RightColumn: "max_qty"},
					{Column: "unit_price", Operator: "gte", Value: json.RawMessage(`"0"`)},
				},
			},
		},
	}
	plan, err := database.CreateTablePlan(ns, def)
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.Join(plan, "\n")
	for _, fragment := range []string{
		`CONSTRAINT "order_lines_composite_key" UNIQUE ("tenant_code","order_code")`,
		`CONSTRAINT "order_lines_order_fk" FOREIGN KEY ("tenant_code","order_code") REFERENCES "` + ns.Schema + `"."orders" ("tenant_code","code") ON DELETE CASCADE ON UPDATE CASCADE`,
		`CONSTRAINT "order_lines_parent_fk" FOREIGN KEY ("parent_tenant","parent_code") REFERENCES "` + ns.Schema + `"."orders" ("tenant_code","code") ON DELETE SET NULL ON UPDATE RESTRICT`,
		`CONSTRAINT "order_lines_fallback_fk" FOREIGN KEY ("fallback_tenant","fallback_code") REFERENCES "` + ns.Schema + `"."orders" ("tenant_code","code") ON DELETE SET DEFAULT ON UPDATE NO ACTION`,
		`CONSTRAINT "qty_range" CHECK ("min_qty" <= "max_qty")`,
		`CONSTRAINT "qty_and_price_valid" CHECK (("min_qty" >= `,
		`("min_qty" <= "max_qty")`,
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing expected SQL fragment %q in:\n%s", fragment, sql)
		}
	}
}

func TestCompositeConstraintsAndRestrictedCascadesRejectUnsafeDefinitions(t *testing.T) {
	ns, _ := database.Names("alpha")
	baseCols := []database.ColumnDefinition{
		{Name: "code", Type: "string"},
		{Name: "nullable_code", Type: "string", Nullable: true},
		{Name: "default_code", Type: "string", Default: json.RawMessage(`"x"`)},
		{Name: "min_qty", Type: "integer"},
		{Name: "max_qty", Type: "integer"},
		{Name: "label", Type: "string"},
	}
	unsafeFKs := []database.ForeignKeyDefinition{
		// Invalid action name
		{Name: "fk", Columns: []string{"code"}, ReferenceTable: "orders", ReferenceColumns: []string{"code"}, OnDelete: "drop"},
		{Name: "fk", Columns: []string{"code"}, ReferenceTable: "orders", ReferenceColumns: []string{"code"}, OnUpdate: "cascade; DROP"},
		// SET NULL on non-nullable column
		{Name: "fk", Columns: []string{"code"}, ReferenceTable: "orders", ReferenceColumns: []string{"code"}, OnDelete: "set_null"},
		{Name: "fk", Columns: []string{"nullable_code", "code"}, ReferenceTable: "orders", ReferenceColumns: []string{"a", "b"}, OnUpdate: "set_null"},
		// SET DEFAULT on column without default
		{Name: "fk", Columns: []string{"nullable_code"}, ReferenceTable: "orders", ReferenceColumns: []string{"code"}, OnDelete: "set_default"},
		// ON UPDATE CASCADE/SET NULL/SET DEFAULT targeting immutable id
		{Name: "fk", Columns: []string{"code"}, ReferenceTable: "orders", ReferenceColumns: []string{"id"}, OnUpdate: "cascade"},
		{Name: "fk", Columns: []string{"nullable_code"}, ReferenceTable: "orders", ReferenceColumns: []string{"id"}, OnUpdate: "set_null"},
		{Name: "fk", Columns: []string{"default_code"}, ReferenceTable: "orders", ReferenceColumns: []string{"id"}, OnUpdate: "set_default"},
		// Self-referential cascading mutation
		{Name: "fk", Columns: []string{"code"}, ReferenceTable: "items", ReferenceColumns: []string{"code"}, OnDelete: "cascade"},
		{Name: "fk", Columns: []string{"nullable_code"}, ReferenceTable: "items", ReferenceColumns: []string{"code"}, OnUpdate: "set_null"},
		// SET NULL / SET DEFAULT referencing id column on child
		{Name: "fk", Columns: []string{"id"}, ReferenceTable: "orders", ReferenceColumns: []string{"id"}, OnDelete: "set_default"},
	}
	for _, fk := range unsafeFKs {
		def := database.TableDefinition{Name: "items", Columns: baseCols, ForeignKeys: []database.ForeignKeyDefinition{fk}}
		if _, err := database.CreateTablePlan(ns, def); err == nil {
			t.Fatalf("unsafe FK accepted: %#v", fk)
		}
	}

	unsafeChecks := []database.CheckDefinition{
		// Mismatched column types
		{Name: "chk", Column: "min_qty", Operator: "eq", RightColumn: "label"},
		// Self-comparison
		{Name: "chk", Column: "min_qty", Operator: "eq", RightColumn: "min_qty"},
		// Both value and right_column supplied
		{Name: "chk", Column: "min_qty", Operator: "lte", Value: json.RawMessage(`5`), RightColumn: "max_qty"},
		// Invalid combinator
		{Name: "chk", Combinator: "xor", Conditions: []database.CheckCondition{
			{Column: "min_qty", Operator: "gte", Value: json.RawMessage(`0`)},
			{Column: "max_qty", Operator: "gte", Value: json.RawMessage(`0`)},
		}},
		// Too few conditions in composite check
		{Name: "chk", Combinator: "and", Conditions: []database.CheckCondition{
			{Column: "min_qty", Operator: "gte", Value: json.RawMessage(`0`)},
		}},
		// Mixed top-level column and conditions
		{Name: "chk", Column: "min_qty", Combinator: "and", Conditions: []database.CheckCondition{
			{Column: "min_qty", Operator: "gte", Value: json.RawMessage(`0`)},
			{Column: "max_qty", Operator: "gte", Value: json.RawMessage(`0`)},
		}},
		// Referencing id in right_column
		{Name: "chk", Column: "label", Operator: "eq", RightColumn: "id"},
	}
	for _, chk := range unsafeChecks {
		def := database.TableDefinition{Name: "items", Columns: baseCols, Checks: []database.CheckDefinition{chk}}
		if _, err := database.CreateTablePlan(ns, def); err == nil {
			t.Fatalf("unsafe check accepted: %#v", chk)
		}
	}
}

func TestMigrationAddForeignKeyAndCompositeCheckPlan(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := database.Table{
		Name: "order_lines",
		Columns: []database.Column{
			{Name: "id", Type: "uuid"},
			{Name: "tenant_code", Type: "string"},
			{Name: "order_code", Type: "string"},
			{Name: "fallback_code", Type: "string", Nullable: true},
			{Name: "min_qty", Type: "integer"},
			{Name: "max_qty", Type: "integer"},
		},
	}
	def := database.MigrationDefinition{
		ID:                  "add-composite-fk",
		Version:             1,
		Table:               "order_lines",
		ExpectedFingerprint: strings.Repeat("b", 64),
		Steps: []database.MigrationStep{
			{Kind: "set_default", Name: "fallback_code", Default: json.RawMessage(`"none"`)},
			{Kind: "add_foreign_key", ForeignKey: &database.ForeignKeyDefinition{
				Name:             "order_lines_order_fk",
				Columns:          []string{"tenant_code", "order_code"},
				ReferenceTable:   "orders",
				ReferenceColumns: []string{"tenant_code", "code"},
				OnDelete:         "cascade",
				OnUpdate:         "restrict",
			}},
			{Kind: "add_foreign_key", ForeignKey: &database.ForeignKeyDefinition{
				Name:             "order_lines_fallback_fk",
				Columns:          []string{"fallback_code"},
				ReferenceTable:   "orders",
				ReferenceColumns: []string{"code"},
				OnDelete:         "set_default",
			}},
			{Kind: "add_check", Check: &database.CheckDefinition{
				Name:        "qty_order",
				Column:      "min_qty",
				Operator:    "lte",
				RightColumn: "max_qty",
			}},
		},
	}
	plan, err := database.BuildMigrationPlan(ns, table, def)
	if err != nil || len(plan) != 4 {
		t.Fatalf("migration plan failed: %#v %v", plan, err)
	}
	if !strings.Contains(plan[1], `ADD CONSTRAINT "order_lines_order_fk" FOREIGN KEY ("tenant_code","order_code") REFERENCES "`+ns.Schema+`"."orders" ("tenant_code","code") ON DELETE CASCADE ON UPDATE RESTRICT`) {
		t.Fatalf("unexpected add_foreign_key SQL: %s", plan[1])
	}
	if !strings.Contains(plan[2], `ON DELETE SET DEFAULT ON UPDATE NO ACTION`) {
		t.Fatalf("unexpected set_default FK SQL: %s", plan[2])
	}
	if !strings.Contains(plan[3], `CHECK ("min_qty" <= "max_qty")`) {
		t.Fatalf("unexpected composite check SQL: %s", plan[3])
	}
	// Dropping default before set_default FK must fail.
	def.Steps = []database.MigrationStep{
		{Kind: "drop_default", Name: "fallback_code"},
		{Kind: "add_foreign_key", ForeignKey: &database.ForeignKeyDefinition{
			Name:             "bad_fallback_fk",
			Columns:          []string{"fallback_code"},
			ReferenceTable:   "orders",
			ReferenceColumns: []string{"code"},
			OnDelete:         "set_default",
		}},
	}
	if _, err := database.BuildMigrationPlan(ns, table, def); err == nil {
		t.Fatal("accepted set_default FK after drop_default")
	}
}

func TestResolveCascadeAuthorizationsAndCycleDetection(t *testing.T) {
	edges := []database.CascadeEdge{
		{SourceTable: "orders", TargetTable: "customers", Columns: []string{"customer_id"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade", OnUpdate: "no_action"},
		{SourceTable: "order_lines", TargetTable: "orders", Columns: []string{"tenant", "order_code"}, ReferenceColumns: []string{"tenant", "code"}, OnDelete: "cascade", OnUpdate: "cascade"},
		{SourceTable: "shipments", TargetTable: "orders", Columns: []string{"order_id"}, ReferenceColumns: []string{"id"}, OnDelete: "set_null", OnUpdate: "no_action"},
		{SourceTable: "audit_refs", TargetTable: "shipments", Columns: []string{"shipment_order_id"}, ReferenceColumns: []string{"order_id"}, OnDelete: "no_action", OnUpdate: "set_null"},
	}

	// Deleting a customer cascades DELETE to orders -> DELETE to order_lines, SET NULL (UPDATE) to shipments -> UPDATE to audit_refs.
	auths, err := database.ResolveCascadeAuthorizations(edges, "records.delete", "customers", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []database.Authorization{
		{Kind: "records.update", Table: "audit_refs"},
		{Kind: "records.delete", Table: "order_lines"},
		{Kind: "records.delete", Table: "orders"},
		{Kind: "records.update", Table: "shipments"},
	}
	if len(auths) != len(want) {
		t.Fatalf("unexpected cascade auths: got=%#v want=%#v", auths, want)
	}
	for i := range want {
		if auths[i] != want[i] {
			t.Fatalf("cascade auth[%d]: got=%#v want=%#v", i, auths[i], want[i])
		}
	}

	// Updating an unrelated column on orders triggers no cascades.
	none, err := database.ResolveCascadeAuthorizations(edges, "records.update", "orders", []string{"status"})
	if err != nil || len(none) != 0 {
		t.Fatalf("unrelated update triggered cascades: %#v %v", none, err)
	}
	// Updating referenced column "code" on orders triggers UPDATE cascade on order_lines.
	upd, err := database.ResolveCascadeAuthorizations(edges, "records.update", "orders", []string{"code"})
	if err != nil || len(upd) != 1 || upd[0] != (database.Authorization{Kind: "records.update", Table: "order_lines"}) {
		t.Fatalf("referenced update cascade mismatch: %#v %v", upd, err)
	}

	// Cycle in cascading graph must be rejected.
	cyclic := []database.CascadeEdge{
		{SourceTable: "a", TargetTable: "b", Columns: []string{"b_id"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
		{SourceTable: "b", TargetTable: "a", Columns: []string{"a_id"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
	}
	if err := database.ValidateCascadeGraph(cyclic); err == nil {
		t.Fatal("cyclic cascade graph accepted")
	}
	if _, err := database.ResolveCascadeAuthorizations(cyclic, "records.delete", "a", nil); err == nil {
		t.Fatal("cyclic cascade resolution succeeded")
	}

	// Depth exceeding MaxCascadeDepth (4) must be rejected.
	deep := []database.CascadeEdge{
		{SourceTable: "t1", TargetTable: "t0", Columns: []string{"p"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
		{SourceTable: "t2", TargetTable: "t1", Columns: []string{"p"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
		{SourceTable: "t3", TargetTable: "t2", Columns: []string{"p"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
		{SourceTable: "t4", TargetTable: "t3", Columns: []string{"p"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
		{SourceTable: "t5", TargetTable: "t4", Columns: []string{"p"}, ReferenceColumns: []string{"id"}, OnDelete: "cascade"},
	}
	if err := database.ValidateCascadeGraph(deep); err == nil {
		t.Fatal("cascade graph exceeding max depth accepted")
	}
}
