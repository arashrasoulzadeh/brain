package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

// FunctionJobExecutionResult captures the host-validated database commands and
// output produced by executing a pinned published function through Cortex/Synapse/Neuron.
type FunctionJobExecutionResult struct {
	Output         json.RawMessage
	Commands       []database.Command
	ExecutionActor string
}

// FunctionJobExecutor runs a pinned published function version (e.g., via
// Cortex/Synapse/Neuron reusing published-function host calls) and returns its
// staged database commands for atomic lease-bound commit.
type FunctionJobExecutor func(ctx context.Context, projectID string, pub database.DurableFunctionPublication, job database.FunctionJob) (FunctionJobExecutionResult, error)

// DispatchPostgresFunctionJobs claims due UTC schedules and pending/expired
// durable function jobs across independent hosts, executes each pinned
// published function version, and commits staged DB writes + job completion
// atomically under WithPinnedProjectPolicy and lease fencing.
func (r *Registry) DispatchPostgresFunctionJobs(
	ctx context.Context,
	store *database.Store,
	projectID string,
	limit int,
	leaseTTL time.Duration,
	now time.Time,
	executor FunctionJobExecutor,
) (int, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) || limit < 1 || limit > 32 || executor == nil {
		return 0, ErrInvalidWorkerRequest
	}
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Second
	}
	policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyCtx, ctx.Err)
	if err != nil {
		return 0, relationalError(err)
	}
	if _, err := r.projectPolicyView(snapshot); err != nil {
		return 0, err
	}
	policyCheck := func(current database.ProjectPolicySnapshot) error {
		if current.Revision != snapshot.Revision || !bytes.Equal(current.Document, snapshot.Document) {
			return ErrActorDenied
		}
		return ctx.Err()
	}
	trigCtx, err := database.WithPinnedProjectPolicy(
		project.WithCaller(ctx, projectID, database.FunctionTriggerPrincipal),
		snapshot,
		policyCheck,
	)
	if err != nil {
		return 0, relationalError(err)
	}

	// 1. Advance due UTC schedules into durable jobs.
	if _, err := store.ClaimDueFunctionSchedules(trigCtx, limit, now, ctx.Err); err != nil {
		return 0, relationalError(err)
	}
	// 2. Claim pending/expired-lease jobs across hosts (FOR UPDATE SKIP LOCKED).
	jobs, err := store.ClaimFunctionJobs(trigCtx, limit, leaseTTL, ctx.Err)
	if err != nil {
		return 0, relationalError(err)
	}
	completed := 0
	for _, job := range jobs {
		pub, err := store.GetPinnedFunctionPublication(trigCtx, job.FunctionName, job.PublishedVersion, ctx.Err)
		if err != nil {
			_ = store.FinishFunctionJob(trigCtx, job.JobID, job.LeaseToken, database.DeliveryOutcome{Status: "dead", Code: "invalid"}, ctx.Err)
			continue
		}
		execRes, execErr := executor(ctx, projectID, pub, job)
		if execErr != nil {
			code := "consumer_error"
			if errors.Is(execErr, ErrActorDenied) || errors.Is(execErr, ErrGrantDenied) {
				code = "denied"
			}
			_ = store.FinishFunctionJob(trigCtx, job.JobID, job.LeaseToken, database.DeliveryOutcome{Status: "retry", Code: code}, ctx.Err)
			continue
		}
		actor := execRes.ExecutionActor
		if actor == "" {
			actor = "operator:trigger-" + job.FunctionName
		}
		if _, err := store.CommitFunctionJobWithDatabaseEffects(trigCtx, job.JobID, job.LeaseToken, actor, execRes.Commands, ctx.Err); err != nil {
			if errors.Is(err, database.ErrDeliveryLease) {
				// Lease expired or was replaced; rolled back cleanly.
				continue
			}
			_ = store.FinishFunctionJob(trigCtx, job.JobID, job.LeaseToken, database.DeliveryOutcome{Status: "retry", Code: "unavailable"}, ctx.Err)
			continue
		}
		completed++
	}
	return completed, nil
}

