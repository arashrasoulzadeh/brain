package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"brain/internal/project"
)

const maxLegacyBatchBytes = 1024 * 1024

func walkLegacyBatches(reader *legacySourceReader, visit func([]legacyRow) error) error {
	batch := make([]legacyRow, 0, MaxBulkRows)
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := visit(batch); err != nil {
			return err
		}
		batch = make([]legacyRow, 0, MaxBulkRows)
		size = 0
		return nil
	}
	err := WalkLegacyRows(reader, func(index int, raw json.RawMessage) error {
		if len(batch) == MaxBulkRows || size+len(raw) > maxLegacyBatchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		batch = append(batch, legacyRow{index: index, raw: raw})
		size += len(raw)
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}

// Verify each mapped field, exact original payload and digest with a bounded
// VALUES join. Missing source fields may use native defaults; supplied fields
// must compare equal using PostgreSQL's native type semantics.
func verifyLegacyRows(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, mapping ImportMapping, rows []BulkRow) error {
	if len(rows) == 0 || len(rows) > MaxBulkRows {
		return ErrQuery
	}
	target, err := qualifiedRelation(ns, table.Name)
	if err != nil {
		return err
	}
	statement := Statement{}
	aliases := []string{`"id"`, `"idx"`, `"payload"`, `"sha"`}
	conditions := []string{`target."legacy_index"=input."idx"`, `target."legacy_payload"=input."payload"`, `target."legacy_sha256"=input."sha"`, `target."_brain_version"=1`}
	for i, field := range mapping.Fields {
		column, err := QuoteIdentifier(field.Target)
		if err != nil {
			return err
		}
		has, value := fmt.Sprintf(`"h_%d"`, i), fmt.Sprintf(`"v_%d"`, i)
		aliases = append(aliases, has, value)
		conditions = append(conditions, "(NOT input."+has+" OR target."+column+" IS NOT DISTINCT FROM input."+value+")")
	}
	tuples := make([]string, 0, len(rows))
	for _, row := range rows {
		parameters := []string{statement.bind(row.ID) + "::UUID", statement.bind(row.Fields["legacy_index"]) + "::BIGINT",
			statement.bind(row.Fields["legacy_payload"]) + "::TEXT", statement.bind(row.Fields["legacy_sha256"]) + "::TEXT"}
		for _, field := range mapping.Fields {
			value, present := row.Fields[field.Target]
			typ := columnTypes[table.Column(field.Target).Type]
			if typ == "" {
				return ErrSchemaDrift
			}
			parameters = append(parameters, statement.bind(present)+"::BOOLEAN", statement.bind(value)+"::"+typ)
		}
		tuples = append(tuples, "("+strings.Join(parameters, ",")+")")
	}
	statement.SQL = "SELECT pg_catalog.count(*) FROM " + target + " AS target JOIN (VALUES " + strings.Join(tuples, ",") +
		") AS input(" + strings.Join(aliases, ",") + `) ON target."id"=input."id" WHERE ` + strings.Join(conditions, " AND ")
	var count int
	if err := tx.QueryRowContext(ctx, statement.SQL, statement.Args...).Scan(&count); err != nil {
		return err
	}
	if count != len(rows) {
		return ErrSnapshotConflict
	}
	return nil
}

func lockImportTable(ctx context.Context, tx *sql.Tx, ns Namespace, target string, mapping ImportMapping) (Table, string, error) {
	table, err := Inspect(ctx, tx, ns, target)
	if err != nil {
		return Table{}, "", err
	}
	if err := validateImportTarget(table, mapping); err != nil {
		return Table{}, "", err
	}
	relation, _ := qualifiedRelation(ns, target)
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+relation+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return Table{}, "", err
	}
	if err := verifyFingerprint(ctx, tx, ns, target); err != nil {
		return Table{}, "", err
	}
	_, fingerprint, err := registeredFingerprint(ctx, tx, ns, target)
	return table, fingerprint, err
}

