package database

import (
	"context"
	"database/sql"
	"errors"
)

// Provision creates an isolated project namespace using an explicit migration
// connection. Never call it with credentials from a plugin or public payload.
// The host runtime login must already exist and must be restricted.
func Provision(ctx context.Context, migration *sql.DB, projectID, login string) error {
	if migration == nil {
		return ErrUnavailable
	}
	names, err := Names(projectID)
	if err != nil {
		return err
	}
	loginSQL, err := QuoteIdentifier(login)
	if err != nil || login == names.Runtime || login == names.Owner || login == names.Writer {
		return ErrUnsafeRole
	}
	tx, err := migration.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))`, names.Schema); err != nil {
		return err
	}
	var safe bool
	if err := validateRuntimeLogin(ctx, tx, login); err != nil {
		return err
	}
	for _, role := range []string{names.Owner, names.Runtime, names.Writer} {
		quoted, err := QuoteIdentifier(role)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT NOT (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication OR rolinherit)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members WHERE member=pg_roles.oid)
FROM pg_catalog.pg_roles WHERE rolname=$1`, role).Scan(&safe)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, "CREATE ROLE "+quoted+" NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS"); err != nil {
				return err
			}
		} else if err != nil || !safe {
			return ErrUnsafeRole
		}
	}
	schema, _ := QuoteIdentifier(names.Schema)
	owner, _ := QuoteIdentifier(names.Owner)
	runtime, _ := QuoteIdentifier(names.Runtime)
	writer, _ := QuoteIdentifier(names.Writer)
	if _, err := tx.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+schema+" AUTHORIZATION "+owner); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT pg_catalog.pg_get_userbyid(nspowner)=$2 FROM pg_catalog.pg_namespace WHERE nspname=$1`, names.Schema, names.Owner).Scan(&safe); err != nil || !safe {
		return ErrUnsafeRole
	}
	for _, statement := range []string{
		"REVOKE ALL ON SCHEMA " + schema + " FROM PUBLIC",
		"GRANT USAGE ON SCHEMA " + schema + " TO " + runtime + ", " + writer,
		"GRANT " + runtime + " TO " + loginSQL + " WITH INHERIT FALSE, SET TRUE, ADMIN FALSE",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := validateRuntimeLogin(ctx, tx, login); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (
SELECT 1 FROM pg_catalog.pg_auth_members m
JOIN pg_catalog.pg_roles api ON api.oid=m.roleid
JOIN pg_catalog.pg_roles member ON member.oid=m.member
WHERE api.rolname=$1 AND member.rolname<>$2)`, names.Runtime, login).Scan(&safe); err != nil || !safe {
		return ErrUnsafeRole
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+owner); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path = pg_catalog"); err != nil {
		return err
	}
	plan, err := journalPlan(names)
	if err != nil {
		return err
	}
	registryPlan, err := schemaRegistryPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, registryPlan...)
	deliveryPlan, err := outboxDeliveryPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, deliveryPlan...)
	observationPlan, err := observationQueuePlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, observationPlan...)
	policyPlan, err := projectPolicyPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, policyPlan...)
	policyAudit, err := projectPolicyAuditPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, policyAudit...)
	models, err := declaredModelPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, models...)
	modelSeed, err := declaredModelSeedPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, modelSeed...)
	sessionPlan, err := projectSessionPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, sessionPlan...)
	sessionAudit, err := projectSessionAuditPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, sessionAudit...)
	scopedPlan, err := scopedCaptureProvisionPlan(names, projectID)
	if err != nil {
		return err
	}
	plan = append(plan, scopedPlan...)
	importPlan, err := importCheckpointPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, importPlan...)
	credentialPlan, err := serverCredentialPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, credentialPlan...)
	credentialTransitions, err := serverCredentialTransitionPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, credentialTransitions...)
	credentialAudit, err := serverCredentialAuditPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, credentialAudit...)
	receiptMaintenance, err := serverCredentialReceiptMaintenancePlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, receiptMaintenance...)
	watchesPlan, err := watchStorePlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, watchesPlan...)
	triggersPlan, err := functionTriggerPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, triggersPlan...)
	workflowsPlan, err := workflowPlan(names)
	if err != nil {
		return err
	}
	plan = append(plan, workflowsPlan...)
	for _, statement := range plan {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyTableDefinition runs only under the project schema owner and applies
// the complete guided table definition atomically. No arbitrary SQL input.
func ApplyTableDefinition(ctx context.Context, migration *sql.DB, projectID string, definition TableDefinition) error {
	if migration == nil {
		return ErrUnavailable
	}
	names, err := Names(projectID)
	if err != nil {
		return err
	}
	plan, err := CreateTablePlan(names, definition)
	if err != nil {
		return err
	}
	tx, err := migration.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner, _ := QuoteIdentifier(names.Owner)
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+owner); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path = pg_catalog"); err != nil {
		return err
	}
	// Serialize guided DDL and validate all external references under the
	// project owner. PostgreSQL also enforces key uniqueness and type compatibility.
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))`, names.Schema); err != nil {
		return err
	}
	sourceCols := map[string]Column{"id": {Name: "id", Type: "uuid", Nullable: false, HasDefault: true}}
	for _, col := range definition.Columns {
		sourceCols[col.Name] = Column{Name: col.Name, Type: col.Type, Nullable: col.Nullable, HasDefault: col.Default != nil}
	}
	localUniques := [][]string{{"id"}}
	for _, uq := range definition.UniqueConstraints {
		localUniques = append(localUniques, uq.Columns)
	}
	for _, idx := range definition.Indexes {
		if idx.Unique {
			localUniques = append(localUniques, idx.Columns)
		}
	}
	if err := ValidateForeignKeyDependencies(ctx, tx, names, definition.Name, sourceCols, localUniques, definition.ForeignKeys); err != nil {
		return err
	}
	for _, statement := range plan {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := registerFingerprint(ctx, tx, names, definition.Name, ""); err != nil {
		return err
	}
	return tx.Commit()
}
