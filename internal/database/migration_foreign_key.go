package database

import (
	"context"
	"database/sql"
	"strings"
)

func migrationExposurePrivate(policy ReadExposure) bool {
	return policy.Mode == "private" && !policy.ServerReads && len(policy.ServerWrites) == 0 && policy.Writes == nil
}

// validateForeignKeyMigration reviews the referenced relation under the
// same project-wide DDL lock. Both endpoints must have suspended exposure;
// owner/server writes cannot become hidden-row constraint oracles.
func validateForeignKeyMigration(ctx context.Context, tx *sql.Tx, ns Namespace, source Table, sourcePolicy ReadExposure, sourceFingerprint string, definition MigrationDefinition, lockTarget bool) error {
	if len(definition.Steps) != 1 || definition.Steps[0].Kind != "add_foreign_key" {
		return nil
	}
	step := definition.Steps[0]
	key := step.ForeignKey
	if key == nil || !migrationExposurePrivate(sourcePolicy) {
		return ErrQuery
	}
	target, fingerprint := source, sourceFingerprint
	if key.ReferenceTable != source.Name {
		if lockTarget {
			relation, err := qualifiedRelation(ns, key.ReferenceTable)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+relation+" IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		var err error
		target, err = Inspect(ctx, tx, ns, key.ReferenceTable)
		if err != nil {
			return err
		}
		_, fingerprint, err = registeredFingerprint(ctx, tx, ns, target.Name)
		if err != nil {
			return err
		}
		policy, err := storedReadExposure(ctx, tx, ns, target)
		if err != nil {
			return err
		}
		if !migrationExposurePrivate(policy) {
			return ErrQuery
		}
	}
	if fingerprint != step.ReferenceFingerprint {
		return ErrMigrationConflict
	}
	// The catalog must describe compatible managed columns. PostgreSQL
	// independently validates the target unique key and every existing row.
	for index, name := range key.Columns {
		left, right := source.Column(name), target.Column(key.ReferenceColumns[index])
		if left.Name == "" || right.Name == "" || left.Type != right.Type {
			return ErrQuery
		}
	}
	return nil
}

// verifyForeignKeyRows explicitly checks the existing rows while both
// relations are locked against writes. The migration connection must be
// able to assume the scoped runtime role; the owner itself is subject to
// FORCE ROW LEVEL SECURITY and cannot be used to count application rows.
func verifyForeignKeyRows(ctx context.Context, tx *sql.Tx, ns Namespace, definition MigrationDefinition) error {
	if len(definition.Steps) != 1 || definition.Steps[0].Kind != "add_foreign_key" {
		return nil
	}
	key := definition.Steps[0].ForeignKey
	source, err := qualifiedRelation(ns, definition.Table)
	if err != nil {
		return err
	}
	target, err := qualifiedRelation(ns, key.ReferenceTable)
	if err != nil {
		return err
	}
	runtime, _ := QuoteIdentifier(ns.Runtime)
	owner, _ := QuoteIdentifier(ns.Owner)
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+runtime); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id','operator:schema-migration',true)"); err != nil {
		return err
	}
	var present, match []string
	for i, column := range key.Columns {
		left, err := QuoteIdentifier(column)
		if err != nil {
			return err
		}
		right, err := QuoteIdentifier(key.ReferenceColumns[i])
		if err != nil {
			return err
		}
		present = append(present, "s."+left+" IS NOT NULL")
		match = append(match, "t."+right+" = s."+left)
	}
	var orphan bool
	query := "SELECT EXISTS (SELECT 1 FROM " + source + " AS s WHERE " + strings.Join(present, " AND ") + " AND NOT EXISTS (SELECT 1 FROM " + target + " AS t WHERE " + strings.Join(match, " AND ") + "))"
	if err := tx.QueryRowContext(ctx, query).Scan(&orphan); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id','',true)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+owner); err != nil {
		return err
	}
	if orphan {
		return ErrConflict
	}
	return nil
}
