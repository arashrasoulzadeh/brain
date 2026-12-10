package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

var (
	ErrRecentAuthRequired = errors.New("recent operator authentication required")
	ErrBackupRequired     = errors.New("verified backup prerequisite required")
	ErrExposureNotPaused  = errors.New("table exposure must be suspended before destructive migration")
	ErrMigrationBlocked   = errors.New("migration blocked by schema or exposure dependencies")
)

const (
	defaultDestructiveAuthWindow   = 15 * time.Minute
	defaultDestructiveBackupWindow = time.Hour
	maxClockSkew                   = time.Minute
)

// BackupPrerequisite attests a verified backup for the exact target project
// prior to destructive or type-changing DDL.
type BackupPrerequisite struct {
	BackupID   string    `json:"backup_id"`
	ProjectID  string    `json:"project_id"`
	Digest     string    `json:"digest"`
	VerifiedAt time.Time `json:"verified_at"`
}

// DestructiveMigrationApproval binds verified operator identity, recent
// authentication, backup prerequisite, and explicit confirmation.
type DestructiveMigrationApproval struct {
	OperatorID      string             `json:"operator_id"`
	AuthenticatedAt time.Time          `json:"authenticated_at"`
	MaxAuthAge      time.Duration      `json:"-"`
	MaxBackupAge    time.Duration      `json:"-"`
	Backup          BackupPrerequisite `json:"backup"`
	Confirmed       bool               `json:"confirmed"`
	Now             func() time.Time   `json:"-"`
	AuthorizeCommit func() error       `json:"-"`
}

type MigrationAuditEvent struct {
	Seq          int64     `json:"seq"`
	Table        string    `json:"table"`
	MigrationID  string    `json:"migration_id"`
	Action       string    `json:"action"`
	Destructive  bool      `json:"destructive"`
	OperatorID   string    `json:"operator_id"`
	AuthAt       time.Time `json:"auth_at,omitempty"`
	BackupID     string    `json:"backup_id,omitempty"`
	BackupDigest string    `json:"backup_digest,omitempty"`
	Dependencies []string  `json:"dependencies,omitempty"`
	Outcome      string    `json:"outcome"`
	Detail       string    `json:"detail,omitempty"`
	RecordedAt   time.Time `json:"recorded_at"`
}

type MigrationAuditPage struct {
	Table  string                `json:"table"`
	Events []MigrationAuditEvent `json:"events"`
	Next   int64                 `json:"next,omitempty"`
	More   bool                  `json:"more,omitempty"`
}

var allowedTypeConversions = map[string]map[string]bool{
	"integer":   {"bigint": true, "decimal": true, "float": true, "string": true},
	"bigint":    {"integer": true, "decimal": true, "string": true},
	"float":     {"decimal": true, "string": true},
	"decimal":   {"integer": true, "bigint": true, "float": true, "string": true},
	"boolean":   {"string": true},
	"uuid":      {"string": true},
	"date":      {"timestamp": true, "string": true},
	"timestamp": {"date": true, "string": true},
	"json":      {"string": true},
	"string": {
		"integer": true, "bigint": true, "decimal": true, "float": true,
		"boolean": true, "uuid": true, "date": true, "timestamp": true, "json": true,
	},
}

func isDestructiveStepKind(kind string) bool {
	switch kind {
	case "drop_column", "drop_index", "drop_constraint", "drop_table", "rename_table", "alter_column_type":
		return true
	default:
		return false
	}
}

// IsDestructiveMigration reports whether any step requires the restricted
// destructive/type-change approval, backup, and exposure-suspension workflow.
func IsDestructiveMigration(def MigrationDefinition) bool {
	for _, step := range def.Steps {
		if isDestructiveStepKind(step.Kind) {
			return true
		}
	}
	return false
}

func approvalClock(approval DestructiveMigrationApproval) time.Time {
	if approval.Now != nil {
		return approval.Now().UTC()
	}
	return time.Now().UTC()
}

func validateOperatorAuthApproval(approval DestructiveMigrationApproval) error {
	if !approval.Confirmed || !strings.HasPrefix(approval.OperatorID, "operator:") || len(approval.OperatorID) <= len("operator:") || len(approval.OperatorID) > 128 {
		return ErrRecentAuthRequired
	}
	now := approvalClock(approval)
	maxAuth := approval.MaxAuthAge
	if maxAuth <= 0 {
		maxAuth = defaultDestructiveAuthWindow
	}
	if approval.AuthenticatedAt.IsZero() || approval.AuthenticatedAt.After(now.Add(maxClockSkew)) || now.Sub(approval.AuthenticatedAt) > maxAuth {
		return ErrRecentAuthRequired
	}
	return nil
}

