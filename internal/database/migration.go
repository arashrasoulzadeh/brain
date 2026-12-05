package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrMigrationConflict = errors.New("migration ID, version, or fingerprint conflict")

type MigrationResult struct {
	Table                 string   `json:"table"`
	Version               int64    `json:"version"`
	Fingerprint           string   `json:"fingerprint"`
	RegisteredFingerprint string   `json:"registered_fingerprint,omitempty"`
	Drifted               bool     `json:"drifted,omitempty"`
	Statements            []string `json:"statements,omitempty"`
	Replayed              bool     `json:"replayed,omitempty"`
	DryRun                bool     `json:"dry_run,omitempty"`
}

func beginSchemaWork(ctx context.Context, pool *sql.DB, projectID string) (*sql.Tx, Namespace, error) {
	if pool == nil {
		return nil, Namespace{}, ErrUnavailable
	}
	ns, err := Names(projectID)
	if err != nil {
		return nil, Namespace{}, err
	}
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, Namespace{}, err
	}
	owner, err := QuoteIdentifier(ns.Owner)
	if err != nil {
		tx.Rollback()
		return nil, Namespace{}, err
	}
	for _, statement := range []string{"SET LOCAL ROLE " + owner, "SET LOCAL search_path = pg_catalog", "SET LOCAL lock_timeout = '5s'", "SET LOCAL statement_timeout = '30s'"} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			tx.Rollback()
			return nil, Namespace{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))`, ns.Schema); err != nil {
		tx.Rollback()
		return nil, Namespace{}, err
	}
	return tx, ns, nil
}

// ReviewSchema is an offline migration-connection operation. It returns the
// current structural fingerprint even for an unregistered table; no changes
// are made. Version -1 denotes a missing registration.
func ReviewSchema(ctx context.Context, pool *sql.DB, projectID, table string) (MigrationResult, error) {
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return MigrationResult{}, err
	}
	defer tx.Rollback()
	if _, err := inspectCatalog(ctx, tx, ns, table); err != nil {
		return MigrationResult{}, err
	}
	actual, err := SchemaFingerprint(ctx, tx, ns, table)
	if err != nil {
		return MigrationResult{}, err
	}
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	var version int64
	var registered string
	err = tx.QueryRowContext(ctx, "SELECT version,fingerprint FROM "+registry+" WHERE table_name=$1", table).Scan(&version, &registered)
	if errors.Is(err, sql.ErrNoRows) {
		version = -1
	} else if err != nil {
		return MigrationResult{}, err
	}
	return MigrationResult{Table: table, Version: version, Fingerprint: actual, RegisteredFingerprint: registered, Drifted: version >= 0 && registered != actual}, nil
}

// RegisterExistingSchema permits initial enrollment only, after the operator
// independently reviews the actual catalog. It never replaces a registration
// or silently accepts changed definitions.
func RegisterExistingSchema(ctx context.Context, pool *sql.DB, projectID, table, expected string) error {
	if !validFingerprint(expected) {
		return ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, pool, projectID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := registerFingerprint(ctx, tx, ns, table, expected); err != nil {
		return err
	}
	return tx.Commit()
}

// ApplyMigration records the definition and before/after fingerprints in the
// same transaction as guided DDL. Modes are preview (no DDL), dry-run (DDL
// rolled back), and apply. A repeated ID may only replay an identical request.
func ApplyMigration(ctx context.Context, pool *sql.DB, projectID string, definition MigrationDefinition, mode string) (MigrationResult, error) {
	if mode != "preview" && mode != "dry-run" && mode != "apply" {
		return MigrationResult{}, ErrQuery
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
	policy, err := storedReadExposure(ctx, tx, ns, table)
	if err != nil {
		return MigrationResult{}, err
	}
	encoded, err := json.Marshal(definition)
	if err != nil || len(encoded) > 128*1024 {
		return MigrationResult{}, ErrQuery
	}
	sum := sha256.Sum256(encoded)
	digest := hex.EncodeToString(sum[:])
	history, _ := qualifiedRelation(ns, "_brain_schema_history")
	registry, _ := qualifiedRelation(ns, "_brain_schema_registry")
	var savedDigest, savedTable, savedAfter string
	var savedVersion int64
	err = tx.QueryRowContext(ctx, "SELECT digest,table_name,version,after_fingerprint FROM "+history+" WHERE migration_id=$1", definition.ID).Scan(&savedDigest, &savedTable, &savedVersion, &savedAfter)
	if err == nil {
		if savedDigest != digest || savedTable != definition.Table || savedVersion != definition.Version {
			return MigrationResult{}, ErrMigrationConflict
		}
		return MigrationResult{Table: savedTable, Version: savedVersion, Fingerprint: savedAfter, Replayed: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MigrationResult{}, err
	}
	if definition.Version != version+1 || definition.ExpectedFingerprint != before {
		return MigrationResult{}, ErrMigrationConflict
	}
	if definition.ReadExposure != nil {
		if err := checkExposurePolicyNames(ctx, tx, ns, table.Name); err != nil {
			return MigrationResult{}, err
		}
		policy = *definition.ReadExposure
	}
	plan, err := BuildMigrationPlan(ns, table, definition)
	if err != nil {
		return MigrationResult{}, err
	}
	if err := validateMigrationForeignKeys(ctx, tx, ns, table, definition); err != nil {
		return MigrationResult{}, err
	}
	result := MigrationResult{Table: table.Name, Version: definition.Version, Fingerprint: before, Statements: plan}
	if mode == "preview" {
		return result, nil
	}
	// Upgrade the ACCESS SHARE lock held by Inspect before any DDL. All
	// platform transactions also take the shared project advisory lock.
	target, _ := qualifiedRelation(ns, table.Name)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return MigrationResult{}, err
	}
	if err := verifyFingerprint(ctx, tx, ns, table.Name); err != nil {
		return MigrationResult{}, err
	}
	for _, statement := range plan {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return MigrationResult{}, err
		}
	}
	updatedTable, err := inspectCatalog(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	if err := validateReadExposure(updatedTable, policy); err != nil {
		return MigrationResult{}, err
	}
	if err := verifyReadExposurePolicy(ctx, tx, ns, updatedTable, policy); err != nil {
		return MigrationResult{}, err
	}
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return MigrationResult{}, err
	}
	after, err := SchemaFingerprint(ctx, tx, ns, table.Name)
	if err != nil {
		return MigrationResult{}, err
	}
	result.Fingerprint = after
	if _, err := tx.ExecContext(ctx, "INSERT INTO "+history+" (table_name,version,migration_id,digest,before_fingerprint,after_fingerprint,definition) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)", table.Name, definition.Version, definition.ID, digest, before, after, string(encoded)); err != nil {
		return MigrationResult{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE "+registry+" SET version=$2,fingerprint=$3,read_exposure=$4::jsonb WHERE table_name=$1", table.Name, definition.Version, after, string(policyJSON)); err != nil {
		return MigrationResult{}, err
	}
	if mode == "dry-run" {
		result.DryRun = true
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, err
	}
	return result, nil
}

func validateMigrationForeignKeys(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, definition MigrationDefinition) error {
	sourceCols := make(map[string]Column, len(table.Columns))
	for _, col := range table.Columns {
		sourceCols[col.Name] = col
	}
	var localUniques [][]string
	var keys []ForeignKeyDefinition
	for _, step := range definition.Steps {
		switch step.Kind {
		case "add_column":
			if step.Column != nil {
				sourceCols[step.Column.Name] = Column{Name: step.Column.Name, Type: step.Column.Type, Nullable: step.Column.Nullable, HasDefault: step.Column.Default != nil}
			}
		case "rename_column":
			meta := sourceCols[step.Name]
			delete(sourceCols, step.Name)
			meta.Name = step.NewName
			sourceCols[step.NewName] = meta
		case "set_default":
			meta := sourceCols[step.Name]
			meta.HasDefault = true
			sourceCols[step.Name] = meta
		case "drop_default":
			meta := sourceCols[step.Name]
			meta.HasDefault = false
			sourceCols[step.Name] = meta
		case "set_not_null":
			meta := sourceCols[step.Name]
			meta.Nullable = false
			sourceCols[step.Name] = meta
		case "drop_not_null":
			meta := sourceCols[step.Name]
			meta.Nullable = true
			sourceCols[step.Name] = meta
		case "add_unique":
			if step.Unique != nil {
				localUniques = append(localUniques, step.Unique.Columns)
			}
		case "add_index":
			if step.Index != nil && step.Index.Unique {
				localUniques = append(localUniques, step.Index.Columns)
			}
		case "add_foreign_key":
			if step.ForeignKey != nil {
				keys = append(keys, *step.ForeignKey)
			}
		}
	}
	return ValidateForeignKeyDependencies(ctx, tx, ns, table.Name, sourceCols, localUniques, keys)
}
