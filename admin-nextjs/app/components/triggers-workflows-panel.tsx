"use client";
import { useCallback, useEffect, useState } from "react";
import { readAdminSession } from "../lib/admin-api";
import { dispatchProjectRouter } from "../lib/router-api";
import { AdminDialog, AdminProgress } from "./admin-dialog";

type SubTab = "schedules" | "triggers" | "jobs" | "workflows";

type ScheduleItem = {
  schedule_id: string;
  function_name: string;
  published_version: number;
  cron_expr: string;
  enabled: boolean;
  next_run_at?: string;
  last_run_at?: string;
};

type RecordTriggerItem = {
  trigger_id: string;
  table_name: string;
  operations: string[];
  filter?: Record<string, unknown>;
  function_name: string;
  published_version: number;
  enabled: boolean;
  max_fanout: number;
};

type DeadLetterJob = {
  job_id: string;
  trigger_kind: string;
  trigger_id: string;
  function_name: string;
  published_version: number;
  attempts: number;
  failure_code?: string;
};

type WorkflowRunItem = {
  run_id: string;
  workflow_name: string;
  workflow_version: number;
  requester: string;
  state: string;
  current_step: number;
  error_code?: string;
};

type WorkflowApprovalItem = {
  approval_id: string;
  run_id: string;
  step_index: number;
  requester: string;
  approver?: string;
  decision: string;
  reason?: string;
};