// ValidateDestructiveApproval enforces confirmation, recent operator
// authentication, and a fresh verified project-scoped backup prerequisite.
func ValidateDestructiveApproval(projectID string, approval DestructiveMigrationApproval) error {
	if err := validateOperatorAuthApproval(approval); err != nil {
		return err
	}
	now := approvalClock(approval)
	maxBackup := approval.MaxBackupAge
	if maxBackup <= 0 {
		maxBackup = defaultDestructiveBackupWindow
	}
	b := approval.Backup
	if !keyPattern.MatchString(b.BackupID) || b.ProjectID != projectID || !validFingerprint(b.Digest) ||
		b.VerifiedAt.IsZero() || b.VerifiedAt.After(now.Add(maxClockSkew)) || now.Sub(b.VerifiedAt) > maxBackup {
		return ErrBackupRequired
	}
	return nil
}

// BuildDestructiveMigrationPlan validates and compiles restricted destructive
// and allowlisted column type-change DDL without accepting arbitrary SQL.
func BuildDestructiveMigrationPlan(namespace Namespace, table Table, definition MigrationDefinition) ([]string, error) {
	if !keyPattern.MatchString(definition.ID) || definition.Version < 1 || table.Name != definition.Table ||
		!validFingerprint(definition.ExpectedFingerprint) || len(definition.Steps) == 0 || len(definition.Steps) > 32 ||
		definition.ReadExposure != nil {
		return nil, ErrQuery
	}
	if _, err := schemaObjectName(definition.Table); err != nil {
		return nil, err
	}
	target, err := qualifiedRelation(namespace, definition.Table)
	if err != nil {
		return nil, err
	}
	metadata := map[string]Column{}
	for _, col := range table.Columns {
		metadata[col.Name] = col
	}
	plan := make([]string, 0, len(definition.Steps))
	for _, step := range definition.Steps {
		if !isDestructiveStepKind(step.Kind) {
			// Delegate individual non-destructive steps cleanly via single-step simulation.
			subTable := Table{Name: definition.Table, Columns: make([]Column, 0, len(metadata))}
			for _, col := range metadata {
				subTable.Columns = append(subTable.Columns, col)
			}
			subDef := MigrationDefinition{
				ID: definition.ID, Version: definition.Version, Table: definition.Table,
				ExpectedFingerprint: definition.ExpectedFingerprint, Steps: []MigrationStep{step},
			}
			stmts, err := BuildMigrationPlan(namespace, subTable, subDef)
			if err != nil {
				return nil, err
			}
			plan = append(plan, stmts...)
			switch step.Kind {
			case "add_column":
				metadata[step.Column.Name] = Column{Name: step.Column.Name, Type: step.Column.Type, Nullable: step.Column.Nullable, HasDefault: step.Column.Default != nil}
			case "rename_column":
				meta := metadata[step.Name]
				delete(metadata, step.Name)
				meta.Name = step.NewName
				metadata[step.NewName] = meta
			case "set_default":
				meta := metadata[step.Name]
				meta.HasDefault = true
				metadata[step.Name] = meta
			case "drop_default":
				meta := metadata[step.Name]
				meta.HasDefault = false
				metadata[step.Name] = meta
			case "set_not_null":
				meta := metadata[step.Name]
				meta.Nullable = false
				metadata[step.Name] = meta
			case "drop_not_null":
				meta := metadata[step.Name]
				meta.Nullable = true
				metadata[step.Name] = meta
			}
			continue
		}
		if step.Column != nil || step.Index != nil || step.Unique != nil || step.ForeignKey != nil || step.Check != nil || step.Default != nil {
			return nil, ErrQuery
		}
		switch step.Kind {
		case "drop_column":
			if step.NewName != "" || step.TargetType != "" || step.Name == "id" || strings.HasPrefix(step.Name, "_brain_") {
				return nil, ErrQuery
			}
			if _, ok := metadata[step.Name]; !ok {
				return nil, ErrQuery
			}
			colName, err := schemaObjectName(step.Name)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "ALTER TABLE "+target+" DROP COLUMN "+colName)
			delete(metadata, step.Name)
		case "alter_column_type":
			if step.NewName != "" || step.Name == "id" || strings.HasPrefix(step.Name, "_brain_") {
				return nil, ErrQuery
			}
			meta, ok := metadata[step.Name]
			if !ok || !allowedTypeConversions[meta.Type][step.TargetType] {
				return nil, ErrQuery
			}
			sqlType, ok := columnTypes[step.TargetType]
			if !ok {
				return nil, ErrQuery
			}
			colName, err := schemaObjectName(step.Name)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "ALTER TABLE "+target+" ALTER COLUMN "+colName+" TYPE "+sqlType+" USING "+colName+"::"+sqlType)
			meta.Type = step.TargetType
			metadata[step.Name] = meta
		case "drop_index":
			if step.NewName != "" || step.TargetType != "" {
				return nil, ErrQuery
			}
			if _, err := schemaObjectName(step.Name); err != nil {
				return nil, err
			}
			idx, err := qualifiedRelation(namespace, step.Name)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "DROP INDEX "+idx)
		case "drop_constraint":
			if step.NewName != "" || step.TargetType != "" {
				return nil, ErrQuery
			}
			conName, err := schemaObjectName(step.Name)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "ALTER TABLE "+target+" DROP CONSTRAINT "+conName)
		case "drop_table":
			if len(definition.Steps) != 1 || step.Name != "" || step.NewName != "" || step.TargetType != "" {
				return nil, ErrQuery
			}
			plan = append(plan, "DROP TABLE "+target)
		case "rename_table":
			if len(definition.Steps) != 1 || step.Name != "" || step.TargetType != "" || step.NewName == definition.Table {
				return nil, ErrQuery
			}
			newTable, err := schemaObjectName(step.NewName)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "ALTER TABLE "+target+" RENAME TO "+newTable)
		default:
			return nil, ErrQuery
		}
	}
	return plan, nil
}

