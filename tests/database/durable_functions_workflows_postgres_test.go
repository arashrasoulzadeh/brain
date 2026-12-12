package database_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyDurableFunctionsAndWorkflows(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, alpha, beta string) {
	t.Helper()
	allow := func() error { return nil }
	trigCtx := project.WithCaller(ctx, alpha, database.FunctionTriggerPrincipal)
	delivCtx := project.WithCaller(ctx, alpha, database.DeliveryPrincipal)
	watchCtx := project.WithCaller(ctx, alpha, database.WatchStorePrincipal)

	// Dedicated table for filtered record-change triggers + async write watch delivery tests.
	tbl := database.TableDefinition{
		Name: "trigger_orders",
		Columns: []database.ColumnDefinition{
			{Name: "owner", Type: "string"},
			{Name: "tier", Type: "string"},
			{Name: "status", Type: "string"},
		},
	}
	if err := database.ApplyTableDefinition(ctx, admin, alpha, tbl); err != nil {
		t.Fatal(err)
	}
	rev1, err := database.ReviewSchema(ctx, admin, alpha, tbl.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyMigration(ctx, admin, alpha, database.MigrationDefinition{
		ID: "trigger-orders-exposure", Version: 1, Table: tbl.Name, ExpectedFingerprint: rev1.Fingerprint,
		ReadExposure: &database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "tier", "status"}},
	}, "apply"); err != nil {
		t.Fatal(err)
	}
	rev2, err := database.ReviewSchema(ctx, admin, alpha, tbl.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyMigration(ctx, admin, alpha, database.MigrationDefinition{
		ID: "trigger-orders-capture", Version: 2, Table: tbl.Name, ExpectedFingerprint: rev2.Fingerprint,
		Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}},
	}, "apply"); err != nil {
		t.Fatal(err)
	}
	revAfter, err := database.ReviewSchema(ctx, admin, alpha, tbl.Name)
	if err != nil {
		t.Fatal(err)
	}
	alphaNS, _ := database.Names(alpha)
	alphaSchema, _ := database.QuoteIdentifier(alphaNS.Schema)
	if _, err := admin.ExecContext(ctx, "UPDATE "+alphaSchema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
	}

	srcSum := sha256.Sum256([]byte("export function POST() { return { ok: true }; }"))
	srcDigest := hex.EncodeToString(srcSum[:])
	for _, fn := range []string{"daily_rollup", "on_vip_order", "wf_prepare", "wf_finalize"} {
		if err := store.UpsertFunctionPublication(trigCtx, database.DurableFunctionPublication{
			FunctionName: fn,
			Version:      1,
			SourceCode:   "export function POST() { return { ok: true }; }",
			Method:       "POST",
			Digest:       srcDigest,
			Active:       true,
		}, allow); err != nil {
			t.Fatalf("upsert publication %s: %v", fn, err)
		}
	}

	deniedResult := errors.New("function result authority revoked")
	denyResult := func() error { return deniedResult }
	if pub, err := store.GetPinnedFunctionPublication(trigCtx, "daily_rollup", 1, denyResult); !errors.Is(err, deniedResult) || pub != (database.DurableFunctionPublication{}) {
		t.Fatal("revoked publication read exposed source or metadata")
	}
	if pub, err := store.GetPinnedFunctionPublication(trigCtx, "daily_rollup", 1, allow); err != nil || pub.FunctionName != "daily_rollup" || pub.Digest != srcDigest || pub.SourceCode == "" {
		t.Fatalf("authorized publication unavailable: %v", err)
	}

	t.Run("scheduled_cron_and_filtered_record_triggers", func(t *testing.T) {
		now := time.Date(2026, time.May, 10, 12, 12, 0, 0, time.UTC)
		pastSlot := time.Date(2026, time.May, 10, 12, 10, 0, 0, time.UTC)
		if err := store.UpsertFunctionSchedule(trigCtx, database.FunctionSchedule{
			ScheduleID:       "sched_rollup",
			FunctionName:     "daily_rollup",
			PublishedVersion: 1,
			CronExpr:         "*/5 * * * *",
			Enabled:          true,
			NextRunAt:        pastSlot,
		}, allow); err != nil {
			t.Fatalf("upsert schedule: %v", err)
		}
		if due, err := store.ClaimDueFunctionSchedules(trigCtx, 10, now, denyResult); !errors.Is(err, deniedResult) || len(due) != 0 {
			t.Fatalf("revoked schedule claim exposed %d jobs: %v", len(due), err)
		}
		due1, err := store.ClaimDueFunctionSchedules(trigCtx, 10, now, allow)
		if err != nil || len(due1) != 1 || due1[0].FunctionName != "daily_rollup" {
			t.Fatalf("expected 1 due schedule job, got %+v err=%v", due1, err)
		}
		// Calling again at the same time must NOT duplicate (next_run_at moved to 12:15 UTC).
		due2, err := store.ClaimDueFunctionSchedules(trigCtx, 10, now, allow)
		if err != nil || len(due2) != 0 {
			t.Fatalf("expected 0 duplicate schedule jobs, got %+v err=%v", due2, err)
		}

		// Register filtered record-change trigger: only tier == "vip" on INSERT.
		if err := store.UpsertRecordTrigger(trigCtx, database.RecordChangeTrigger{
			TriggerID:        "trg_vip_insert",
			TableName:        tbl.Name,
			Operations:       []string{"INSERT"},
			Filter:           map[string]any{"tier": "vip"},
			FunctionName:     "on_vip_order",
			PublishedVersion: 1,
			Enabled:          true,
			MaxFanout:        8,
		}, allow); err != nil {
			t.Fatalf("upsert record trigger: %v", err)
		}

		insertOrder := func(idemKey, tier, status string) {
			cmd, err := database.DecodeCommand("records.insert", []byte(`{"table":"trigger_orders","fields":{"owner":"`+alpha+`:alice","tier":"`+tier+`","status":"`+status+`"},"idempotency_key":"`+idemKey+`"}`))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.WithinProject(project.WithCaller(ctx, alpha, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				_, err := cmd.Execute(ctx, tx, ns, "operator:root")
				return err
			}, allow); err != nil {
				t.Fatalf("insert %s failed: %v", idemKey, err)
			}
		}
		insertOrder("trg-basic-1", "basic", "new")
		insertOrder("trg-vip-1", "vip", "new")

		matchedTotal := 0
		sawOrderEvents := 0
		for {
			events, err := store.ClaimChanges(delivCtx, 50, time.Minute, allow)
			if err != nil {
				t.Fatalf("claim outbox changes: %v", err)
			}
			if len(events) == 0 {
				break
			}
			for _, ev := range events {
				if ev.Table == tbl.Name {
					sawOrderEvents++
					var matched int
					if err := store.WithinProject(delivCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
						var err error
						matched, err = database.MatchAndEnqueueRecordTriggers(ctx, tx, ns, ev)
						return err
					}, allow); err != nil {
						t.Fatalf("match triggers: %v", err)
					}
					matchedTotal += matched
				}
				_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "delivered"}, allow)
			}
		}
		if matchedTotal != 1 {
			t.Fatalf("expected exactly 1 filtered VIP trigger match (sawOrderEvents=%d), got %d", sawOrderEvents, matchedTotal)
		}
	})

	t.Run("lease_bound_atomic_effects_async_suppression_and_watch_delivery", func(t *testing.T) {
		// Open a PostgreSQL watch on trigger_orders to verify async writes STILL fire watches!
		sessDigest := "1111111111111111111111111111111111111111111111111111111111111111"
		watchBinding := database.DurableWatchBinding{
			PluginVersion: "1.0.0",
			Table:         tbl.Name,
			Principal:     "user:" + alpha + ":alice",
			SessionDigest: sessDigest,
			Scope: database.WatchScope{
				Revision:    revAfter.Version,
				Fingerprint: revAfter.Fingerprint,
				Mode:        "owner",
			},
		}
		opened, err := store.OpenDatabaseWatch(watchCtx, watchBinding, time.Minute, allow)
		if err != nil {
			t.Fatalf("open watch: %v", err)
		}

		// Revoked claim authorization must not expose any jobs or consume
		// attempts. Compare the entire queue before the real claim.
		queueSnapshot := func() string {
			t.Helper()
			var rows string
			if err := admin.QueryRowContext(ctx, "SELECT COALESCE(json_agg(j ORDER BY j.job_id)::text,'[]') FROM "+alphaSchema+`."_brain_function_jobs" AS j`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			return rows
		}
		beforeClaim := queueSnapshot()
		deniedClaim := errors.New("function claim authority revoked")
		if claimed, err := store.ClaimFunctionJobs(trigCtx, 10, 30*time.Second, func() error { return deniedClaim }); !errors.Is(err, deniedClaim) || len(claimed) != 0 {
			t.Fatalf("revoked claim exposed %d jobs: %v", len(claimed), err)
		}
		if queueSnapshot() != beforeClaim {
			t.Fatal("revoked claim changed persisted jobs")
		}

		// Claim the VIP trigger job.
		jobs, err := store.ClaimFunctionJobs(trigCtx, 10, 30*time.Second, allow)
		if err != nil || len(jobs) == 0 {
			t.Fatalf("claim function jobs: %+v err=%v", jobs, err)
		}
		var vipJob *database.FunctionJob
		for i := range jobs {
			if jobs[i].FunctionName == "on_vip_order" {
				vipJob = &jobs[i]
			} else {
				_ = store.FinishFunctionJob(trigCtx, jobs[i].JobID, jobs[i].LeaseToken, database.DeliveryOutcome{Status: "delivered"}, allow)
			}
		}
		if vipJob == nil {
			t.Fatal("did not claim on_vip_order job")
		}

		verifyFunctionJobRenewal(t, ctx, admin, store, alpha, beta, *vipJob)

		asyncInsert, err := database.DecodeCommand("records.insert", []byte(`{"table":"trigger_orders","fields":{"owner":"`+alpha+`:alice","tier":"vip","status":"async_followup"},"idempotency_key":"async-vip-followup-1"}`))
		if err != nil {
			t.Fatal(err)
		}

		// 1. Invalid/expired lease token rolls back staged write AND fails with ErrDeliveryLease.
		if _, err := store.CommitFunctionJobWithDatabaseEffects(trigCtx, vipJob.JobID, "00000000-0000-0000-0000-000000000000", "operator:trigger-vip", []database.Command{asyncInsert}, allow); !errors.Is(err, database.ErrDeliveryLease) {
			t.Fatalf("expected ErrDeliveryLease for wrong lease token, got %v", err)
		}

		// 2. Valid lease commits BOTH the async DB write AND job completion atomically!
		if _, err := store.CommitFunctionJobWithDatabaseEffects(trigCtx, vipJob.JobID, vipJob.LeaseToken, "operator:trigger-vip", []database.Command{asyncInsert}, allow); err != nil {
			t.Fatalf("lease-bound atomic commit failed: %v", err)
		}
		// Re-committing same lease must fail (at-most-once fencing!).
		if _, err := store.CommitFunctionJobWithDatabaseEffects(trigCtx, vipJob.JobID, vipJob.LeaseToken, "operator:trigger-vip", nil, allow); !errors.Is(err, database.ErrDeliveryLease) {
			t.Fatalf("expected ErrDeliveryLease on double commit, got %v", err)
		}

		// 3. Claim the outbox event created by the async write:
		//    - AsyncSource MUST be true
		//    - Watch rotation MUST succeed (scoped realtime watch delivery works!)
		//    - Record trigger fanout MUST be suppressed (0 recursive jobs!)
		sawAsync := false
		for {
			events, err := store.ClaimChanges(delivCtx, 50, time.Minute, allow)
			if err != nil {
				t.Fatalf("claim async outbox: %v", err)
			}
			if len(events) == 0 {
				break
			}
			for _, ev := range events {
				if ev.Table == tbl.Name {
					if !ev.AsyncSource {
						t.Fatalf("expected AsyncSource=true for lease-bound async write, got false (seq=%d)", ev.Sequence)
					}
					sawAsync = true
					rotated, err := store.RotateDatabaseWatchesForChange(delivCtx, "1.0.0", ev, func(principal, sessionDigest string) error { return nil }, allow)
					if err != nil || rotated < 1 {
						t.Fatalf("expected watch rotation for async write, got rotated=%d err=%v", rotated, err)
					}
					var matched int
					if err := store.WithinProject(delivCtx, false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
						var err error
						matched, err = database.MatchAndEnqueueRecordTriggers(ctx, tx, ns, ev)
						return err
					}, allow); err != nil {
						t.Fatal(err)
					}
					if matched != 0 {
						t.Fatalf("expected recursive record trigger suppression (0 matches), got %d", matched)
					}
				}
				_ = store.FinishChange(delivCtx, ev.Sequence, ev.Token, database.DeliveryOutcome{Status: "delivered"}, allow)
			}
		}
		if !sawAsync {
			t.Fatal("did not observe async outbox event from lease-bound write")
		}
		polled, err := store.PollDatabaseWatch(watchCtx, watchBinding, opened.Ticket, opened.Revision, allow)
		if err != nil || polled.Changed == nil || !*polled.Changed {
			t.Fatalf("expected watch changed=true after async write, got %+v err=%v", polled, err)
		}

		// 4. Dead-letter, requeue, and reclaim lifecycle on _brain_function_jobs.
		deadJob := database.FunctionJob{
			IdempotencyKey: "dead-letter-test-1", TriggerKind: "workflow", TriggerID: "wf-dlq",
			FunctionName: "daily_rollup", PublishedVersion: 1,
		}
		beforeEnqueue := queueSnapshot()
		if id, err := store.EnqueueFunctionJob(trigCtx, deadJob, denyResult); !errors.Is(err, deniedResult) || id != "" {
			t.Fatalf("revoked enqueue returned an uncommitted identity: %v", err)
		}
		if queueSnapshot() != beforeEnqueue {
			t.Fatal("revoked enqueue changed the persisted queue")
		}
		deadID, err := store.EnqueueFunctionJob(trigCtx, deadJob, allow)
		if err != nil {
			t.Fatal(err)
		}
		dlqClaims, err := store.ClaimFunctionJobs(trigCtx, 5, 30*time.Second, allow)
		if err != nil || len(dlqClaims) != 1 || dlqClaims[0].JobID != deadID {
			t.Fatalf("expected to claim dlq job %s, got %+v err=%v", deadID, dlqClaims, err)
		}
		if err := store.FinishFunctionJob(trigCtx, deadID, dlqClaims[0].LeaseToken, database.DeliveryOutcome{Status: "dead", Code: "consumer_error"}, allow); err != nil {
			t.Fatal(err)
		}
		if jobs, err := store.ListDeadLetterFunctionJobs(trigCtx, 10, denyResult); !errors.Is(err, deniedResult) || len(jobs) != 0 {
			t.Fatalf("revoked dead-letter read exposed %d jobs: %v", len(jobs), err)
		}
		deadList, err := store.ListDeadLetterFunctionJobs(trigCtx, 10, allow)
		if err != nil || len(deadList) != 1 || deadList[0].JobID != deadID {
			t.Fatalf("expected dead-letter job %s, got %+v err=%v", deadID, deadList, err)
		}
		if err := store.RequeueDeadLetterFunctionJob(trigCtx, deadID, allow); err != nil {
			t.Fatal(err)
		}
		ns, _ := database.Names(alpha)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_function_jobs" SET finished_at=pg_catalog.clock_timestamp()-interval '10 days' WHERE job_id=$1`, vipJob.JobID); err != nil {
			t.Fatal(err)
		}
		beforeReclaim := queueSnapshot()
		if result, err := store.ReclaimFunctionJobs(trigCtx, 7, 100, denyResult); !errors.Is(err, deniedResult) || result != (database.FunctionJobReclaimResult{}) {
			t.Fatalf("revoked reclaim returned uncommitted counts: %+v %v", result, err)
		}
		if queueSnapshot() != beforeReclaim {
			t.Fatal("revoked reclaim changed persisted jobs")
		}
		reclaimed, err := store.ReclaimFunctionJobs(trigCtx, 7, 100, allow)
		if err != nil || reclaimed.CompletedDeleted < 1 {
			t.Fatalf("expected completed job reclaim >= 1, got %+v err=%v", reclaimed, err)
		}
	})

	t.Run("durable_workflows_approvals_and_deterministic_replay", func(t *testing.T) {
		def := database.WorkflowDefinition{
			WorkflowName: "order_approval",
			Version:      1,
			Enabled:      true,
			Steps: []database.WorkflowStepSpec{
				{Name: "prepare", Kind: "function", FunctionName: "wf_prepare", PublishedVersion: 1},
				{Name: "manager_approve", Kind: "approval"},
				{Name: "finalize", Kind: "function", FunctionName: "wf_finalize", PublishedVersion: 1},
			},
		}
		if err := store.SaveWorkflowDefinition(trigCtx, def, allow); err != nil {
			t.Fatalf("save workflow def: %v", err)
		}
		if got, err := store.GetWorkflowDefinition(trigCtx, def.WorkflowName, def.Version, denyResult); !errors.Is(err, deniedResult) || !reflect.DeepEqual(got, database.WorkflowDefinition{}) {
			t.Fatalf("revoked workflow definition read returned data: %v", err)
		}
		otherWorkflowCtx := project.WithCaller(ctx, beta, database.FunctionTriggerPrincipal)
		if got, err := store.GetWorkflowDefinition(otherWorkflowCtx, def.WorkflowName, def.Version, allow); !errors.Is(err, database.ErrConflict) || !reflect.DeepEqual(got, database.WorkflowDefinition{}) {
			t.Fatalf("cross-project workflow definition read returned data: %v", err)
		}
		if got, err := store.GetWorkflowDefinition(trigCtx, def.WorkflowName, def.Version, allow); err != nil || !reflect.DeepEqual(got, def) {
			t.Fatalf("authorized workflow definition unavailable: %v", err)
		}
		run1, err := store.StartWorkflowRun(trigCtx, "order_approval", 1, "operator:alice", "wf-run-idem-1", json.RawMessage(`{"order":"ord-1"}`), allow)
		if err != nil {
			t.Fatalf("start workflow run: %v", err)
		}
		run1Dup, err := store.StartWorkflowRun(trigCtx, "order_approval", 1, "operator:alice", "wf-run-idem-1", json.RawMessage(`{"order":"ord-1"}`), allow)
		if err != nil || run1Dup.RunID != run1.RunID {
			t.Fatalf("workflow start idempotency failed: %s vs %s err=%v", run1.RunID, run1Dup.RunID, err)
		}
		if err := store.RecordWorkflowStepResult(trigCtx, run1.RunID, 0, "prepare", "function", "completed", run1.Input, json.RawMessage(`{"prepared":true}`), "running", allow); err != nil {
			t.Fatal(err)
		}
		appr, err := store.RequestWorkflowApproval(trigCtx, run1.RunID, 1, "manager_approve", allow)
		if err != nil || appr.Decision != "pending" {
			t.Fatalf("request approval: %+v err=%v", appr, err)
		}
		// Self-approval MUST fail closed!
		if _, err := store.DecideWorkflowApproval(trigCtx, appr.ApprovalID, "operator:alice", "approved", "self", allow); !errors.Is(err, database.ErrApprovalConflict) {
			t.Fatalf("expected ErrApprovalConflict for self-approval, got %v", err)
		}
		// Distinct approver succeeds and transitions run back to running at step 2.
		decided, err := store.DecideWorkflowApproval(trigCtx, appr.ApprovalID, "operator:bob", "approved", "verified", allow)
		if err != nil || decided.Decision != "approved" || decided.Approver != "operator:bob" {
			t.Fatalf("distinct approval failed: %+v err=%v", decided, err)
		}
		// Double-decision fails closed.
		if _, err := store.DecideWorkflowApproval(trigCtx, appr.ApprovalID, "operator:carol", "rejected", "late", allow); !errors.Is(err, database.ErrApprovalConflict) {
			t.Fatalf("expected ErrApprovalConflict on double decision, got %v", err)
		}
		// Simulate step 2 failure -> ResetFailedWorkflowRunForReplay preserves step 0 & 1 ledger entries.
		if err := store.RecordWorkflowStepResult(trigCtx, run1.RunID, 2, "finalize", "function", "failed", json.RawMessage(`{}`), nil, "failed", allow); err != nil {
			t.Fatal(err)
		}
		if err := store.ResetFailedWorkflowRunForReplay(trigCtx, run1.RunID, allow); err != nil {
			t.Fatal(err)
		}
		reloaded, steps, err := store.GetWorkflowRun(trigCtx, run1.RunID, allow)
		if err != nil || reloaded.State != "running" || len(steps) != 3 || steps[0].State != "completed" || steps[1].State != "completed" {
			t.Fatalf("unexpected replay ledger state: run=%+v steps=%+v err=%v", reloaded, steps, err)
		}
		if err := store.RecordWorkflowStepResult(trigCtx, run1.RunID, 2, "finalize", "function", "completed", json.RawMessage(`{}`), json.RawMessage(`{"done":true}`), "completed", allow); err != nil {
			t.Fatal(err)
		}
		finalRun, finalSteps, err := store.GetWorkflowRun(trigCtx, run1.RunID, allow)
		if err != nil || finalRun.State != "completed" {
			t.Fatalf("expected completed workflow run, got %+v err=%v", finalRun, err)
		}
		// Late or repeated outcomes for a completed step must leave both
		// the immutable ledger and the parent run exactly as committed.
		for _, state := range []string{"failed", "completed"} {
			if err := store.RecordWorkflowStepResult(trigCtx, run1.RunID, 0, "prepare", "function", state, run1.Input, json.RawMessage(`{"late":true}`), "running", allow); err != nil {
				t.Fatal(err)
			}
			gotRun, gotSteps, err := store.GetWorkflowRun(trigCtx, run1.RunID, allow)
			if err != nil || !reflect.DeepEqual(gotRun, finalRun) || !reflect.DeepEqual(gotSteps, finalSteps) {
				t.Fatalf("late %s result changed completed workflow: %v", state, err)
			}
		}
	})
}