// AdvancePostgresWorkflowRun executes a durable workflow run step-by-step using
// its idempotent step ledger. Completed steps are replayed without re-running
// side effects; approval steps pause for distinct operator confirmation;
// function steps commit staged DB writes with brain.async_function_origin='1'.
func (r *Registry) AdvancePostgresWorkflowRun(
	ctx context.Context,
	store *database.Store,
	projectID, runID string,
	executor FunctionJobExecutor,
) (database.WorkflowRun, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) || runID == "" || executor == nil {
		return database.WorkflowRun{}, ErrInvalidWorkerRequest
	}
	policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
	snapshot, err := store.LoadProjectPolicy(policyCtx, ctx.Err)
	if err != nil {
		return database.WorkflowRun{}, relationalError(err)
	}
	if _, err := r.projectPolicyView(snapshot); err != nil {
		return database.WorkflowRun{}, err
	}
	trigCtx, err := database.WithPinnedProjectPolicy(
		project.WithCaller(ctx, projectID, database.FunctionTriggerPrincipal),
		snapshot,
		func(current database.ProjectPolicySnapshot) error {
			if current.Revision != snapshot.Revision || !bytes.Equal(current.Document, snapshot.Document) {
				return ErrActorDenied
			}
			return ctx.Err()
		},
	)
	if err != nil {
		return database.WorkflowRun{}, relationalError(err)
	}

	run, ledger, err := store.GetWorkflowRun(trigCtx, runID, ctx.Err)
	if err != nil {
		return database.WorkflowRun{}, relationalError(err)
	}
	if run.State != "running" {
		return run, nil
	}
	def, err := store.GetWorkflowDefinition(trigCtx, run.WorkflowName, run.WorkflowVersion, ctx.Err)
	if err != nil {
		return database.WorkflowRun{}, relationalError(err)
	}
	if !def.Enabled {
		return database.WorkflowRun{}, ErrGrantDenied
	}

	completedByIndex := make(map[int]database.WorkflowStepRecord, len(ledger))
	for _, st := range ledger {
		if st.State == "completed" {
			completedByIndex[st.StepIndex] = st
		}
	}

	lastOutput := run.Input
	for idx, spec := range def.Steps {
		if existing, done := completedByIndex[idx]; done {
			if len(existing.Output) > 0 {
				lastOutput = existing.Output
			}
			continue
		}
		if spec.Kind == "approval" {
			if _, err := store.RequestWorkflowApproval(trigCtx, run.RunID, idx, spec.Name, ctx.Err); err != nil {
				return database.WorkflowRun{}, relationalError(err)
			}
			updated, _, err := store.GetWorkflowRun(trigCtx, run.RunID, ctx.Err)
			return updated, relationalError(err)
		}
		pub, err := store.GetPinnedFunctionPublication(trigCtx, spec.FunctionName, spec.PublishedVersion, ctx.Err)
		if err != nil {
			_ = store.RecordWorkflowStepResult(trigCtx, run.RunID, idx, spec.Name, "function", "failed", lastOutput, nil, "failed", ctx.Err)
			updated, _, _ := store.GetWorkflowRun(trigCtx, run.RunID, ctx.Err)
			return updated, relationalError(err)
		}
		synthJob := database.FunctionJob{
			JobID:            run.RunID,
			TriggerKind:      "workflow",
			TriggerID:        run.WorkflowName,
			FunctionName:     spec.FunctionName,
			PublishedVersion: spec.PublishedVersion,
			Payload:          lastOutput,
			RecursionDepth:   1,
		}
		execRes, execErr := executor(ctx, projectID, pub, synthJob)
		if execErr != nil {
			_ = store.RecordWorkflowStepResult(trigCtx, run.RunID, idx, spec.Name, "function", "failed", lastOutput, nil, "failed", ctx.Err)
			updated, _, _ := store.GetWorkflowRun(trigCtx, run.RunID, ctx.Err)
			return updated, execErr
		}
		// Commit staged workflow DB writes atomically under async_function_origin='1'.
		if len(execRes.Commands) > 0 {
			actor := execRes.ExecutionActor
			if actor == "" {
				actor = "operator:workflow-" + run.WorkflowName
			}
			if err := store.WithinProject(trigCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.async_function_origin','1',true),
 pg_catalog.set_config('brain.actor_id',$1,true)`, actor); err != nil {
					return err
				}
				for _, cmd := range execRes.Commands {
					if _, err := cmd.Execute(ctx, tx, ns, actor); err != nil {
						return err
					}
				}
				_, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('brain.actor_id',$1,true),
 pg_catalog.set_config('brain.async_function_origin','',true)`, database.FunctionTriggerPrincipal)
				return err
			}, ctx.Err); err != nil {
				_ = store.RecordWorkflowStepResult(trigCtx, run.RunID, idx, spec.Name, "function", "failed", lastOutput, nil, "failed", ctx.Err)
				updated, _, _ := store.GetWorkflowRun(trigCtx, run.RunID, ctx.Err)
				return updated, relationalError(err)
			}
		}
		stepOut := execRes.Output
		if len(stepOut) == 0 {
			stepOut = json.RawMessage(`{"ok":true}`)
		}
		nextState := "running"
		if idx == len(def.Steps)-1 {
			nextState = "completed"
		}
		if err := store.RecordWorkflowStepResult(trigCtx, run.RunID, idx, spec.Name, "function", "completed", lastOutput, stepOut, nextState, ctx.Err); err != nil {
			return database.WorkflowRun{}, relationalError(err)
		}
		lastOutput = stepOut
	}
	finalRun, _, err := store.GetWorkflowRun(trigCtx, run.RunID, ctx.Err)
	return finalRun, relationalError(err)
}

// PostgresMaintenanceSummary reports reclaimed rows across outbox, observations, and function jobs.
type PostgresMaintenanceSummary struct {
	OutboxPurged          int64
	ObservationReceipts   int64
	ObservationHandoffs   int64
	FunctionJobsReclaimed int64
}

// RunPostgresMaintenanceTick executes bounded retention and reclaim across
// _brain_outbox, _brain_observation_*, and _brain_function_jobs under pinned policy.
func (r *Registry) RunPostgresMaintenanceTick(ctx context.Context, store *database.Store, projectID string, retentionDays, limit int) (PostgresMaintenanceSummary, error) {
	if r == nil || store == nil || !isValidProjectID(projectID) || retentionDays < 7 || limit < 1 {
		return PostgresMaintenanceSummary{}, ErrInvalidWorkerRequest
	}
	var out PostgresMaintenanceSummary
	delivCtx := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	purged, err := store.PurgeDelivered(delivCtx, retentionDays, limit, ctx.Err)
	if err != nil {
		return out, relationalError(err)
	}
	out.OutboxPurged = purged

	obsCtx := project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal)
	obsRec, err := store.ReclaimObservationState(obsCtx, retentionDays, limit, ctx.Err)
	if err != nil {
		return out, relationalError(err)
	}
	out.ObservationReceipts = obsRec.ReceiptsDeleted
	out.ObservationHandoffs = obsRec.HandoffsDeleted

	trigCtx := project.WithCaller(ctx, projectID, database.FunctionTriggerPrincipal)
	jobRec, err := store.ReclaimFunctionJobs(trigCtx, retentionDays, limit, ctx.Err)
	if err != nil {
		return out, relationalError(err)
	}
	out.FunctionJobsReclaimed = jobRec.CompletedDeleted
	return out, nil
}