// CheckMigrationDependencies inspects PostgreSQL constraints and indexes to
// ensure destructive/type-change steps do not break referencing FKs, unique
// keys, checks, or indexes without dropping them explicitly first.
func CheckMigrationDependencies(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, def MigrationDefinition) ([]string, error) {
	edges, err := LoadCascadeEdges(ctx, tx, ns)
	if err != nil {
		return nil, err
	}
	droppedConstraints := map[string]bool{}
	droppedIndexes := map[string]bool{}
	var blockers []string

	for _, step := range def.Steps {
		switch step.Kind {
		case "drop_constraint":
			// Cannot drop primary key or a unique constraint referenced by an incoming FK.
			var conType string
			var colsJSON sql.NullString
			err := tx.QueryRowContext(ctx, `SELECT k.contype::text,
 (SELECT pg_catalog.jsonb_agg(a.attname ORDER BY v.ord)
  FROM pg_catalog.unnest(k.conkey) WITH ORDINALITY AS v(attnum,ord)
  JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=v.attnum)::text
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid=k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND k.conname=$3`, ns.Schema, table.Name, step.Name).Scan(&conType, &colsJSON)
			if err != nil {
				blockers = append(blockers, "missing_constraint:"+step.Name)
				continue
			}
			if conType == "p" {
				blockers = append(blockers, "primary_key:"+step.Name)
				continue
			}
			if conType == "u" && colsJSON.Valid {
				var cols []string
				_ = json.Unmarshal([]byte(colsJSON.String), &cols)
				for _, edge := range edges {
					if edge.TargetTable == table.Name && columnsIntersect(edge.ReferenceColumns, cols) {
						blockers = append(blockers, fmt.Sprintf("incoming_fk:%s.%s", edge.SourceTable, edge.ConstraintName))
					}
				}
			}
			droppedConstraints[step.Name] = true
		case "drop_index":
			var isPrimary, isConstraint bool
			err := tx.QueryRowContext(ctx, `SELECT i.indisprimary, EXISTS(SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conindid=i.indexrelid)
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ix ON ix.oid=i.indexrelid
JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND ix.relname=$3`, ns.Schema, table.Name, step.Name).Scan(&isPrimary, &isConstraint)
			if err != nil {
				blockers = append(blockers, "missing_index:"+step.Name)
				continue
			}
			if isPrimary || isConstraint {
				blockers = append(blockers, "constraint_backed_index:"+step.Name)
				continue
			}
			droppedIndexes[step.Name] = true
		case "drop_table", "rename_table":
			for _, edge := range edges {
				if edge.TargetTable == table.Name && edge.SourceTable != table.Name {
					blockers = append(blockers, fmt.Sprintf("incoming_fk:%s.%s", edge.SourceTable, edge.ConstraintName))
				}
			}
		case "drop_column", "alter_column_type":
			// Check incoming and outgoing FKs referencing this column.
			for _, edge := range edges {
				if edge.SourceTable == table.Name && slices.Contains(edge.Columns, step.Name) && !droppedConstraints[edge.ConstraintName] {
					blockers = append(blockers, fmt.Sprintf("outgoing_fk:%s", edge.ConstraintName))
				}
				if edge.TargetTable == table.Name && slices.Contains(edge.ReferenceColumns, step.Name) {
					blockers = append(blockers, fmt.Sprintf("incoming_fk:%s.%s", edge.SourceTable, edge.ConstraintName))
				}
			}
			// Check constraints (unique/check) referencing this column.
			rows, err := tx.QueryContext(ctx, `SELECT k.conname::text
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid=k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=ANY(k.conkey)
WHERE n.nspname=$1 AND c.relname=$2 AND a.attname=$3 AND k.contype IN ('u','c')`, ns.Schema, table.Name, step.Name)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var conName string
				if err := rows.Scan(&conName); err != nil {
					rows.Close()
					return nil, err
				}
				if !droppedConstraints[conName] {
					blockers = append(blockers, "constraint:"+conName)
				}
			}
			rows.Close()
			// Check non-primary indexes referencing this column.
			idxRows, err := tx.QueryContext(ctx, `SELECT ix.relname::text
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ix ON ix.oid=i.indexrelid
JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=ANY(i.indkey::smallint[])
WHERE n.nspname=$1 AND c.relname=$2 AND a.attname=$3 AND NOT i.indisprimary`, ns.Schema, table.Name, step.Name)
			if err != nil {
				return nil, err
			}
			for idxRows.Next() {
				var idxName string
				if err := idxRows.Scan(&idxName); err != nil {
					idxRows.Close()
					return nil, err
				}
				if !droppedIndexes[idxName] && !droppedConstraints[idxName] {
					blockers = append(blockers, "index:"+idxName)
				}
			}
			idxRows.Close()
		}
	}
	sort.Strings(blockers)
	blockers = slices.Compact(blockers)
	if len(blockers) > 0 {
		return blockers, ErrMigrationBlocked
	}
	return nil, nil
}