// ImportLegacyResumable copies an offline, frozen SQLite table in bounded
// transactions. Progress commits with each batch; cancellation or failure
// leaves the target suspended until a full verification succeeds.
func ImportLegacyResumable(ctx context.Context, source *sql.DB, store *Store, projectID, sourceName, targetName string, mapping ImportMapping, onProgress func(ImportProgress) error) (ImportProgress, error) {
	if source == nil || store == nil || !validLegacyName(sourceName) {
		return ImportProgress{}, ErrQuery
	}
	mappingDigest, err := validateImportMapping(mapping)
	if err != nil {
		return ImportProgress{}, err
	}
	if _, err := schemaObjectName(targetName); err != nil {
		return ImportProgress{}, err
	}
	sourceTx, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ImportProgress{}, err
	}
	defer sourceTx.Rollback()
	reader, err := openLegacyReader(ctx, sourceTx, projectID, sourceName)
	if err != nil {
		return ImportProgress{}, err
	}
	digest, err := digestLegacySource(reader)
	if err != nil {
		return ImportProgress{}, err
	}
	expected := ImportProgress{Source: sourceName, Target: targetName, SourceDigest: digest, MappingDigest: mappingDigest, SourceBytes: reader.size}
	importCtx := project.WithCaller(ctx, projectID, LegacyImportPrincipal)
	guard := func() error { return ctx.Err() }
	var progress ImportProgress
	err = store.WithinProject(importCtx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		_, fingerprint, err := lockImportTable(ctx, tx, ns, targetName, mapping)
		if err != nil {
			return err
		}
		expected.Fingerprint = fingerprint
		progress, err = beginImportProgress(ctx, tx, ns, expected)
		return err
	}, guard)
	if err != nil {
		return ImportProgress{}, err
	}
	// Re-verify previously committed ranges on resume, then write new ranges
	// with the progress update in the same PostgreSQL transaction.
	process := func(batch []legacyRow, verifyOnly bool) error {
		var next ImportProgress
		err := store.WithinProject(importCtx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
			table, fingerprint, err := lockImportTable(ctx, tx, ns, targetName, mapping)
			if err != nil {
				return err
			}
			current, err := readImportProgress(ctx, tx, ns, targetName)
			if err != nil || !sameImport(current, expected) || fingerprint != expected.Fingerprint || current.NextIndex != progress.NextIndex || current.Verified != progress.Verified {
				return ErrSnapshotConflict
			}
			start, end := batch[0].index, batch[len(batch)-1].index+1
			if start > current.NextIndex || (verifyOnly && end > current.NextIndex) || (current.Verified && end > current.NextIndex) {
				return ErrSnapshotConflict
			}
			rows, err := prepareLegacyRows(projectID, sourceName, table, mapping, batch)
			if err != nil {
				return err
			}
			existing := current.NextIndex - start
			if existing > len(rows) {
				existing = len(rows)
			}
			if existing > 0 {
				if err := verifyLegacyRows(ctx, tx, ns, table, mapping, rows[:existing]); err != nil {
					return err
				}
			}
			next = current
			if existing == len(rows) {
				return nil
			}
			statement, err := BuildBulkInsert(ns, table.Relation(), rows[existing:])
			if err != nil {
				return err
			}
			inserted, err := ExecuteRows(ctx, tx, statement, len(rows)-existing)
			if err != nil {
				return err
			}
			if len(inserted) != len(rows)-existing {
				return ErrSnapshotConflict
			}
			if err := verifyLegacyRows(ctx, tx, ns, table, mapping, rows[existing:]); err != nil {
				return err
			}
			if err := updateImportProgress(ctx, tx, ns, current, end, false); err != nil {
				return err
			}
			next.NextIndex = end
			return nil
		}, guard)
		if err != nil {
			return err
		}
		progress = next
		if !verifyOnly && onProgress != nil {
			return onProgress(progress)
		}
		return nil
	}
	reader.offset = 0
	total := 0
	if err := walkLegacyBatches(reader, func(batch []legacyRow) error {
		total = batch[len(batch)-1].index + 1
		return process(batch, false)
	}); err != nil {
		return progress, err
	}
	if total != progress.NextIndex {
		return progress, ErrSnapshotConflict
	}
	reader.offset = 0
	if err := walkLegacyBatches(reader, func(batch []legacyRow) error { return process(batch, true) }); err != nil {
		return progress, err
	}
	// Close the frozen read snapshot and check the latest source bytes. The
	// caller must still keep all legacy writers stopped across both engines.
	if err := sourceTx.Rollback(); err != nil {
		return progress, err
	}
	// Hash the latest SQLite snapshot outside the short PostgreSQL
	// transaction deadline. Keep that read snapshot open through completion;
	// operational maintenance must prevent concurrent source writers.
	check, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return progress, err
	}
	defer check.Rollback()
	latest, err := openLegacyReader(ctx, check, projectID, sourceName)
	if err != nil {
		return progress, err
	}
	actual, err := digestLegacySource(latest)
	if err != nil || actual != digest || latest.size != expected.SourceBytes {
		return progress, ErrSnapshotConflict
	}
	err = store.WithinProject(importCtx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		_, fingerprint, err := lockImportTable(ctx, tx, ns, targetName, mapping)
		if err != nil {
			return err
		}
		current, err := readImportProgress(ctx, tx, ns, targetName)
		if err != nil || !sameImport(current, expected) || fingerprint != expected.Fingerprint || current.NextIndex != total || current.Verified != progress.Verified {
			return ErrSnapshotConflict
		}
		target, _ := qualifiedRelation(ns, targetName)
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.count(*) FROM "+target).Scan(&count); err != nil || count != total {
			return ErrSnapshotConflict
		}
		if !current.Verified {
			return updateImportProgress(ctx, tx, ns, current, total, true)
		}
		return nil
	}, guard)
	if err != nil {
		return progress, err
	}
	progress.Verified = true
	return progress, nil
}
