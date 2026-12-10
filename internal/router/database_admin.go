package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/project"
)

const recentAdminAuthWindow = 15 * time.Minute

// Validate seconds before converting: time.Duration multiplication can overflow.
func parseCredentialTTL(seconds int64) (time.Duration, bool) {
	if seconds == 0 {
		return 24 * time.Hour, true
	}
	if seconds < 1 || seconds > 90*24*60*60 {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}

func isDatabaseOrWorkflowOp(name string) bool {
	return strings.HasPrefix(name, "project.database.") ||
		strings.HasPrefix(name, "project.functions.schedules.") ||
		strings.HasPrefix(name, "project.functions.triggers.") ||
		strings.HasPrefix(name, "project.functions.jobs.") ||
		strings.HasPrefix(name, "project.workflows.") ||
		name == "project.files.reconcile"
}

func (r *Router) requireRecentOperatorAuth(actor operator.Actor) (time.Time, error) {
	if r.sessions == nil {
		return time.Time{}, newError(http.StatusForbidden, "recent_auth_required", "recent operator authentication required")
	}
	authAt, err := r.sessions.RequireRecentAuth(actor, recentAdminAuthWindow)
	if err != nil {
		if errors.Is(err, operator.ErrRecentAuthRequired) {
			return time.Time{}, newError(http.StatusForbidden, "recent_auth_required", "recent operator authentication required; sign in again before running this sensitive operation")
		}
		return time.Time{}, newError(http.StatusForbidden, "forbidden", "operator authentication required")
	}
	return authAt, nil
}

func (r *Router) requireRelationalStore() (*database.Store, error) {
	if r.service == nil {
		return nil, newError(http.StatusServiceUnavailable, "unavailable", "relational database store unavailable")
	}
	store := r.service.RelationalStore()
	if store == nil {
		return nil, newError(http.StatusServiceUnavailable, "unavailable", "PostgreSQL relational store is not configured on this host")
	}
	return store, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(dst); err != nil {
		return newError(http.StatusBadRequest, "bad_request", "invalid JSON input")
	}
	return nil
}

func mapDatabaseError(err error) error {
	if err == nil {
		return nil
	}
	var routerErr *Error
	if errors.As(err, &routerErr) {
		return routerErr
	}
	switch {
	case errors.Is(err, database.ErrRecentAuthRequired):
		return newError(http.StatusForbidden, "recent_auth_required", err.Error())
	case errors.Is(err, database.ErrServerCredential),
		errors.Is(err, database.ErrProjectPolicy),
		errors.Is(err, database.ErrProjectSession):
		return newError(http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, database.ErrBackupRequired),
		errors.Is(err, database.ErrExposureNotPaused),
		errors.Is(err, database.ErrMigrationBlocked),
		errors.Is(err, database.ErrWorkflowInvalid),
		errors.Is(err, database.ErrTriggerConfig),
		errors.Is(err, database.ErrQuery),
		errors.Is(err, database.ErrIdentifier),
		errors.Is(err, database.ErrScopeRequired):
		return newError(http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, database.ErrConflict),
		errors.Is(err, database.ErrMigrationConflict),
		errors.Is(err, database.ErrApprovalConflict),
		errors.Is(err, database.ErrSnapshotConflict),
		errors.Is(err, database.ErrIdempotency),
		errors.Is(err, database.ErrSchemaDrift):
		return newError(http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, database.ErrUnavailable):
		return newError(http.StatusServiceUnavailable, "unavailable", err.Error())
	default:
		return newError(http.StatusBadRequest, "bad_request", err.Error())
	}
}

func (r *Router) executeDatabaseAndWorkflowAdmin(ctx context.Context, spec Operation, actor operator.Actor, boundProject project.Project, rawInput []byte, confirmed bool) (Response, bool, error) {
	// Storage primitives require a non-nil commit guard. Revalidate the
	// original operator session and authoritative project at that boundary.
	guard := func() error {
		if r.sessions == nil || r.sessions.AuthorizeAction(actor, spec.Name) != nil {
			return newError(http.StatusForbidden, "forbidden", "operator authentication required")
		}
		projects := r.service.ProjectStore()
		if projects == nil {
			return newError(http.StatusForbidden, "forbidden", "project unavailable")
		}
		if current, err := projects.Resolve(boundProject.ID); err != nil || !current.Active {
			return newError(http.StatusForbidden, "forbidden", "project unavailable")
		}
		return nil
	}
	recentGuard := func() error {
		if err := guard(); err != nil {
			return err
		}
		_, err := r.requireRecentOperatorAuth(actor)
		return err
	}
	switch spec.Name {
	// --- PostgreSQL Server Credential Management ---
	case "project.database.credentials.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			After string `json:"after"`
			Limit int    `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.ServerCredentialPrincipal)
		items, err := store.ListServerCredentials(pgCtx, in.After, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"credentials": items}}, true, nil

	case "project.database.credentials.issue":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		if _, err := r.requireRecentOperatorAuth(actor); err != nil {
			return Response{}, true, err
		}
		var in struct {
			Scope      []database.ServerCredentialGrant `json:"scope"`
			TTLSeconds int64                            `json:"ttl_seconds"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if len(in.Scope) == 0 {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "at least one credential scope grant is required")
		}
		ttl, ok := parseCredentialTTL(in.TTLSeconds)
		if !ok {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "credential lifetime must be between 1 second and 90 days")
		}
		var binding database.ServerCredentialBinding
		var secret string
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.credentials.issue", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.ServerCredentialPrincipal)
			var issueErr error
			binding, secret, issueErr = store.IssueServerCredential(pgCtx, in.Scope, ttl, recentGuard)
			return issueErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{
			NoStore: true,
			Data: map[string]any{
				"id":         binding.ID,
				"project_id": binding.ProjectID,
				"generation": binding.Generation,
				"secret":     secret,
				"scope":      in.Scope,
				"notice":     "Host-only secret shown once. Store securely; it cannot be retrieved again.",
			},
		}, true, nil

	case "project.database.credentials.rotate":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		if _, err := r.requireRecentOperatorAuth(actor); err != nil {
			return Response{}, true, err
		}
		var in struct {
			ID         string `json:"id"`
			Generation int64  `json:"generation"`
			TTLSeconds int64  `json:"ttl_seconds"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if in.ID == "" || in.Generation <= 0 {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "id and positive generation are required")
		}
		ttl, ok := parseCredentialTTL(in.TTLSeconds)
		if !ok {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "credential lifetime must be between 1 second and 90 days")
		}
		var binding database.ServerCredentialBinding
		var secret string
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.credentials.rotate", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.ServerCredentialPrincipal)
			var rotErr error
			binding, secret, rotErr = store.RotateServerCredential(pgCtx, database.ServerCredentialBinding{
				ProjectID:  boundProject.ID,
				ID:         in.ID,
				Generation: in.Generation,
			}, ttl, recentGuard)
			return rotErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{
			NoStore: true,
			Data: map[string]any{
				"id":         binding.ID,
				"project_id": binding.ProjectID,
				"generation": binding.Generation,
				"secret":     secret,
				"notice":     "Rotated host-only secret shown once. Previous secret is immediately invalidated.",
			},
		}, true, nil

	case "project.database.credentials.revoke":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		if _, err := r.requireRecentOperatorAuth(actor); err != nil {
			return Response{}, true, err
		}
		var in struct {
			ID string `json:"id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if in.ID == "" {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "credential id is required")
		}
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.credentials.revoke", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.ServerCredentialPrincipal)
			return store.RevokeServerCredential(pgCtx, in.ID, recentGuard)
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"id": in.ID, "revoked": true}}, true, nil

	// --- Advanced Migrations & Relationships / Constraints ---
	case "project.database.schema.inspect":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Table string `json:"table"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if strings.TrimSpace(in.Table) == "" {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "table is required")
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, "operator:"+actor.ID)
		res, err := store.InspectTableSchemaAndExposure(pgCtx, strings.TrimSpace(in.Table), guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: res}, true, nil

	case "project.database.migrations.preview":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Definition database.MigrationDefinition `json:"definition"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, "operator:"+actor.ID)
		preview, err := store.PreviewDestructiveMigration(pgCtx, in.Definition, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: preview}, true, nil

	case "project.database.migrations.audit":
		pool := r.service.MigrationPool()
		if pool == nil {
			return Response{}, true, newError(http.StatusServiceUnavailable, "unavailable", "schema-owner migration pool is not configured")
		}
		var in struct {
			Table    string `json:"table"`
			AfterSeq int64  `json:"after_seq"`
			Limit    int    `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if in.Limit == 0 {
			in.Limit = 50
		}
		page, err := database.ReviewMigrationAudit(ctx, pool, boundProject.ID, in.Table, in.AfterSeq, in.Limit)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		if err := guard(); err != nil {
			return Response{}, true, err
		}
		return Response{Data: page}, true, nil

	case "project.database.migrations.suspend":
		pool := r.service.MigrationPool()
		if pool == nil {
			return Response{}, true, newError(http.StatusServiceUnavailable, "unavailable", "schema-owner migration pool is not configured")
		}
		authAt, err := r.requireRecentOperatorAuth(actor)
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Table string `json:"table"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			AuthorizeCommit: recentGuard,
			Confirmed:       confirmed,
		}
		var result database.MigrationResult
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.migrations.suspend", func() error {
			var opErr error
			result, opErr = database.SuspendTableExposure(ctx, pool, boundProject.ID, in.Table, approval)
			return opErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: result}, true, nil

	case "project.database.migrations.apply":
		pool := r.service.MigrationPool()
		if pool == nil {
			return Response{}, true, newError(http.StatusServiceUnavailable, "unavailable", "schema-owner migration pool is not configured")
		}
		authAt, err := r.requireRecentOperatorAuth(actor)
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Definition database.MigrationDefinition `json:"definition"`
			Mode       string                       `json:"mode"`
			Backup     database.BackupPrerequisite  `json:"backup"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if in.Backup.ProjectID == "" {
			in.Backup.ProjectID = boundProject.ID
		}
		if in.Mode == "" {
			in.Mode = "apply"
		}
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			AuthorizeCommit: recentGuard,
			Backup:          in.Backup,
			Confirmed:       confirmed,
		}
		var result database.MigrationResult
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.migrations.apply", func() error {
			var opErr error
			result, opErr = database.ApplyDestructiveMigration(ctx, pool, boundProject.ID, in.Definition, in.Mode, approval)
			return opErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: result}, true, nil

	case "project.database.migrations.rollback":
		pool := r.service.MigrationPool()
		if pool == nil {
			return Response{}, true, newError(http.StatusServiceUnavailable, "unavailable", "schema-owner migration pool is not configured")
		}
		authAt, err := r.requireRecentOperatorAuth(actor)
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Table               string `json:"table"`
			ExpectedFingerprint string `json:"expected_fingerprint"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			AuthorizeCommit: recentGuard,
			Confirmed:       confirmed,
		}
		var result database.MigrationResult
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.migrations.rollback", func() error {
			var opErr error
			result, opErr = database.RollbackSuspendedExposure(ctx, pool, boundProject.ID, in.Table, in.ExpectedFingerprint, approval)
			return opErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: result}, true, nil

	case "project.database.migrations.republish":
		pool := r.service.MigrationPool()
		if pool == nil {
			return Response{}, true, newError(http.StatusServiceUnavailable, "unavailable", "schema-owner migration pool is not configured")
		}
		authAt, err := r.requireRecentOperatorAuth(actor)
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Table               string                `json:"table"`
			MigrationID         string                `json:"migration_id"`
			ExpectedVersion     int64                 `json:"expected_version"`
			ExpectedFingerprint string                `json:"expected_fingerprint"`
			Exposure            database.ReadExposure `json:"exposure"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		approval := database.DestructiveMigrationApproval{
			OperatorID:      "operator:" + actor.ID,
			AuthenticatedAt: authAt,
			AuthorizeCommit: recentGuard,
			Confirmed:       confirmed,
		}
		var result database.MigrationResult
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.migrations.republish", func() error {
			var opErr error
			result, opErr = database.RepublishSuspendedTable(ctx, pool, boundProject.ID, in.Table, in.MigrationID, in.ExpectedVersion, in.ExpectedFingerprint, in.Exposure, approval)
			return opErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: result}, true, nil

	// --- Scheduled & Record-Change Triggers + Durable Workflows ---
	case "project.functions.schedules.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Limit int `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		items, err := store.ListFunctionSchedules(pgCtx, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"schedules": items}}, true, nil

	case "project.functions.schedules.upsert":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in database.FunctionSchedule
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "functions.schedules.upsert", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			return store.UpsertFunctionSchedule(pgCtx, in, guard)
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: in}, true, nil

	case "project.functions.schedules.delete":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			ScheduleID string `json:"schedule_id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		var removed bool
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "functions.schedules.delete", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			var delErr error
			removed, delErr = store.DeleteFunctionSchedule(pgCtx, in.ScheduleID, guard)
			return delErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"schedule_id": in.ScheduleID, "deleted": removed}}, true, nil

	case "project.functions.triggers.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Limit int `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		items, err := store.ListRecordTriggers(pgCtx, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"triggers": items}}, true, nil

	case "project.functions.triggers.upsert":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in database.RecordChangeTrigger
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "functions.triggers.upsert", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			return store.UpsertRecordTrigger(pgCtx, in, guard)
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: in}, true, nil

	case "project.functions.triggers.delete":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			TriggerID string `json:"trigger_id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		var removed bool
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "functions.triggers.delete", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			var delErr error
			removed, delErr = store.DeleteRecordTrigger(pgCtx, in.TriggerID, guard)
			return delErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"trigger_id": in.TriggerID, "deleted": removed}}, true, nil

	case "project.functions.jobs.dead-letter.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Limit int `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		if in.Limit == 0 {
			in.Limit = 50
		}
		jobs, err := store.ListDeadLetterFunctionJobs(pgCtx, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		if jobs == nil {
			jobs = []database.FunctionJob{}
		}
		return Response{Data: map[string]any{"jobs": jobs}}, true, nil

	case "project.functions.jobs.dead-letter.requeue":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			JobID string `json:"job_id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "functions.jobs.requeue", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			return store.RequeueDeadLetterFunctionJob(pgCtx, in.JobID, guard)
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"job_id": in.JobID, "requeued": true}}, true, nil

	case "project.workflows.runs.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			WorkflowName string `json:"workflow_name"`
			Limit        int    `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		runs, err := store.ListWorkflowRuns(pgCtx, in.WorkflowName, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"runs": runs}}, true, nil

	case "project.workflows.runs.get":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			RunID string `json:"run_id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		run, steps, err := store.GetWorkflowRun(pgCtx, in.RunID, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"run": run, "steps": steps}}, true, nil

	case "project.workflows.runs.start":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			WorkflowName   string          `json:"workflow_name"`
			Version        int             `json:"version"`
			IdempotencyKey string          `json:"idempotency_key"`
			Input          json.RawMessage `json:"input"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if len(in.Input) == 0 {
			in.Input = []byte("{}")
		}
		var run database.WorkflowRun
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "workflows.runs.start", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			var startErr error
			run, startErr = store.StartWorkflowRun(pgCtx, in.WorkflowName, in.Version, "operator:"+actor.ID, in.IdempotencyKey, in.Input, guard)
			return startErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: run}, true, nil

	case "project.workflows.runs.replay":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			RunID string `json:"run_id"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "workflows.runs.replay", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			return store.ResetFailedWorkflowRunForReplay(pgCtx, in.RunID, guard)
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"run_id": in.RunID, "replayed": true}}, true, nil

	case "project.workflows.approvals.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			PendingOnly bool `json:"pending_only"`
			Limit       int  `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
		items, err := store.ListWorkflowApprovals(pgCtx, in.PendingOnly, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"approvals": items}}, true, nil

	case "project.workflows.approvals.decide":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			ApprovalID string `json:"approval_id"`
			Decision   string `json:"decision"`
			Reason     string `json:"reason"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		var decided database.WorkflowApproval
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "workflows.approvals.decide", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.FunctionTriggerPrincipal)
			var decideErr error
			decided, decideErr = store.DecideWorkflowApproval(pgCtx, in.ApprovalID, "operator:"+actor.ID, in.Decision, in.Reason, guard)
			return decideErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: decided}, true, nil

	// --- Database Watch Subscriptions & Health ---
	case "project.database.watches.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Table string `json:"table"`
			Limit int    `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.WatchStorePrincipal)
		watches, err := store.ListDatabaseWatches(pgCtx, in.Table, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"watches": watches}}, true, nil

	case "project.database.watches.health":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.WatchStorePrincipal)
		snap, err := store.DatabaseWatchHealth(pgCtx, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: snap}, true, nil

	case "project.database.watches.revoke":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			TicketDigest string `json:"ticket_digest"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		var removed bool
		err = r.service.RunAuditedOperatorAction(actor, boundProject.ID, "database.watches.revoke", func() error {
			pgCtx := project.WithCaller(ctx, boundProject.ID, database.WatchStorePrincipal)
			var revErr error
			removed, revErr = store.RevokeDatabaseWatchByDigest(pgCtx, in.TicketDigest, guard)
			return revErr
		})
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"ticket_digest": in.TicketDigest, "revoked": removed}}, true, nil

	// --- Database Health, Imports & File Storage Reconciliation ---
	case "project.database.health":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, database.WatchStorePrincipal)
		snap, err := store.DatabaseHealth(pgCtx, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: snap}, true, nil

	case "project.database.imports.list":
		store, err := r.requireRelationalStore()
		if err != nil {
			return Response{}, true, err
		}
		var in struct {
			Limit int `json:"limit"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		pgCtx := project.WithCaller(ctx, boundProject.ID, "operator:"+actor.ID)
		items, err := store.ListImportCheckpoints(pgCtx, in.Limit, guard)
		if err != nil {
			return Response{}, true, mapDatabaseError(err)
		}
		return Response{Data: map[string]any{"imports": items}}, true, nil

	case "project.files.reconcile":
		var in struct {
			Version string `json:"version"`
		}
		if err := decodeStrictJSON(rawInput, &in); err != nil {
			return Response{}, true, err
		}
		if in.Version == "" {
			in.Version = "0.1.0"
		}
		report, err := r.service.ReconcileFileStorage(ctx, actor, boundProject.ID, in.Version)
		if err != nil {
			return Response{}, true, newError(http.StatusForbidden, "forbidden", err.Error())
		}
		return Response{Data: report}, true, nil
	}
	return Response{}, false, nil
}