func recordMigrationAuditTx(ctx context.Context, tx *sql.Tx, ns Namespace, event MigrationAuditEvent) error {
	audit, err := qualifiedRelation(ns, "_brain_schema_audit")
	if err != nil {
		return err
	}
	depsJSON, err := json.Marshal(event.Dependencies)
	if err != nil || event.Dependencies == nil {
		depsJSON = []byte("[]")
	}
	var authAt interface{}
	if !event.AuthAt.IsZero() {
		authAt = event.AuthAt.UTC()
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO "+audit+" (table_name,migration_id,action,destructive,operator_id,auth_at,backup_id,backup_digest,dependencies,outcome,detail) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,$11)",
		event.Table, event.MigrationID, event.Action, event.Destructive, event.OperatorID, authAt, event.BackupID, event.BackupDigest, string(depsJSON), event.Outcome, event.Detail)
	return err
}

func recordMigrationAuditStandalone(ctx context.Context, pool *sql.DB, projectID string, event MigrationAuditEvent) {
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if recordMigrationAuditTx(ctx, tx, ns, event) == nil {
		_ = tx.Commit()
	}
}

// recheckMigrationApproval verifies authority again before returning a successful
// result or committing schema changes. The optional host callback binds the
// approval to a live operator session for router-driven operations.
func recheckMigrationApproval(projectID string, approval DestructiveMigrationApproval) error {
	if projectID != "" {
		if err := ValidateDestructiveApproval(projectID, approval); err != nil {
			return err
		}
	} else if err := validateOperatorAuthApproval(approval); err != nil {
		return err
	}
	if approval.AuthorizeCommit != nil {
		return approval.AuthorizeCommit()
	}
	return nil
}

