package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"brain/internal/project"

	"github.com/lib/pq"
)

// ServerCredentialSummary is the non-secret inventory metadata returned to operators.
// Raw tokens and token digests are never returned after issuance/rotation.
type ServerCredentialSummary struct {
	ID         string                  `json:"id"`
	Generation int64                   `json:"generation"`
	Scope      []ServerCredentialGrant `json:"scope"`
	ExpiresAt  time.Time               `json:"expires_at"`
	Revoked    bool                    `json:"revoked"`
	Active     bool                    `json:"active"`
}

// ListServerCredentials enumerates host-owned PostgreSQL server credentials
// without exposing secrets or digests.
func (s *Store) ListServerCredentials(ctx context.Context, after string, limit int, guard func() error) ([]ServerCredentialSummary, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []ServerCredentialSummary
	err := s.withServerCredentials(ctx, true, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		// The credential read is repeated after the commit guard; replace
		// the earlier snapshot rather than appending duplicate entries.
		out = out[:0]
		rows, err := tx.QueryContext(ctx,
			"SELECT id, generation, scope, expires_at, revoked FROM "+table+" WHERE id > $1 ORDER BY id LIMIT $2",
			after, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		now := time.Now().UTC()
		for rows.Next() {
			var item ServerCredentialSummary
			var scopeJSON []byte
			if err := rows.Scan(&item.ID, &item.Generation, &scopeJSON, &item.ExpiresAt, &item.Revoked); err != nil {
				return err
			}
			item.Scope = decodeStoredServerCredentialScope(scopeJSON)
			item.Active = !item.Revoked && item.ExpiresAt.After(now)
			out = append(out, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ServerCredentialSummary{}
	}
	return out, nil
}

// DatabaseWatchSummary describes one active or recently expired database watch
// subscription without revealing raw watch tickets or user session tokens.
type DatabaseWatchSummary struct {
	TicketDigest  string    `json:"ticket_digest"`
	PluginVersion string    `json:"plugin_version"`
	TableName     string    `json:"table_name"`
	Principal     string    `json:"principal"`
	Mode          string    `json:"mode"`
	SchemaRev     int64     `json:"schema_revision"`
	Generation    string    `json:"generation"`
	ExpiresAt     time.Time `json:"expires_at"`
	Active        bool      `json:"active"`
}

// DatabaseWatchHealthSnapshot summarizes active/expired watch counts and age.
type DatabaseWatchHealthSnapshot struct {
	ActiveCount     int   `json:"active_count"`
	ExpiredCount    int   `json:"expired_count"`
	PublicCount     int   `json:"public_count"`
	OwnerCount      int   `json:"owner_count"`
	AuthCount       int   `json:"authenticated_count"`
	OldestExpirySec int64 `json:"soonest_expiry_seconds"`
}

// ListDatabaseWatches lists durable database watch subscriptions in the project.
func (s *Store) ListDatabaseWatches(ctx context.Context, tableFilter string, limit int, guard func() error) ([]DatabaseWatchSummary, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []DatabaseWatchSummary
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		var rows *sql.Rows
		if strings.TrimSpace(tableFilter) != "" {
			rows, err = tx.QueryContext(ctx,
				"SELECT ticket_digest, plugin_version, table_name, principal, mode, schema_revision, generation, expires_at FROM "+rel+" WHERE table_name=$1 ORDER BY expires_at DESC LIMIT $2",
				strings.TrimSpace(tableFilter), limit)
		} else {
			rows, err = tx.QueryContext(ctx,
				"SELECT ticket_digest, plugin_version, table_name, principal, mode, schema_revision, generation, expires_at FROM "+rel+" ORDER BY expires_at DESC LIMIT $1",
				limit)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		now := time.Now().UTC()
		for rows.Next() {
			var w DatabaseWatchSummary
			if err := rows.Scan(&w.TicketDigest, &w.PluginVersion, &w.TableName, &w.Principal, &w.Mode, &w.SchemaRev, &w.Generation, &w.ExpiresAt); err != nil {
				return err
			}
			w.Active = w.ExpiresAt.After(now)
			out = append(out, w)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []DatabaseWatchSummary{}
	}
	return out, nil
}

// DatabaseWatchHealth returns aggregate health metrics for project database watches.
func (s *Store) DatabaseWatchHealth(ctx context.Context, guard func() error) (DatabaseWatchHealthSnapshot, error) {
	var snap DatabaseWatchHealthSnapshot
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		var soonest sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT
			COALESCE(SUM(CASE WHEN expires_at > pg_catalog.clock_timestamp() THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at <= pg_catalog.clock_timestamp() THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at > pg_catalog.clock_timestamp() AND mode='public' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at > pg_catalog.clock_timestamp() AND mode='owner' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN expires_at > pg_catalog.clock_timestamp() AND mode='authenticated' THEN 1 ELSE 0 END), 0),
			MIN(CASE WHEN expires_at > pg_catalog.clock_timestamp() THEN expires_at ELSE NULL END)
			FROM `+rel).Scan(&snap.ActiveCount, &snap.ExpiredCount, &snap.PublicCount, &snap.OwnerCount, &snap.AuthCount, &soonest)
		if err != nil {
			return err
		}
		if soonest.Valid {
			diff := int64(time.Until(soonest.Time).Seconds())
			if diff < 0 {
				diff = 0
			}
			snap.OldestExpirySec = diff
		}
		return nil
	}, guard)
	if err != nil {
		return DatabaseWatchHealthSnapshot{}, err
	}
	return snap, nil
}

// RevokeDatabaseWatchByDigest immediately revokes a durable watch subscription.
func (s *Store) RevokeDatabaseWatchByDigest(ctx context.Context, ticketDigest string, guard func() error) (bool, error) {
	if !validCredentialHex(ticketDigest, sha256.Size) {
		return false, ErrQuery
	}
	var removed bool
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM "+rel+" WHERE ticket_digest=$1", ticketDigest)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = n > 0
		return nil
	}, guard)
	if err != nil {
		return false, err
	}
	return removed, nil
}

// ListFunctionSchedules returns configured UTC cron schedules for the project.
func (s *Store) ListFunctionSchedules(ctx context.Context, limit int, guard func() error) ([]FunctionSchedule, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []FunctionSchedule
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_function_schedules")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT schedule_id, function_name, published_version, cron_expr, enabled, next_run_at, last_run_at FROM "+rel+" ORDER BY schedule_id LIMIT $1",
			limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item FunctionSchedule
			var lastRun sql.NullTime
			if err := rows.Scan(&item.ScheduleID, &item.FunctionName, &item.PublishedVersion, &item.CronExpr, &item.Enabled, &item.NextRunAt, &lastRun); err != nil {
				return err
			}
			if lastRun.Valid {
				item.LastRunAt = lastRun.Time
			}
			out = append(out, item)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []FunctionSchedule{}
	}
	return out, nil
}

func validTriggerIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// DeleteFunctionSchedule removes a scheduled function trigger by ID.
func (s *Store) DeleteFunctionSchedule(ctx context.Context, scheduleID string, guard func() error) (bool, error) {
	if !validTriggerIdentifier(scheduleID) {
		return false, ErrQuery
	}
	var removed bool
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_function_schedules")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM "+rel+" WHERE schedule_id=$1", scheduleID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = n > 0
		return nil
	}, guard)
	if err != nil {
		return false, err
	}
	return removed, nil
}

// ListRecordTriggers returns configured record-change triggers for the project.
func (s *Store) ListRecordTriggers(ctx context.Context, limit int, guard func() error) ([]RecordChangeTrigger, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []RecordChangeTrigger
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_record_triggers")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT trigger_id, table_name, operations, filter_json, function_name, published_version, enabled, max_fanout FROM "+rel+" ORDER BY trigger_id LIMIT $1",
			limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item RecordChangeTrigger
			var ops pq.StringArray
			var filterBytes []byte
			if err := rows.Scan(&item.TriggerID, &item.TableName, &ops, &filterBytes, &item.FunctionName, &item.PublishedVersion, &item.Enabled, &item.MaxFanout); err != nil {
				return err
			}
			item.Operations = []string(ops)
			if len(filterBytes) > 0 {
				_ = json.Unmarshal(filterBytes, &item.Filter)
			}
			out = append(out, item)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []RecordChangeTrigger{}
	}
	return out, nil
}

// DeleteRecordTrigger removes a record-change trigger by ID.
func (s *Store) DeleteRecordTrigger(ctx context.Context, triggerID string, guard func() error) (bool, error) {
	if !validTriggerIdentifier(triggerID) {
		return false, ErrQuery
	}
	var removed bool
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_record_triggers")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM "+rel+" WHERE trigger_id=$1", triggerID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = n > 0
		return nil
	}, guard)
	if err != nil {
		return false, err
	}
	return removed, nil
}

// ListWorkflowRuns returns recent durable workflow runs in the project.
func (s *Store) ListWorkflowRuns(ctx context.Context, workflowName string, limit int, guard func() error) ([]WorkflowRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []WorkflowRun
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		var rows *sql.Rows
		if strings.TrimSpace(workflowName) != "" {
			rows, err = tx.QueryContext(ctx,
				"SELECT run_id, workflow_name, workflow_version, requester, idempotency_key, state, current_step, input_json, output_json, COALESCE(error_code,'') FROM "+rel+" WHERE workflow_name=$1 ORDER BY updated_at DESC LIMIT $2",
				strings.TrimSpace(workflowName), limit)
		} else {
			rows, err = tx.QueryContext(ctx,
				"SELECT run_id, workflow_name, workflow_version, requester, idempotency_key, state, current_step, input_json, output_json, COALESCE(error_code,'') FROM "+rel+" ORDER BY updated_at DESC LIMIT $1",
				limit)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var run WorkflowRun
			var inBytes, outBytes []byte
			if err := rows.Scan(&run.RunID, &run.WorkflowName, &run.WorkflowVersion, &run.Requester, &run.IdempotencyKey, &run.State, &run.CurrentStep, &inBytes, &outBytes, &run.ErrorCode); err != nil {
				return err
			}
			run.Input = inBytes
			if len(outBytes) > 0 {
				run.Output = outBytes
			}
			out = append(out, run)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []WorkflowRun{}
	}
	return out, nil
}

// ListWorkflowApprovals lists pending (or all recent) workflow approvals.
func (s *Store) ListWorkflowApprovals(ctx context.Context, pendingOnly bool, limit int, guard func() error) ([]WorkflowApproval, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []WorkflowApproval
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_workflow_approvals")
		if err != nil {
			return err
		}
		q := "SELECT approval_id, run_id, step_index, requester, COALESCE(approver,''), decision, COALESCE(reason,''), decided_at FROM " + rel
		if pendingOnly {
			q += " WHERE decision='pending'"
		}
		q += " ORDER BY approval_id DESC LIMIT $1"
		rows, err := tx.QueryContext(ctx, q, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item WorkflowApproval
			var decidedAt sql.NullTime
			if err := rows.Scan(&item.ApprovalID, &item.RunID, &item.StepIndex, &item.Requester, &item.Approver, &item.Decision, &item.Reason, &decidedAt); err != nil {
				return err
			}
			if decidedAt.Valid {
				item.DecidedAt = decidedAt.Time
			}
			out = append(out, item)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []WorkflowApproval{}
	}
	return out, nil
}

// ListImportCheckpoints returns resumable SQLite-to-PostgreSQL import progress rows.
func (s *Store) ListImportCheckpoints(ctx context.Context, limit int, guard func() error) ([]ImportProgress, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []ImportProgress
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		rel, err := qualifiedRelation(ns, "_brain_import_progress")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT source_name, target_name, source_digest, mapping_digest, source_bytes, schema_fingerprint, next_index, verified FROM "+rel+" ORDER BY updated_at DESC LIMIT $1",
			limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item ImportProgress
			if err := rows.Scan(&item.Source, &item.Target, &item.SourceDigest, &item.MappingDigest, &item.SourceBytes, &item.Fingerprint, &item.NextIndex, &item.Verified); err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ImportProgress{}
	}
	return out, nil
}

// DatabaseHealthSnapshot provides live PostgreSQL pool, table, watch, job,
// approval, and import health metrics for the project admin console.
type DatabaseHealthSnapshot struct {
	Connected         bool   `json:"connected"`
	TableCount        int    `json:"table_count"`
	ActiveWatches     int    `json:"active_watches"`
	PendingJobs       int    `json:"pending_jobs"`
	DeadLetterJobs    int    `json:"dead_letter_jobs"`
	PendingApprovals  int    `json:"pending_approvals"`
	ActiveImports     int    `json:"incomplete_imports"`
	VerifiedImports   int    `json:"verified_imports"`
	PoolOpenConns     int    `json:"pool_open_conns"`
	PoolInUse         int    `json:"pool_in_use"`
	PoolIdle          int    `json:"pool_idle"`
	PoolWaitCount     int64  `json:"pool_wait_count"`
	PoolWaitDurationM int64  `json:"pool_wait_duration_ms"`
	CheckedAt         string `json:"checked_at"`
}

// DatabaseHealth collects read-only project health metrics under the respective
// host principals. Every constituent transaction must pass the commit guard.
func (s *Store) DatabaseHealth(ctx context.Context, guard func() error) (DatabaseHealthSnapshot, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != WatchStorePrincipal || guard == nil {
		return DatabaseHealthSnapshot{}, ErrScopeRequired
	}
	if s == nil || s.pool == nil {
		return DatabaseHealthSnapshot{}, ErrUnavailable
	}
	stats := s.pool.Stats()
	snap := DatabaseHealthSnapshot{
		PoolOpenConns:     stats.OpenConnections,
		PoolInUse:         stats.InUse,
		PoolIdle:          stats.Idle,
		PoolWaitCount:     stats.WaitCount,
		PoolWaitDurationM: stats.WaitDuration.Milliseconds(),
		CheckedAt:         time.Now().UTC().Format(time.RFC3339),
	}
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		const pageSize = 100
		after := ""
		for {
			tables, err := ListTablesFiltered(ctx, tx, ns, after, "", pageSize, TableInventoryScope{AllowAll: true})
			if err != nil {
				return err
			}
			if len(tables) <= pageSize {
				snap.TableCount += len(tables)
				break
			}
			snap.TableCount += pageSize
			after = tables[pageSize-1]
		}
		rel, err := qualifiedRelation(ns, "_brain_import_progress")
		if err != nil {
			return err
		}
		return tx.QueryRowContext(ctx,
			"SELECT count(*) FILTER (WHERE NOT verified), count(*) FILTER (WHERE verified) FROM "+rel).
			Scan(&snap.ActiveImports, &snap.VerifiedImports)
	}, guard)
	if err != nil {
		return DatabaseHealthSnapshot{}, err
	}
	watches, err := s.DatabaseWatchHealth(ctx, guard)
	if err != nil {
		return DatabaseHealthSnapshot{}, err
	}
	snap.ActiveWatches = watches.ActiveCount

	// Watch and workflow tables intentionally use separate RLS principals.
	// Rebind only the trusted caller's existing project, never a request ID.
	triggerCtx := project.WithCaller(ctx, caller.ProjectID, FunctionTriggerPrincipal)
	err = s.WithinProject(triggerCtx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobs, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FILTER (WHERE state='pending'), count(*) FILTER (WHERE state='dead') FROM "+jobs).
			Scan(&snap.PendingJobs, &snap.DeadLetterJobs); err != nil {
			return err
		}
		approvals, err := qualifiedRelation(ns, "_brain_workflow_approvals")
		if err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT count(*) FROM "+approvals+" WHERE decision='pending'").Scan(&snap.PendingApprovals)
	}, guard)
	if err != nil {
		return DatabaseHealthSnapshot{}, err
	}
	snap.Connected = true
	return snap, nil
}

// TableSchemaAndExposure combines schema/index/constraint/relationship inspection
// with the current read/write exposure state and suspension flag.
type TableSchemaAndExposure struct {
	Schema            json.RawMessage `json:"schema"`
	ExposureSuspended bool            `json:"exposure_suspended"`
	ReadExposure      json.RawMessage `json:"read_exposure,omitempty"`
}

// InspectTableSchemaAndExposure inspects table columns, constraints, indexes,
// relationships, and current read-exposure suspension status.
func (s *Store) InspectTableSchemaAndExposure(ctx context.Context, tableName string, guard func() error) (TableSchemaAndExposure, error) {
	var out TableSchemaAndExposure
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := Inspect(ctx, tx, ns, tableName)
		if err != nil {
			return err
		}
		described, err := describeSchema(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		out.Schema = described
		reg, err := qualifiedRelation(ns, "_brain_schema_registry")
		if err != nil {
			return err
		}
		var rawExposure []byte
		if err := tx.QueryRowContext(ctx, "SELECT read_exposure, exposure_suspended FROM "+reg+" WHERE table_name=$1", table.Name).Scan(&rawExposure, &out.ExposureSuspended); err == nil && len(rawExposure) > 0 {
			out.ReadExposure = rawExposure
		}
		return nil
	}, guard)
	if err != nil {
		return TableSchemaAndExposure{}, err
	}
	return out, nil
}

// MigrationPreviewResult reports the SQL plan and dependency findings for a
// candidate destructive or schema-change migration without executing it.
type MigrationPreviewResult struct {
	Table        string   `json:"table"`
	Destructive  bool     `json:"destructive"`
	Dependencies []string `json:"dependencies"`
	Statements   []string `json:"statements"`
}

// PreviewDestructiveMigration validates and plans a migration read-only.
func (s *Store) PreviewDestructiveMigration(ctx context.Context, def MigrationDefinition, guard func() error) (MigrationPreviewResult, error) {
	var out MigrationPreviewResult
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := Inspect(ctx, tx, ns, def.Table)
		if err != nil {
			return err
		}
		stmts, err := BuildDestructiveMigrationPlan(ns, table, def)
		if err != nil {
			return err
		}
		deps, err := CheckMigrationDependencies(ctx, tx, ns, table, def)
		if err != nil {
			return err
		}
		if deps == nil {
			deps = []string{}
		}
		out = MigrationPreviewResult{
			Table:        table.Name,
			Destructive:  IsDestructiveMigration(def),
			Dependencies: deps,
			Statements:   stmts,
		}
		return nil
	}, guard)
	if err != nil {
		return MigrationPreviewResult{}, err
	}
	return out, nil
}

// Pool exposes the underlying PostgreSQL pool for trusted host callers.
func (s *Store) Pool() *sql.DB { return s.pool }
