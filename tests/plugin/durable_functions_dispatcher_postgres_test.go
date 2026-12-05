package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/database"
	"brain/internal/execution"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyDurableFunctionsDispatcherAndWorkflows(t *testing.T, ctx context.Context, adminDB *sql.DB, store *database.Store, projectID string, dbManifest, authManifest, fnManifest plugin.Manifest) {
	t.Helper()
	t.Run("durable_functions_dispatcher_workflows_and_legacy_migration", func(t *testing.T) {
		allow := func() error { return nil }
		trigCtx := project.WithCaller(ctx, projectID, database.FunctionTriggerPrincipal)
		policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		originalPolicy, err := store.LoadProjectPolicy(policyCtx, allow)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cur, err := store.LoadProjectPolicy(policyCtx, allow); err == nil {
				_, _ = store.ReplaceProjectPolicy(policyCtx, cur.Revision, originalPolicy.Document, allow)
			}
		}()
		var polDoc map[string]any
		if err := json.Unmarshal(originalPolicy.Document, &polDoc); err != nil {
			t.Fatal(err)
		}
		polDoc["active"] = true
		polBytes, err := json.Marshal(polDoc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.ReplaceProjectPolicy(policyCtx, originalPolicy.Revision, polBytes, allow); err != nil {
			t.Fatal(err)
		}

		// Dedicated table so shared fixture tables (public_items) keep their exact row counts.
		wfTbl := database.TableDefinition{
			Name: "wf_dispatch_items",
			Columns: []database.ColumnDefinition{
				{Name: "owner", Type: "string"},
				{Name: "name", Type: "string"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, adminDB, projectID, wfTbl); err != nil {
			t.Fatal(err)
		}

		// 1. Legacy migration from .local/function-drafts.json -> PostgreSQL _brain_function_publications.
		srcPrepare := "export function POST() { return { prepared: true }; }"
		srcFinalize := "export function POST() { return { finalized: true }; }"
		drafts := []admin.FunctionDraft{
			{
				ProjectID:         projectID,
				Name:              "mig_prepare",
				Source:            srcPrepare,
				Version:           1,
				Public:            true,
				ActivePublication: 1,
				PublishedVersions: map[int]admin.FunctionPublication{
					1: {Version: 1, Source: srcPrepare, Method: "POST", Digest: execution.ArtifactDigest([]byte(srcPrepare))},
				},
			},
			{
				ProjectID:         projectID,
				Name:              "mig_finalize",
				Source:            srcFinalize,
				Version:           1,
				Public:            true,
				ActivePublication: 1,
				PublishedVersions: map[int]admin.FunctionPublication{
					1: {Version: 1, Source: srcFinalize, Method: "POST", Digest: execution.ArtifactDigest([]byte(srcFinalize))},
				},
			},
		}
		tmpFile := filepath.Join(t.TempDir(), "function-drafts.json")
		rawDrafts, err := json.Marshal(drafts)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tmpFile, rawDrafts, 0o600); err != nil {
			t.Fatal(err)
		}
		mig1, err := admin.MigrateLegacyFunctionsToPostgres(ctx, store, projectID, tmpFile, allow)
		if err != nil || mig1.ImportedPublications != 2 {
			t.Fatalf("legacy function migration failed: res=%+v err=%v", mig1, err)
		}
		// Idempotent repeat import must succeed cleanly.
		if mig2, err := admin.MigrateLegacyFunctionsToPostgres(ctx, store, projectID, tmpFile, allow); err != nil || mig2.ImportedPublications != 2 {
			t.Fatalf("idempotent legacy migration repeat failed: res=%+v err=%v", mig2, err)
		}

		// Set up two independent Registry hosts sharing PostgreSQL policy and tables.
		hostA := plugin.NewRegistry(1)
		hostB := plugin.NewRegistry(1)
		acc := accessManifest(t)
		for _, host := range []*plugin.Registry{hostA, hostB} {
			for _, m := range []plugin.Manifest{dbManifest, authManifest, fnManifest, acc} {
				if err := host.Register(m); err != nil {
					t.Fatal(err)
				}
				if err := host.SetReadiness(m.ID, m.Version, true); err != nil {
					t.Fatal(err)
				}
			}
		}

		// 2. Multi-host scheduled trigger dispatch + atomic lease-bound async write on hostB.
		if err := store.UpsertFunctionSchedule(trigCtx, database.FunctionSchedule{
			ScheduleID:       "mh_sched_1",
			FunctionName:     "mig_prepare",
			PublishedVersion: 1,
			CronExpr:         "* * * * *",
			Enabled:          true,
			NextRunAt:        time.Now().UTC().Add(-2 * time.Minute),
		}, allow); err != nil {
			t.Fatal(err)
		}
		schedExecuted := 0
		dispatched, err := hostB.DispatchPostgresFunctionJobs(ctx, store, projectID, 10, 30*time.Second, time.Now().UTC(), func(ctx context.Context, proj string, pub database.DurableFunctionPublication, job database.FunctionJob) (plugin.FunctionJobExecutionResult, error) {
			schedExecuted++
			cmd, err := database.DecodeCommand("records.insert", []byte(`{"table":"wf_dispatch_items","fields":{"owner":"`+proj+`:alice","name":"from_schedule"},"idempotency_key":"sched-write-`+job.JobID+`"}`))
			if err != nil {
				return plugin.FunctionJobExecutionResult{}, err
			}
			return plugin.FunctionJobExecutionResult{
				Output:   json.RawMessage(`{"ok":true}`),
				Commands: []database.Command{cmd},
			}, nil
		})
		if err != nil || dispatched < 1 || schedExecuted < 1 {
			t.Fatalf("hostB schedule dispatch failed: dispatched=%d executed=%d err=%v", dispatched, schedExecuted, err)
		}

		// 3. End-to-end durable workflow with approval step, failed step, and deterministic replay across hosts.
		if err := store.SaveWorkflowDefinition(trigCtx, database.WorkflowDefinition{
			WorkflowName: "deploy_release",
			Version:      1,
			Enabled:      true,
			Steps: []database.WorkflowStepSpec{
				{Name: "prepare", Kind: "function", FunctionName: "mig_prepare", PublishedVersion: 1},
				{Name: "approve", Kind: "approval"},
				{Name: "finalize", Kind: "function", FunctionName: "mig_finalize", PublishedVersion: 1},
			},
		}, allow); err != nil {
			t.Fatal(err)
		}
		run, err := store.StartWorkflowRun(trigCtx, "deploy_release", 1, "operator:alice", "wf-e2e-1", json.RawMessage(`{"tag":"v1"}`), allow)
		if err != nil {
			t.Fatal(err)
		}
		stepCounts := map[string]int{}
		failFinalize := true
		wfExec := func(ctx context.Context, proj string, pub database.DurableFunctionPublication, job database.FunctionJob) (plugin.FunctionJobExecutionResult, error) {
			stepCounts[pub.FunctionName]++
			if pub.FunctionName == "mig_finalize" && failFinalize {
				return plugin.FunctionJobExecutionResult{}, errors.New("transient finalize error")
			}
			cmd, err := database.DecodeCommand("records.insert", []byte(`{"table":"wf_dispatch_items","fields":{"owner":"`+proj+`:alice","name":"wf_`+pub.FunctionName+`"},"idempotency_key":"wf-`+run.RunID+`-`+pub.FunctionName+`"}`))
			if err != nil {
				return plugin.FunctionJobExecutionResult{}, err
			}
			return plugin.FunctionJobExecutionResult{Output: json.RawMessage(`{"step":"` + pub.FunctionName + `"}`), Commands: []database.Command{cmd}}, nil
		}

		// Host A runs step 0 and pauses at approval step 1.
		paused, err := hostA.AdvancePostgresWorkflowRun(ctx, store, projectID, run.RunID, wfExec)
		if err != nil || paused.State != "awaiting_approval" || stepCounts["mig_prepare"] != 1 {
			t.Fatalf("expected paused awaiting_approval after prepare, got run=%+v counts=%v err=%v", paused, stepCounts, err)
		}

		// Fetch approval ID and approve as distinct operator:bob.
		ns, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var approvalID string
		if err := adminDB.QueryRowContext(ctx, "SELECT approval_id FROM "+schema+`."_brain_workflow_approvals" WHERE run_id=$1`, run.RunID).Scan(&approvalID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.DecideWorkflowApproval(trigCtx, approvalID, "operator:bob", "approved", "lgtm", allow); err != nil {
			t.Fatal(err)
		}

		// Host B resumes -> finalize fails transiently.
		failedRun, err := hostB.AdvancePostgresWorkflowRun(ctx, store, projectID, run.RunID, wfExec)
		if err == nil || failedRun.State != "failed" {
			t.Fatalf("expected failed run on transient finalize error, got run=%+v err=%v", failedRun, err)
		}
		// Replay on Host A: step 0 MUST NOT re-execute (stepCounts["mig_prepare"] stays 1!), step 2 succeeds!
		failFinalize = false
		if err := store.ResetFailedWorkflowRunForReplay(trigCtx, run.RunID, allow); err != nil {
			t.Fatal(err)
		}
		completedRun, err := hostA.AdvancePostgresWorkflowRun(ctx, store, projectID, run.RunID, wfExec)
		if err != nil || completedRun.State != "completed" || stepCounts["mig_prepare"] != 1 || stepCounts["mig_finalize"] != 2 {
			t.Fatalf("deterministic workflow replay failed: run=%+v counts=%v err=%v", completedRun, stepCounts, err)
		}

		// 4. Maintenance tick runs cleanly across outbox, observations, and function jobs.
		if _, err := hostA.RunPostgresMaintenanceTick(ctx, store, projectID, 7, 100); err != nil {
			t.Fatalf("maintenance tick failed: %v", err)
		}
	})
}
