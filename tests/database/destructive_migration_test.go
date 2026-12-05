package database_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
)

func TestDestructiveAndTypeChangeMigrationPlan(t *testing.T) {
	ns, _ := database.Names("alpha")
	table := database.Table{
		Name: "orders",
		Columns: []database.Column{
			{Name: "id", Type: "uuid"},
			{Name: "count", Type: "integer"},
			{Name: "code", Type: "string"},
			{Name: "legacy_note", Type: "string", Nullable: true},
			{Name: "payload", Type: "binary", Nullable: true},
		},
	}

	def := database.MigrationDefinition{
		ID:                  "destructive-v1",
		Version:             1,
		Table:               "orders",
		ExpectedFingerprint: strings.Repeat("a", 64),
		Steps: []database.MigrationStep{
			{Kind: "alter_column_type", Name: "count", TargetType: "bigint"},
			{Kind: "alter_column_type", Name: "code", TargetType: "integer"},
			{Kind: "drop_column", Name: "legacy_note"},
			{Kind: "drop_index", Name: "orders_legacy_idx"},
			{Kind: "drop_constraint", Name: "orders_legacy_chk"},
		},
	}

	// Non-destructive planner MUST reject destructive/type-change steps.
	if _, err := database.BuildMigrationPlan(ns, table, def); err == nil {
		t.Fatal("non-destructive BuildMigrationPlan accepted destructive steps")
	}
	if !database.IsDestructiveMigration(def) {
		t.Fatal("IsDestructiveMigration returned false")
	}

	plan, err := database.BuildDestructiveMigrationPlan(ns, table, def)
	if err != nil || len(plan) != 5 {
		t.Fatalf("BuildDestructiveMigrationPlan failed: %#v %v", plan, err)
	}
	for i, fragment := range []string{
		`ALTER COLUMN "count" TYPE BIGINT USING "count"::BIGINT`,
		`ALTER COLUMN "code" TYPE INTEGER USING "code"::INTEGER`,
		`DROP COLUMN "legacy_note"`,
		`DROP INDEX "` + ns.Schema + `"."orders_legacy_idx"`,
		`DROP CONSTRAINT "orders_legacy_chk"`,
	} {
		if !strings.Contains(plan[i], fragment) {
			t.Fatalf("step %d missing %q in %s", i, fragment, plan[i])
		}
	}

	// Unsafe conversions and reserved columns must be rejected.
	for _, bad := range []database.MigrationStep{
		{Kind: "drop_column", Name: "id"},
		{Kind: "drop_column", Name: "_brain_version"},
		{Kind: "alter_column_type", Name: "id", TargetType: "string"},
		{Kind: "alter_column_type", Name: "payload", TargetType: "integer"},
		{Kind: "alter_column_type", Name: "count", TargetType: "integer"}, // same type no-op rejected
		{Kind: "drop_index", Name: "_brain_idx"},
		{Kind: "drop_constraint", Name: "_brain_pk"},
		{Kind: "rename_table", NewName: "_brain_evil"},
	} {
		badDef := def
		badDef.Steps = []database.MigrationStep{bad}
		if _, err := database.BuildDestructiveMigrationPlan(ns, table, badDef); err == nil {
			t.Fatalf("unsafe destructive step accepted: %#v", bad)
		}
	}
}

func TestDestructiveMigrationApprovalEnforcesRecentAuthAndBackup(t *testing.T) {
	now := time.Date(2026, 12, 6, 1, 0, 0, 0, time.UTC)
	valid := database.DestructiveMigrationApproval{
		OperatorID:      "operator:root",
		AuthenticatedAt: now.Add(-5 * time.Minute),
		Confirmed:       true,
		Now:             func() time.Time { return now },
		Backup: database.BackupPrerequisite{
			BackupID:   "backup-20261206",
			ProjectID:  "alpha",
			Digest:     strings.Repeat("b", 64),
			VerifiedAt: now.Add(-10 * time.Minute),
		},
	}
	if err := database.ValidateDestructiveApproval("alpha", valid); err != nil {
		t.Fatalf("valid approval rejected: %v", err)
	}

	// Unconfirmed rejected.
	unconfirmed := valid
	unconfirmed.Confirmed = false
	if err := database.ValidateDestructiveApproval("alpha", unconfirmed); err == nil {
		t.Fatal("unconfirmed approval accepted")
	}

	// Stale operator auth rejected.
	staleAuth := valid
	staleAuth.AuthenticatedAt = now.Add(-20 * time.Minute)
	if err := database.ValidateDestructiveApproval("alpha", staleAuth); !errors.Is(err, database.ErrRecentAuthRequired) {
		t.Fatalf("expected ErrRecentAuthRequired, got %v", err)
	}

	// Missing, stale, or cross-project backup rejected.
	staleBackup := valid
	staleBackup.Backup.VerifiedAt = now.Add(-2 * time.Hour)
	if err := database.ValidateDestructiveApproval("alpha", staleBackup); !errors.Is(err, database.ErrBackupRequired) {
		t.Fatalf("expected ErrBackupRequired for stale backup, got %v", err)
	}
	wrongProject := valid
	wrongProject.Backup.ProjectID = "beta"
	if err := database.ValidateDestructiveApproval("alpha", wrongProject); !errors.Is(err, database.ErrBackupRequired) {
		t.Fatalf("expected ErrBackupRequired for cross-project backup, got %v", err)
	}
	badDigest := valid
	badDigest.Backup.Digest = "not-sha256"
	if err := database.ValidateDestructiveApproval("alpha", badDigest); !errors.Is(err, database.ErrBackupRequired) {
		t.Fatalf("expected ErrBackupRequired for malformed digest, got %v", err)
	}
}