export function TriggersWorkflowsPanel({
  projectID,
  functionName,
  publishedVersion,
}: {
  projectID: string;
  functionName?: string;
  publishedVersion?: number;
}) {
  const [subTab, setSubTab] = useState<SubTab>("schedules");
  const [schedules, setSchedules] = useState<ScheduleItem[]>([]);
  const [triggers, setTriggers] = useState<RecordTriggerItem[]>([]);
  const [deadJobs, setDeadJobs] = useState<DeadLetterJob[]>([]);
  const [runs, setRuns] = useState<WorkflowRunItem[]>([]);
  const [approvals, setApprovals] = useState<WorkflowApprovalItem[]>([]);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");

  // Schedule form state
  const [schedID, setSchedID] = useState("");
  const [schedFn, setSchedFn] = useState(functionName ?? "");
  const [schedVer, setSchedVer] = useState(String(publishedVersion ?? 1));
  const [schedCron, setSchedCron] = useState("*/5 * * * *");

  // Record trigger form state
  const [trigID, setTrigID] = useState("");
  const [trigTable, setTrigTable] = useState("");
  const [trigOps, setTrigOps] = useState("insert,update");
  const [trigFilter, setTrigFilter] = useState("{}");
  const [trigFn, setTrigFn] = useState(functionName ?? "");
  const [trigVer, setTrigVer] = useState(String(publishedVersion ?? 1));

  // Approval dialog state
  const [approvalTarget, setApprovalTarget] = useState<{ item: WorkflowApprovalItem; decision: "approved" | "rejected" } | null>(null);
  const [approvalReason, setApprovalReason] = useState("");
  const [confirmed, setConfirmed] = useState(false);

  const load = useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      const token = readAdminSession();
      if (subTab === "schedules") {
        const res = await dispatchProjectRouter<{ schedules: ScheduleItem[] }>(token, projectID, "project.functions.schedules.list", { limit: 50 });
        const all = res?.schedules ?? [];
        setSchedules(functionName ? all.filter(item => item.function_name === functionName) : all);
      } else if (subTab === "triggers") {
        const res = await dispatchProjectRouter<{ triggers: RecordTriggerItem[] }>(token, projectID, "project.functions.triggers.list", { limit: 50 });
        const all = res?.triggers ?? [];
        setTriggers(functionName ? all.filter(item => item.function_name === functionName) : all);
      } else if (subTab === "jobs") {
        const res = await dispatchProjectRouter<{ jobs: DeadLetterJob[] }>(token, projectID, "project.functions.jobs.dead-letter.list", { limit: 50 });
        const all = res?.jobs ?? [];
        setDeadJobs(functionName ? all.filter(item => item.function_name === functionName) : all);
      } else {
        const [r, a] = await Promise.all([
          dispatchProjectRouter<{ runs: WorkflowRunItem[] }>(token, projectID, "project.workflows.runs.list", { limit: 50 }),
          dispatchProjectRouter<{ approvals: WorkflowApprovalItem[] }>(token, projectID, "project.workflows.approvals.list", { pending_only: false, limit: 50 }),
        ]);
        setRuns(r?.runs ?? []);
        setApprovals(a?.approvals ?? []);
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }, [projectID, subTab, functionName]);

  useEffect(() => {
    void load();
  }, [load]);

  async function saveSchedule() {
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(readAdminSession(), projectID, "project.functions.schedules.upsert", {
        schedule_id: schedID.trim(),
        function_name: schedFn.trim(),
        published_version: Number(schedVer) || 1,
        cron_expr: schedCron.trim(),
        enabled: true,
      });
      setSchedID(""); setSchedFn("");
      setStatus("UTC cron schedule saved.");
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function deleteSchedule(id: string) {
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(readAdminSession(), projectID, "project.functions.schedules.delete", { schedule_id: id }, { confirmed: true });
      setStatus(`Deleted schedule ${id}.`);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function saveTrigger() {
    setBusy(true); setError(""); setStatus("");
    try {
      const ops = trigOps.split(",").map((s) => s.trim()).filter(Boolean);
      const filter = trigFilter.trim() ? (JSON.parse(trigFilter) as Record<string, unknown>) : {};
      await dispatchProjectRouter(readAdminSession(), projectID, "project.functions.triggers.upsert", {
        trigger_id: trigID.trim(),
        table_name: trigTable.trim(),
        operations: ops,
        filter,
        function_name: trigFn.trim(),
        published_version: Number(trigVer) || 1,
        enabled: true,
        max_fanout: 16,
      });
      setTrigID(""); setTrigTable(""); setTrigFn("");
      setStatus("Record-change trigger saved.");
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function deleteTrigger(id: string) {
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(readAdminSession(), projectID, "project.functions.triggers.delete", { trigger_id: id }, { confirmed: true });
      setStatus(`Deleted trigger ${id}.`);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function requeueJob(jobID: string) {
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(readAdminSession(), projectID, "project.functions.jobs.dead-letter.requeue", { job_id: jobID }, { confirmed: true });
      setStatus(`Requeued dead-letter job ${jobID}.`);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function replayRun(runID: string) {
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(readAdminSession(), projectID, "project.workflows.runs.replay", { run_id: runID }, { confirmed: true });
      setStatus(`Reset workflow run ${runID} for deterministic replay.`);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function submitApprovalDecision() {
    if (!approvalTarget || !confirmed) return;
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(
        readAdminSession(), projectID, "project.workflows.approvals.decide",
        {
          approval_id: approvalTarget.item.approval_id,
          decision: approvalTarget.decision,
          reason: approvalReason.trim() || `${approvalTarget.decision} via admin console`,
        },
        { confirmed: true },
      );
      setStatus(`Approval ${approvalTarget.item.approval_id} marked ${approvalTarget.decision}.`);
      setApprovalTarget(null);
      setApprovalReason("");
      setConfirmed(false);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="section" aria-label="Triggers and durable workflows">
      <div className="section-heading">
        <div>
          <h2>Triggers, Durable Jobs & Workflows</h2>
          <p className="muted">Manage UTC cron schedules, filtered record-change triggers, dead-letter jobs, and workflow approvals.</p>
        </div>
        <button type="button" className="secondary" disabled={busy} onClick={() => void load()}>Refresh</button>
      </div>

      <div role="tablist" aria-label="Triggers and workflow views" className="lifecycle-actions">
        {(
          [
            ["schedules", "UTC Schedules"],
            ["triggers", "Record Triggers"],
            ["jobs", "Dead-Letter Jobs"],
            ["workflows", "Workflows & Approvals"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            className={subTab === id ? undefined : "secondary"}
            aria-selected={subTab === id}
            onClick={() => setSubTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {status && <p className="success" role="status">{status}</p>}
      {error && <p role="alert">{error}</p>}
      {busy && <AdminProgress label="Loading triggers and workflows…" />}

      {subTab === "schedules" && (
        <div>
          <form className="admin-operation-form" onSubmit={(e) => { e.preventDefault(); void saveSchedule(); }}>
            <label>Schedule ID *<input required type="text" value={schedID} onChange={(e) => setSchedID(e.target.value)} placeholder="nightly-rollup" /></label>
            <label>Published function *<input required type="text" value={schedFn} onChange={(e) => setSchedFn(e.target.value)} placeholder="rollup" /></label>
            <label>Version<input type="number" min={1} value={schedVer} onChange={(e) => setSchedVer(e.target.value)} /></label>
            <label>UTC Cron *<input required type="text" value={schedCron} onChange={(e) => setSchedCron(e.target.value)} placeholder="*/5 * * * *" /></label>
            <button type="submit" disabled={busy}>Save schedule</button>
          </form>
          {schedules.length > 0 && (
            <table className="admin-table">
              <thead><tr><th>ID</th><th>Function</th><th>Version</th><th>Cron (UTC)</th><th>Next run</th><th>Actions</th></tr></thead>
              <tbody>
                {schedules.map((s) => (
                  <tr key={s.schedule_id}>
                    <td><code>{s.schedule_id}</code></td>
                    <td><code>{s.function_name}</code></td>
                    <td>v{s.published_version}</td>
                    <td><code>{s.cron_expr}</code></td>
                    <td>{s.next_run_at ?? "—"}</td>
                    <td><button type="button" className="secondary" disabled={busy} onClick={() => void deleteSchedule(s.schedule_id)}>Delete</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {subTab === "triggers" && (
        <div>
          <form className="admin-operation-form" onSubmit={(e) => { e.preventDefault(); void saveTrigger(); }}>
            <label>Trigger ID *<input required type="text" value={trigID} onChange={(e) => setTrigID(e.target.value)} placeholder="on-order-insert" /></label>
            <label>Table *<input required type="text" value={trigTable} onChange={(e) => setTrigTable(e.target.value)} placeholder="orders" /></label>
            <label>Operations *<input required type="text" value={trigOps} onChange={(e) => setTrigOps(e.target.value)} placeholder="insert,update" /></label>
            <label>Filter JSON<input type="text" value={trigFilter} onChange={(e) => setTrigFilter(e.target.value)} /></label>
            <label>Function *<input required type="text" value={trigFn} onChange={(e) => setTrigFn(e.target.value)} /></label>
            <label>Version<input type="number" min={1} value={trigVer} onChange={(e) => setTrigVer(e.target.value)} /></label>
            <button type="submit" disabled={busy}>Save trigger</button>
          </form>
          {triggers.length > 0 && (
            <table className="admin-table">
              <thead><tr><th>ID</th><th>Table</th><th>Operations</th><th>Function</th><th>Actions</th></tr></thead>
              <tbody>
                {triggers.map((t) => (
                  <tr key={t.trigger_id}>
                    <td><code>{t.trigger_id}</code></td>
                    <td><code>{t.table_name}</code></td>
                    <td>{t.operations.join(", ")}</td>
                    <td><code>{t.function_name}@v{t.published_version}</code></td>
                    <td><button type="button" className="secondary" disabled={busy} onClick={() => void deleteTrigger(t.trigger_id)}>Delete</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {subTab === "jobs" && (
        <div>
          {deadJobs.length === 0 ? (
            <p className="muted">No dead-letter function jobs.</p>
          ) : (
            <table className="admin-table">
              <thead><tr><th>Job ID</th><th>Kind</th><th>Function</th><th>Attempts</th><th>Failure</th><th>Actions</th></tr></thead>
              <tbody>
                {deadJobs.map((j) => (
                  <tr key={j.job_id}>
                    <td><code>{j.job_id}</code></td>
                    <td>{j.trigger_kind}</td>
                    <td><code>{j.function_name}@v{j.published_version}</code></td>
                    <td>{j.attempts}</td>
                    <td>{j.failure_code ?? "—"}</td>
                    <td><button type="button" disabled={busy} onClick={() => void requeueJob(j.job_id)}>Requeue</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {subTab === "workflows" && (
        <div>
          <h3>Workflow Runs</h3>
          {runs.length === 0 ? (
            <p className="muted">No durable workflow runs recorded.</p>
          ) : (
            <table className="admin-table">
              <thead><tr><th>Run ID</th><th>Workflow</th><th>Requester</th><th>State</th><th>Step</th><th>Actions</th></tr></thead>
              <tbody>
                {runs.map((r) => (
                  <tr key={r.run_id}>
                    <td><code>{r.run_id}</code></td>
                    <td><code>{r.workflow_name}@v{r.workflow_version}</code></td>
                    <td><code>{r.requester}</code></td>
                    <td>{r.state}</td>
                    <td>{r.current_step}</td>
                    <td>
                      {r.state === "failed" && (
                        <button type="button" className="secondary" disabled={busy} onClick={() => void replayRun(r.run_id)}>Replay</button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}

          <h3>Workflow Approvals (Distinct Requester / Approver Enforced)</h3>
          {approvals.length === 0 ? (
            <p className="muted">No workflow approvals recorded.</p>
          ) : (
            <table className="admin-table">
              <thead><tr><th>Approval ID</th><th>Run</th><th>Step</th><th>Requester</th><th>Decision</th><th>Actions</th></tr></thead>
              <tbody>
                {approvals.map((a) => (
                  <tr key={a.approval_id}>
                    <td><code>{a.approval_id}</code></td>
                    <td><code>{a.run_id}</code></td>
                    <td>{a.step_index}</td>
                    <td><code>{a.requester}</code></td>
                    <td>{a.decision}{a.approver ? ` by ${a.approver}` : ""}</td>
                    <td>
                      {a.decision === "pending" && (
                        <div className="lifecycle-actions">
                          <button type="button" disabled={busy} onClick={() => { setApprovalTarget({ item: a, decision: "approved" }); setConfirmed(false); }}>Approve</button>
                          <button type="button" className="secondary" disabled={busy} onClick={() => { setApprovalTarget({ item: a, decision: "rejected" }); setConfirmed(false); }}>Reject</button>
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {approvalTarget && (
        <AdminDialog
          title={approvalTarget.decision === "approved" ? "Approve Workflow Step" : "Reject Workflow Step"}
          scope={projectID}
          busy={busy}
          onClose={() => setApprovalTarget(null)}
        >
          <p>
            Record audited decision <strong>{approvalTarget.decision}</strong> for approval <code>{approvalTarget.item.approval_id}</code> (requester: <code>{approvalTarget.item.requester}</code>).
            The host rejects self-approval if your operator identity matches the requester.
          </p>
          <label>
            Reason
            <input type="text" value={approvalReason} onChange={(e) => setApprovalReason(e.target.value)} placeholder="Audit note" />
          </label>
          <label>
            <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} /> I confirm this workflow approval decision.
          </label>
          <div className="lifecycle-actions">
            <button type="button" disabled={busy || !confirmed} onClick={() => void submitApprovalDecision()}>Confirm {approvalTarget.decision}</button>
            <button type="button" className="secondary" onClick={() => setApprovalTarget(null)}>Cancel</button>
          </div>
        </AdminDialog>
      )}
    </section>
  );
}