// SuspendTableExposure fails closed on all published/server policies for table,
// preserving the previous exposure for potential rollback before destructive DDL.
func SuspendTableExposure(ctx context.Context, pool *sql.DB, projectID, tableName string, approval DestructiveMigrationApproval) (MigrationResult, error) {
	if err := validateOperatorAuthApproval(approval); err != nil {
		return MigrationResult{}, err
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationResult{}, err
	}
	defer tx.Rollback()
	table, err := Inspect(ctx, tx, ns, tableName)
	if err != nil {
		return MigrationResult{}, err
	}
	version, before, err := registeredFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	var currentExposure []byte
	var alreadySuspended bool
	if err := tx.QueryRowContext(ctx, "SELECT read_exposure, exposure_suspended FROM "+registry+" WHERE table_name=$1", table.Name).Scan(&currentExposure, &alreadySuspended); err != nil {
		return MigrationResult{}, ErrSchemaDrift
	}
	if alreadySuspended {
		if err := recheckMigrationApproval("", approval); err != nil {
			return MigrationResult{}, err
		}
		return MigrationResult{Table: table.Name, Version: version, Fingerprint: before}, nil
	}
	target, _ := qualifiedRelation(ns, table.Name)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return MigrationResult{}, err
	}
	// Reset RLS policies to private operator-only so published/server access fails closed.
	privatePlan, err := ReadExposurePlan(ns, table, ReadExposure{Mode: "private"})
	if err != nil {
		return MigrationResult{}, err
	}
	for _, stmt := range privatePlan {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return MigrationResult{}, err
		}
	}
	after, err := SchemaFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE `+registry+` SET fingerprint=$2, read_exposure='{"mode":"private"}'::jsonb, exposure_suspended=TRUE, suspended_exposure=$3::jsonb WHERE table_name=$1`,
		table.Name, after, string(currentExposure)); err != nil {
		return MigrationResult{}, err
	}
	if err := recordMigrationAuditTx(ctx, tx, ns, MigrationAuditEvent{
		Table: table.Name, MigrationID: "suspend", Action: "suspend_exposure", Destructive: true,
		OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
		BackupID: approval.Backup.BackupID, BackupDigest: approval.Backup.Digest,
		Outcome: "applied",
	}); err != nil {
		return MigrationResult{}, err
	}
	if err := recheckMigrationApproval("", approval); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, err
	}
	return MigrationResult{Table: table.Name, Version: version, Fingerprint: after, Statements: privatePlan}, nil
}

// ApplyDestructiveMigration executes restricted destructive or column type-change
// DDL only after recent operator authentication, verified backup attestation,
// exposure suspension, and catalog dependency checks pass.
func ApplyDestructiveMigration(ctx context.Context, pool *sql.DB, projectID string, definition MigrationDefinition, mode string, approval DestructiveMigrationApproval) (MigrationResult, error) {
	if mode != "preview" && mode != "dry-run" && mode != "apply" {
		return MigrationResult{}, ErrQuery
	}
	if err := ValidateDestructiveApproval(projectID, approval); err != nil {
		return MigrationResult{}, err
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationResult{}, err
	}
	defer tx.Rollback()
	table, err := Inspect(ctx, tx, ns, definition.Table)
	if err != nil {
		return MigrationResult{}, err
	}
	version, before, err := registeredFingerprint(ctx, tx, ns, definition.Table)
	if err != nil {
		return MigrationResult{}, err
	}
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	history, _ := qualifiedRelation(ns, "_brain_schema_history")
	var currentExposure []byte
	var suspended bool
	if err := tx.QueryRowContext(ctx, "SELECT read_exposure, exposure_suspended FROM "+registry+" WHERE table_name=$1", table.Name).Scan(&currentExposure, &suspended); err != nil {
		return MigrationResult{}, ErrSchemaDrift
	}
	var currentPolicy ReadExposure
	if json.Unmarshal(currentExposure, &currentPolicy) != nil {
		return MigrationResult{}, ErrSchemaDrift
	}
	if !suspended && (currentPolicy.Mode != "private" || currentPolicy.ServerReads || len(currentPolicy.ServerWrites) != 0) {
		tx.Rollback()
		recordMigrationAuditStandalone(ctx, pool, projectID, MigrationAuditEvent{
			Table: table.Name, MigrationID: definition.ID, Action: "apply_destructive", Destructive: true,
			OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
			BackupID: approval.Backup.BackupID, BackupDigest: approval.Backup.Digest,
			Outcome: "rejected", Detail: ErrExposureNotPaused.Error(),
		})
		return MigrationResult{}, ErrExposureNotPaused
	}
	encoded, err := json.Marshal(definition)
	if err != nil || len(encoded) > 128*1024 {
		return MigrationResult{}, ErrQuery
	}
	sum := sha256.Sum256(encoded)
	digest := hex.EncodeToString(sum[:])
	var savedDigest, savedTable, savedAfter string
	var savedVersion int64
	err = tx.QueryRowContext(ctx, "SELECT digest,table_name,version,after_fingerprint FROM "+history+" WHERE migration_id=$1", definition.ID).Scan(&savedDigest, &savedTable, &savedVersion, &savedAfter)
	if err == nil {
		if savedDigest != digest || savedTable != definition.Table || savedVersion != definition.Version {
			return MigrationResult{}, ErrMigrationConflict
		}
		if err := recheckMigrationApproval(projectID, approval); err != nil {
			return MigrationResult{}, err
		}
		return MigrationResult{Table: savedTable, Version: savedVersion, Fingerprint: savedAfter, Replayed: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MigrationResult{}, err
	}
	if definition.Version != version+1 || definition.ExpectedFingerprint != before {
		return MigrationResult{}, ErrMigrationConflict
	}
	plan, err := BuildDestructiveMigrationPlan(ns, table, definition)
	if err != nil {
		return MigrationResult{}, err
	}
	blockers, depErr := CheckMigrationDependencies(ctx, tx, ns, table, definition)
	if depErr != nil {
		tx.Rollback()
		recordMigrationAuditStandalone(ctx, pool, projectID, MigrationAuditEvent{
			Table: table.Name, MigrationID: definition.ID, Action: "apply_destructive", Destructive: true,
			OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
			BackupID: approval.Backup.BackupID, BackupDigest: approval.Backup.Digest,
			Dependencies: blockers, Outcome: "rejected", Detail: depErr.Error(),
		})
		return MigrationResult{}, depErr
	}
	result := MigrationResult{Table: table.Name, Version: definition.Version, Fingerprint: before, Statements: plan}
	if mode == "preview" {
		if err := recheckMigrationApproval(projectID, approval); err != nil {
			return MigrationResult{}, err
		}
		return result, nil
	}
	target, _ := qualifiedRelation(ns, table.Name)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return MigrationResult{}, err
	}
	if err := verifyFingerprint(ctx, tx, ns, table.Name); err != nil {
		return MigrationResult{}, err
	}
	for _, stmt := range plan {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			tx.Rollback()
			recordMigrationAuditStandalone(ctx, pool, projectID, MigrationAuditEvent{
				Table: table.Name, MigrationID: definition.ID, Action: "apply_destructive", Destructive: true,
				OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
				BackupID: approval.Backup.BackupID, BackupDigest: approval.Backup.Digest,
				Outcome: "rolled_back", Detail: "ddl execution failed",
			})
			return MigrationResult{}, err
		}
	}
	isDropTable := len(definition.Steps) == 1 && definition.Steps[0].Kind == "drop_table"
	isRenameTable := len(definition.Steps) == 1 && definition.Steps[0].Kind == "rename_table"
	finalTableName := table.Name
	if isRenameTable {
		finalTableName = definition.Steps[0].NewName
	}
	var after string
	if isDropTable {
		after = strings.Repeat("0", 64)
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+registry+" WHERE table_name=$1", table.Name); err != nil {
			return MigrationResult{}, err
		}
	} else {
		if _, err := inspectCatalog(ctx, tx, ns, finalTableName); err != nil {
			return MigrationResult{}, err
		}
		after, err = SchemaFingerprint(ctx, tx, ns, finalTableName)
		if err != nil {
			return MigrationResult{}, err
		}
		if isRenameTable {
			if _, err := tx.ExecContext(ctx, "UPDATE "+registry+" SET table_name=$2, version=$3, fingerprint=$4, exposure_suspended=TRUE WHERE table_name=$1", table.Name, finalTableName, definition.Version, after); err != nil {
				return MigrationResult{}, err
			}
		} else {
			if _, err := tx.ExecContext(ctx, "UPDATE "+registry+" SET version=$2, fingerprint=$3, exposure_suspended=TRUE WHERE table_name=$1", table.Name, definition.Version, after); err != nil {
				return MigrationResult{}, err
			}
		}
	}
	result.Table = finalTableName
	result.Fingerprint = after
	if _, err := tx.ExecContext(ctx, "INSERT INTO "+history+" (table_name,version,migration_id,digest,before_fingerprint,after_fingerprint,definition,applied_by) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)",
		table.Name, definition.Version, definition.ID, digest, before, after, string(encoded), approval.OperatorID); err != nil {
		return MigrationResult{}, err
	}
	if mode == "dry-run" {
		result.DryRun = true
		if err := recheckMigrationApproval(projectID, approval); err != nil {
			return MigrationResult{}, err
		}
		return result, nil
	}
	if err := recordMigrationAuditTx(ctx, tx, ns, MigrationAuditEvent{
		Table: finalTableName, MigrationID: definition.ID, Action: "apply_destructive", Destructive: true,
		OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
		BackupID: approval.Backup.BackupID, BackupDigest: approval.Backup.Digest,
		Outcome: "applied",
	}); err != nil {
		return MigrationResult{}, err
	}
	if err := recheckMigrationApproval(projectID, approval); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, err
	}
	return result, nil
}

// RollbackSuspendedExposure restores the pre-suspension exposure policy when
// an operator aborts before destructive changes break the saved policy.
func RollbackSuspendedExposure(ctx context.Context, pool *sql.DB, projectID, tableName, expectedFingerprint string, approval DestructiveMigrationApproval) (MigrationResult, error) {
	if !validFingerprint(expectedFingerprint) {
		return MigrationResult{}, ErrQuery
	}
	if err := validateOperatorAuthApproval(approval); err != nil {
		return MigrationResult{}, err
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationResult{}, err
	}
	defer tx.Rollback()
	table, err := Inspect(ctx, tx, ns, tableName)
	if err != nil {
		return MigrationResult{}, err
	}
	version, before, err := registeredFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	if before != expectedFingerprint {
		return MigrationResult{}, ErrMigrationConflict
	}
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	var suspended bool
	var savedBytes []byte
	if err := tx.QueryRowContext(ctx, "SELECT exposure_suspended, suspended_exposure FROM "+registry+" WHERE table_name=$1", table.Name).Scan(&suspended, &savedBytes); err != nil || !suspended || len(savedBytes) == 0 {
		return MigrationResult{}, ErrMigrationConflict
	}
	var savedPolicy ReadExposure
	dec := json.NewDecoder(bytes.NewReader(savedBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&savedPolicy); err != nil || validateReadExposure(table, savedPolicy) != nil {
		return MigrationResult{}, ErrSchemaDrift
	}
	target, _ := qualifiedRelation(ns, table.Name)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return MigrationResult{}, err
	}
	plan, err := ReadExposurePlan(ns, table, savedPolicy)
	if err != nil {
		return MigrationResult{}, err
	}
	for _, stmt := range plan {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return MigrationResult{}, err
		}
	}
	if err := verifyReadExposurePolicy(ctx, tx, ns, table, savedPolicy); err != nil {
		return MigrationResult{}, err
	}
	after, err := SchemaFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE "+registry+" SET fingerprint=$2, read_exposure=$3::jsonb, exposure_suspended=FALSE, suspended_exposure=NULL WHERE table_name=$1",
		table.Name, after, string(savedBytes)); err != nil {
		return MigrationResult{}, err
	}
	if err := recordMigrationAuditTx(ctx, tx, ns, MigrationAuditEvent{
		Table: table.Name, MigrationID: "rollback-suspension", Action: "rollback_suspension", Destructive: true,
		OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
		Outcome: "applied",
	}); err != nil {
		return MigrationResult{}, err
	}
	if err := recheckMigrationApproval("", approval); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, err
	}
	return MigrationResult{Table: table.Name, Version: version, Fingerprint: after, Statements: plan}, nil
}

// RepublishSuspendedTable applies an explicitly reviewed ReadExposure against
// the post-migration catalog and clears the exposure suspension flag atomically.
func RepublishSuspendedTable(ctx context.Context, pool *sql.DB, projectID, tableName, migrationID string, expectedVersion int64, expectedFingerprint string, reviewed ReadExposure, approval DestructiveMigrationApproval) (MigrationResult, error) {
	if !keyPattern.MatchString(migrationID) || expectedVersion < 1 || !validFingerprint(expectedFingerprint) {
		return MigrationResult{}, ErrQuery
	}
	if err := validateOperatorAuthApproval(approval); err != nil {
		return MigrationResult{}, err
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationResult{}, err
	}
	defer tx.Rollback()
	table, err := Inspect(ctx, tx, ns, tableName)
	if err != nil {
		return MigrationResult{}, err
	}
	version, before, err := registeredFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	if expectedVersion != version+1 || before != expectedFingerprint {
		return MigrationResult{}, ErrMigrationConflict
	}
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	history, _ := qualifiedRelation(ns, "_brain_schema_history")
	var suspended bool
	if err := tx.QueryRowContext(ctx, "SELECT exposure_suspended FROM "+registry+" WHERE table_name=$1", table.Name).Scan(&suspended); err != nil || !suspended {
		return MigrationResult{}, ErrMigrationConflict
	}
	if err := checkExposurePolicyNames(ctx, tx, ns, table.Name); err != nil {
		return MigrationResult{}, err
	}
	plan, err := ReadExposurePlan(ns, table, reviewed)
	if err != nil {
		return MigrationResult{}, err
	}
	target, _ := qualifiedRelation(ns, table.Name)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return MigrationResult{}, err
	}
	for _, stmt := range plan {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return MigrationResult{}, err
		}
	}
	if err := verifyReadExposurePolicy(ctx, tx, ns, table, reviewed); err != nil {
		return MigrationResult{}, err
	}
	policyJSON, err := json.Marshal(reviewed)
	if err != nil {
		return MigrationResult{}, err
	}
	after, err := SchemaFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	defJSON, err := json.Marshal(MigrationDefinition{ID: migrationID, Version: expectedVersion, Table: table.Name, ExpectedFingerprint: expectedFingerprint, ReadExposure: &reviewed})
	if err != nil {
		return MigrationResult{}, err
	}
	sum := sha256.Sum256(defJSON)
	if _, err := tx.ExecContext(ctx, "INSERT INTO "+history+" (table_name,version,migration_id,digest,before_fingerprint,after_fingerprint,definition,applied_by) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)",
		table.Name, expectedVersion, migrationID, hex.EncodeToString(sum[:]), before, after, string(defJSON), approval.OperatorID); err != nil {
		return MigrationResult{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE "+registry+" SET version=$2, fingerprint=$3, read_exposure=$4::jsonb, exposure_suspended=FALSE, suspended_exposure=NULL WHERE table_name=$1",
		table.Name, expectedVersion, after, string(policyJSON)); err != nil {
		return MigrationResult{}, err
	}
	if err := recordMigrationAuditTx(ctx, tx, ns, MigrationAuditEvent{
		Table: table.Name, MigrationID: migrationID, Action: "republish_exposure", Destructive: true,
		OperatorID: approval.OperatorID, AuthAt: approval.AuthenticatedAt,
		Outcome: "applied",
	}); err != nil {
		return MigrationResult{}, err
	}
	if err := recheckMigrationApproval("", approval); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, err
	}
	return MigrationResult{Table: table.Name, Version: expectedVersion, Fingerprint: after, Statements: plan}, nil
}

// ReviewMigrationAudit returns a bounded, cursor-paginated slice of durable
// destructive-migration audit events using the privileged migration connection.
func ReviewMigrationAudit(ctx context.Context, pool *sql.DB, projectID, tableName string, afterSeq int64, limit int) (MigrationAuditPage, error) {
	if afterSeq < 0 || limit < 1 || limit > 100 {
		return MigrationAuditPage{}, ErrQuery
	}
	if tableName != "" {
		if _, err := schemaObjectName(tableName); err != nil {
			return MigrationAuditPage{}, err
		}
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationAuditPage{}, err
	}
	defer tx.Rollback()
	audit, _ := qualifiedRelation(ns, "_brain_schema_audit")
	var rows *sql.Rows
	if tableName != "" {
		rows, err = tx.QueryContext(ctx, "SELECT seq,table_name,migration_id,action,destructive,operator_id,auth_at,backup_id,backup_digest,dependencies::text,outcome,detail,recorded_at FROM "+audit+" WHERE table_name=$1 AND seq>$2 ORDER BY seq ASC LIMIT $3", tableName, afterSeq, limit+1)
	} else {
		rows, err = tx.QueryContext(ctx, "SELECT seq,table_name,migration_id,action,destructive,operator_id,auth_at,backup_id,backup_digest,dependencies::text,outcome,detail,recorded_at FROM "+audit+" WHERE seq>$1 ORDER BY seq ASC LIMIT $2", afterSeq, limit+1)
	}
	if err != nil {
		return MigrationAuditPage{}, err
	}
	defer rows.Close()
	events := []MigrationAuditEvent{}
	for rows.Next() {
		var ev MigrationAuditEvent
		var authAt sql.NullTime
		var depsJSON string
		if err := rows.Scan(&ev.Seq, &ev.Table, &ev.MigrationID, &ev.Action, &ev.Destructive, &ev.OperatorID, &authAt, &ev.BackupID, &ev.BackupDigest, &depsJSON, &ev.Outcome, &ev.Detail, &ev.RecordedAt); err != nil {
			return MigrationAuditPage{}, err
		}
		if authAt.Valid {
			ev.AuthAt = authAt.Time.UTC()
		}
		ev.RecordedAt = ev.RecordedAt.UTC()
		_ = json.Unmarshal([]byte(depsJSON), &ev.Dependencies)
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return MigrationAuditPage{}, err
	}
	page := MigrationAuditPage{Table: tableName, Events: events}
	if len(events) > limit {
		page.Events = events[:limit]
		page.More = true
		page.Next = page.Events[limit-1].Seq
	}
	return page, nil
}
