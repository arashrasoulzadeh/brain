package database

import (
	"context"
	"database/sql"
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
