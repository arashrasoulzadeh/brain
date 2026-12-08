"use client";
import { type ReactNode, useCallback, useEffect, useState } from "react";
import { readAdminSession } from "../lib/admin-api";
import type { AdminContribution } from "../lib/admin-registry";
import { dispatchProjectRouter } from "../lib/router-api";
import { AdminDialog, AdminProgress } from "./admin-dialog";

type TabID = "records" | "credentials" | "migrations" | "watches" | "health";

type CredentialGrant = {
  database: string;
  table: string;
  operation: string;
};

type CredentialItem = {
  id: string;
  generation: number;
  scope: CredentialGrant[];
  expires_at: string;
  revoked: boolean;
  active: boolean;
};

type IssuedSecret = {
  id: string;
  generation: number;
  secret: string;
  notice?: string;
};

type MigrationPreview = {
  table: string;
  destructive: boolean;
  dependencies: string[];
  statements: string[];
};

type MigrationAuditEvent = {
  seq: number;
  table: string;
  migration_id: string;
  action: string;
  destructive: boolean;
  operator_id: string;
  outcome: string;
  detail?: string;
  recorded_at: string;
};

type WatchSummary = {
  ticket_digest: string;
  plugin_version: string;
  table_name: string;
  principal: string;
  mode: string;
  schema_revision: number;
  generation: string;
  expires_at: string;
  active: boolean;
};

type WatchHealth = {
  active_count: number;
  expired_count: number;
  public_count: number;
  owner_count: number;
  authenticated_count: number;
  soonest_expiry_seconds: number;
};

type DatabaseHealth = {
  connected: boolean;
  table_count: number;
  active_watches: number;
  pending_jobs: number;
  dead_letter_jobs: number;
  pending_approvals: number;
  incomplete_imports: number;
  verified_imports: number;
  pool_open_conns: number;
  pool_in_use: number;
  pool_idle: number;
  pool_wait_count: number;
  pool_wait_duration_ms: number;
  checked_at: string;
};

type ImportCheckpoint = {
  source: string;
  target: string;
  source_sha256: string;
  source_bytes: number;
  schema_fingerprint: string;
  next_index: number;
  verified: boolean;
};

export function PostgresDatabaseWorkspace({
  contribution,
  children,
}: {
  contribution: AdminContribution;
  children: ReactNode;
}) {
  const [tab, setTab] = useState<TabID>("records");
  const projectID = contribution.projectID;

  return (
    <div className="postgres-database-workspace">
      <div role="tablist" aria-label="PostgreSQL management sections" className="lifecycle-actions">
        {(
          [
            ["records", "Records & Schema"],
            ["credentials", "Credentials"],
            ["migrations", "Migrations & Relationships"],
            ["watches", "Watch Subscriptions"],
            ["health", "Imports & Health"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            className={tab === id ? undefined : "secondary"}
            aria-selected={tab === id}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>
      <div role="tabpanel">
        {tab === "records" && children}
        {tab === "credentials" && <CredentialsTab projectID={projectID} />}
        {tab === "migrations" && <MigrationsTab projectID={projectID} />}
        {tab === "watches" && <WatchesTab projectID={projectID} />}
        {tab === "health" && <ImportsAndHealthTab projectID={projectID} />}
      </div>
    </div>
  );
}

function CredentialsTab({ projectID }: { projectID: string }) {
  const [items, setItems] = useState<CredentialItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [issuedSecret, setIssuedSecret] = useState<IssuedSecret | null>(null);
  const [issueOpen, setIssueOpen] = useState(false);
  const [scopeDatabase, setScopeDatabase] = useState("database");
  const [scopeTable, setScopeTable] = useState("");
  const [scopeOperation, setScopeOperation] = useState("read");
  const [ttlSeconds, setTTLSeconds] = useState("86400");
  const [confirmIssue, setConfirmIssue] = useState(false);
  const [pendingAction, setPendingAction] = useState<{ kind: "rotate" | "revoke"; item: CredentialItem } | null>(null);
  const [confirmAction, setConfirmAction] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const res = await dispatchProjectRouter<{ credentials: CredentialItem[] }>(
        readAdminSession(),
        projectID,
        "project.database.credentials.list",
        { limit: 100 },
      );
      setItems(res?.credentials ?? []);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }, [projectID]);

  useEffect(() => {
    void load();
  }, [load]);

  async function handleIssue() {
    if (!confirmIssue || !scopeTable.trim()) return;
    setLoading(true);
    setError("");
    setStatus("");
    try {
      const res = await dispatchProjectRouter<IssuedSecret>(
        readAdminSession(),
        projectID,
        "project.database.credentials.issue",
        {
          scope: [{ database: scopeDatabase, table: scopeTable.trim(), operation: scopeOperation }],
          ttl_seconds: Number(ttlSeconds) || 86400,
        },
        { confirmed: true },
      );
      setIssuedSecret(res);
      setIssueOpen(false);
      setConfirmIssue(false);
      setScopeTable("");
      setStatus("Server credential issued and audited. Copy the host-only secret now.");
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }

  async function handleConfirmAction() {
    if (!pendingAction || !confirmAction) return;
    setLoading(true);
    setError("");
    setStatus("");
    try {
      if (pendingAction.kind === "rotate") {
        const res = await dispatchProjectRouter<IssuedSecret>(
          readAdminSession(),
          projectID,
          "project.database.credentials.rotate",
          { id: pendingAction.item.id, generation: pendingAction.item.generation, ttl_seconds: 86400 },
          { confirmed: true },
        );
        setIssuedSecret(res);
        setStatus("Credential rotated. Previous secret invalidated immediately.");
      } else {
        await dispatchProjectRouter(
          readAdminSession(),
          projectID,
          "project.database.credentials.revoke",
          { id: pendingAction.item.id },
          { confirmed: true },
        );
        setStatus(`Credential ${pendingAction.item.id} revoked.`);
      }
      setPendingAction(null);
      setConfirmAction(false);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="section">
      <div className="section-heading">
        <div>
          <h2>PostgreSQL Server Credentials</h2>
          <p className="muted">
            Host-only scoped credentials for server-side database execution. Issuance, rotation, and revocation require recent operator authentication and explicit confirmation.
          </p>
        </div>
        <div className="lifecycle-actions">
          <button type="button" className="secondary" disabled={loading} onClick={() => void load()}>Refresh</button>
          <button type="button" disabled={loading} onClick={() => { setIssueOpen(true); setConfirmIssue(false); }}>Issue credential</button>
        </div>
      </div>

      {issuedSecret && (
        <div className="admin-confirmation" role="status">
          <h3>One-time Host Secret (ID: {issuedSecret.id} · Gen {issuedSecret.generation})</h3>
          <p>{issuedSecret.notice ?? "Shown once. Never ship server credentials to browser or mobile clients."}</p>
          <pre><code>{issuedSecret.secret}</code></pre>
          <button type="button" className="secondary" onClick={() => setIssuedSecret(null)}>Dismiss secret</button>
        </div>
      )}

      {status && <p className="success" role="status">{status}</p>}
      {error && <p role="alert">{error}</p>}
      {loading && <AdminProgress label="Loading credentials…" />}

      {!loading && items.length === 0 ? (
        <p className="muted">No server credentials issued for this project.</p>
      ) : (
        <table className="admin-table">
          <thead>
            <tr>
              <th>Credential ID</th>
              <th>Gen</th>
              <th>Status</th>
              <th>Scope</th>
              <th>Expires</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => (
              <tr key={item.id}>
                <td><code>{item.id}</code></td>
                <td>{item.generation}</td>
                <td>{item.revoked ? "Revoked" : item.active ? "Active" : "Expired"}</td>
                <td><code>{item.scope.map((g) => `${g.table}:${g.operation}`).join(", ")}</code></td>
                <td>{item.expires_at}</td>
                <td>
                  <div className="lifecycle-actions">
                    <button
                      type="button"
                      className="secondary"
                      disabled={loading || item.revoked}
                      onClick={() => { setPendingAction({ kind: "rotate", item }); setConfirmAction(false); }}
                    >
                      Rotate
                    </button>
                    <button
                      type="button"
                      className="secondary"
                      disabled={loading || item.revoked}
                      onClick={() => { setPendingAction({ kind: "revoke", item }); setConfirmAction(false); }}
                    >
                      Revoke
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {issueOpen && (
        <AdminDialog title="Issue Scoped Server Credential" scope={projectID} busy={loading} onClose={() => setIssueOpen(false)}>
          <form className="admin-operation-form" onSubmit={(e) => { e.preventDefault(); void handleIssue(); }}>
            <label>
              Database target
              <select value={scopeDatabase} onChange={(e) => setScopeDatabase(e.target.value)}>
                <option value="database">database (PostgreSQL)</option>
                <option value="tables">tables</option>
              </select>
            </label>
            <label>
              Table name *
              <input required type="text" value={scopeTable} onChange={(e) => setScopeTable(e.target.value)} placeholder="e.g. orders" />
            </label>
            <label>
              Operation scope *
              <select value={scopeOperation} onChange={(e) => setScopeOperation(e.target.value)}>
                <option value="read">read</option>
                <option value="insert">insert</option>
                <option value="update">update</option>
                <option value="upsert">upsert</option>
                <option value="delete">delete</option>
                <option value="transaction">transaction</option>
              </select>
            </label>
            <label>
              TTL (seconds)
              <input type="number" min={60} max={2592000} value={ttlSeconds} onChange={(e) => setTTLSeconds(e.target.value)} />
            </label>
            <label>
              <input type="checkbox" checked={confirmIssue} onChange={(e) => setConfirmIssue(e.target.checked)} /> I confirm issuing this audited host-only server credential.
            </label>
            <button type="submit" disabled={loading || !confirmIssue || !scopeTable.trim()}>Issue credential</button>
          </form>
        </AdminDialog>
      )}

      {pendingAction && (
        <AdminDialog
          title={pendingAction.kind === "rotate" ? "Rotate Server Credential" : "Revoke Server Credential"}
          scope={projectID}
          busy={loading}
          onClose={() => setPendingAction(null)}
        >
          <p>
            {pendingAction.kind === "rotate"
              ? `Rotate credential ${pendingAction.item.id} (generation ${pendingAction.item.generation})? The current secret stops working immediately.`
              : `Permanently revoke credential ${pendingAction.item.id}? All server requests using it will fail immediately.`}
          </p>
          <label>
            <input type="checkbox" checked={confirmAction} onChange={(e) => setConfirmAction(e.target.checked)} /> I confirm this audited credential {pendingAction.kind} operation.
          </label>
          <div className="lifecycle-actions">
            <button type="button" disabled={loading || !confirmAction} onClick={() => void handleConfirmAction()}>
              Confirm {pendingAction.kind}
            </button>
            <button type="button" className="secondary" onClick={() => setPendingAction(null)}>Cancel</button>
          </div>
        </AdminDialog>
      )}
    </section>
  );
}

function MigrationsTab({ projectID }: { projectID: string }) {
  const [table, setTable] = useState("");
  const [schemaInfo, setSchemaInfo] = useState<{ schema: unknown; exposure_suspended: boolean; read_exposure?: unknown } | null>(null);
  const [definitionJSON, setDefinitionJSON] = useState(
    JSON.stringify({ id: "mig-1", table: "", expected_version: 1, expected_fingerprint: "", steps: [] }, null, 2),
  );
  const [preview, setPreview] = useState<MigrationPreview | null>(null);
  const [auditEvents, setAuditEvents] = useState<MigrationAuditEvent[]>([]);
  const [backupID, setBackupID] = useState("");
  const [backupDigest, setBackupDigest] = useState("");
  const [republishJSON, setRepublishJSON] = useState(JSON.stringify({ mode: "authenticated", columns: ["id"] }, null, 2));
  const [republishMigrationID, setRepublishMigrationID] = useState("mig-1");
  const [republishVersion, setRepublishVersion] = useState("1");
  const [fingerprint, setFingerprint] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");

  async function inspectSchema() {
    if (!table.trim()) return;
    setBusy(true); setError(""); setStatus("");
    try {
      const [info, audit] = await Promise.all([
        dispatchProjectRouter<{ schema: { fingerprint?: string; schema_version?: string }; exposure_suspended: boolean; read_exposure?: unknown }>(
          readAdminSession(), projectID, "project.database.schema.inspect", { table: table.trim() },
        ),
        dispatchProjectRouter<{ events: MigrationAuditEvent[] }>(
          readAdminSession(), projectID, "project.database.migrations.audit", { table: table.trim(), limit: 50 },
        ).catch(() => ({ events: [] })),
      ]);
      setSchemaInfo(info);
      setAuditEvents(audit.events ?? []);
      if (info?.schema?.fingerprint) setFingerprint(info.schema.fingerprint);
      if (info?.schema?.schema_version) setRepublishVersion(String(info.schema.schema_version));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function runPreview() {
    setBusy(true); setError(""); setStatus("");
    try {
      const def = JSON.parse(definitionJSON) as Record<string, unknown>;
      const res = await dispatchProjectRouter<MigrationPreview>(
        readAdminSession(), projectID, "project.database.migrations.preview", { definition: def },
      );
      setPreview(res);
      setStatus(`Previewed ${res.statements.length} SQL statements (${res.destructive ? "DESTRUCTIVE" : "non-destructive"}).`);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function runMigrationOp(op: "suspend" | "apply" | "rollback" | "republish") {
    if (!confirmed) {
      setError("Check explicit confirmation before executing destructive or exposure-changing migration operations.");
      return;
    }
    setBusy(true); setError(""); setStatus("");
    try {
      if (op === "suspend") {
        await dispatchProjectRouter(readAdminSession(), projectID, "project.database.migrations.suspend", { table: table.trim() }, { confirmed: true });
        setStatus(`Suspended read/write exposure for ${table.trim()}.`);
      } else if (op === "apply") {
        const def = JSON.parse(definitionJSON) as Record<string, unknown>;
        await dispatchProjectRouter(
          readAdminSession(), projectID, "project.database.migrations.apply",
          {
            definition: def,
            mode: "apply",
            backup: { backup_id: backupID.trim(), project_id: projectID, digest: backupDigest.trim(), verified_at: new Date().toISOString() },
          },
          { confirmed: true },
        );
        setStatus("Destructive migration applied and audited.");
      } else if (op === "rollback") {
        await dispatchProjectRouter(
          readAdminSession(), projectID, "project.database.migrations.rollback",
          { table: table.trim(), expected_fingerprint: fingerprint.trim() },
          { confirmed: true },
        );
        setStatus(`Rolled back suspended exposure for ${table.trim()}.`);
      } else {
        await dispatchProjectRouter(
          readAdminSession(), projectID, "project.database.migrations.republish",
          {
            table: table.trim(),
            migration_id: republishMigrationID.trim(),
            expected_version: Number(republishVersion) || 1,
            expected_fingerprint: fingerprint.trim(),
            exposure: JSON.parse(republishJSON),
          },
          { confirmed: true },
        );
        setStatus(`Republished reviewed exposure for ${table.trim()}.`);
      }
      setConfirmed(false);
      if (table.trim()) await inspectSchema();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="section">
      <div className="section-heading">
        <div>
          <h2>Advanced Migrations, Relationships & Constraints</h2>
          <p className="muted">
            Inspect foreign keys, constraints, indexes, and exposure status. Destructive migrations require recent operator auth, suspended exposure, verified backup prerequisite, and reviewed republishing.
          </p>
        </div>
      </div>

      <div className="admin-operation-form">
        <label>
          Target table
          <input type="text" value={table} onChange={(e) => setTable(e.target.value)} placeholder="Table name" />
        </label>
        <div className="lifecycle-actions">
          <button type="button" disabled={busy || !table.trim()} onClick={() => void inspectSchema()}>Inspect schema & relationships</button>
        </div>
      </div>

      {status && <p className="success" role="status">{status}</p>}
      {error && <p role="alert">{error}</p>}
      {busy && <AdminProgress label="Running schema/migration operation…" />}

      {schemaInfo && (
        <div className="section">
          <h3>Schema, Indexes, Constraints & Exposure ({schemaInfo.exposure_suspended ? "EXPOSURE SUSPENDED" : "Active"})</h3>
          <pre><code>{JSON.stringify(schemaInfo, null, 2)}</code></pre>
        </div>
      )}

      <div className="section">
        <h3>Migration Plan, Backup & Reviewed Exposure Controls</h3>
        <div className="admin-operation-form">
          <label className="wide-field">
            Migration definition JSON
            <textarea rows={7} value={definitionJSON} onChange={(e) => setDefinitionJSON(e.target.value)} />
          </label>
          <label>
            Verified backup ID (for destructive apply)
            <input type="text" value={backupID} onChange={(e) => setBackupID(e.target.value)} placeholder="backup-2026-..." />
          </label>
          <label>
            Backup SHA-256 digest
            <input type="text" value={backupDigest} onChange={(e) => setBackupDigest(e.target.value)} placeholder="64-hex digest" />
          </label>
          <label>
            Expected schema fingerprint (for rollback/republish)
            <input type="text" value={fingerprint} onChange={(e) => setFingerprint(e.target.value)} />
          </label>
          <label>
            Republish migration ID / version
            <input type="text" value={republishMigrationID} onChange={(e) => setRepublishMigrationID(e.target.value)} />
          </label>
          <label className="wide-field">
            Reviewed ReadExposure JSON (for republish)
            <textarea rows={4} value={republishJSON} onChange={(e) => setRepublishJSON(e.target.value)} />
          </label>
          <label>
            <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} /> I explicitly confirm executing the selected migration or exposure change.
          </label>
          <div className="lifecycle-actions">
            <button type="button" className="secondary" disabled={busy} onClick={() => void runPreview()}>Preview plan</button>
            <button type="button" className="secondary" disabled={busy || !confirmed || !table.trim()} onClick={() => void runMigrationOp("suspend")}>1. Suspend exposure</button>
            <button type="button" disabled={busy || !confirmed} onClick={() => void runMigrationOp("apply")}>2. Apply migration</button>
            <button type="button" className="secondary" disabled={busy || !confirmed || !table.trim()} onClick={() => void runMigrationOp("rollback")}>Rollback exposure</button>
            <button type="button" disabled={busy || !confirmed || !table.trim()} onClick={() => void runMigrationOp("republish")}>3. Republish reviewed</button>
          </div>
        </div>
      </div>

      {preview && (
        <div className="section">
          <h3>Migration Preview ({preview.destructive ? "Destructive" : "Safe"})</h3>
          {preview.dependencies.length > 0 && <p role="alert">Dependencies: {preview.dependencies.join(", ")}</p>}
          <pre><code>{preview.statements.join(";\n")}</code></pre>
        </div>
      )}

      {auditEvents.length > 0 && (
        <div className="section">
          <h3>Migration Audit Trail</h3>
          <table className="admin-table">
            <thead>
              <tr><th>Seq</th><th>Action</th><th>Migration</th><th>Operator</th><th>Outcome</th><th>Recorded</th></tr>
            </thead>
            <tbody>
              {auditEvents.map((ev) => (
                <tr key={ev.seq}>
                  <td>{ev.seq}</td>
                  <td>{ev.action}</td>
                  <td><code>{ev.migration_id}</code></td>
                  <td>{ev.operator_id}</td>
                  <td>{ev.outcome}</td>
                  <td>{ev.recorded_at}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function WatchesTab({ projectID }: { projectID: string }) {
  const [watches, setWatches] = useState<WatchSummary[]>([]);
  const [health, setHealth] = useState<WatchHealth | null>(null);
  const [tableFilter, setTableFilter] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [revokeTarget, setRevokeTarget] = useState<WatchSummary | null>(null);
  const [confirmed, setConfirmed] = useState(false);

  const load = useCallback(async () => {
    setBusy(true); setError("");
    try {
      const [listRes, healthRes] = await Promise.all([
        dispatchProjectRouter<{ watches: WatchSummary[] }>(
          readAdminSession(), projectID, "project.database.watches.list",
          { ...(tableFilter.trim() ? { table: tableFilter.trim() } : {}), limit: 100 },
        ),
        dispatchProjectRouter<WatchHealth>(readAdminSession(), projectID, "project.database.watches.health", {}),
      ]);
      setWatches(listRes?.watches ?? []);
      setHealth(healthRes ?? null);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }, [projectID, tableFilter]);

  useEffect(() => {
    void load();
  }, [load]);

  async function confirmRevoke() {
    if (!revokeTarget || !confirmed) return;
    setBusy(true); setError(""); setStatus("");
    try {
      await dispatchProjectRouter(
        readAdminSession(), projectID, "project.database.watches.revoke",
        { ticket_digest: revokeTarget.ticket_digest },
        { confirmed: true },
      );
      setStatus(`Watch subscription revoked for ${revokeTarget.table_name} (${revokeTarget.principal}).`);
      setRevokeTarget(null);
      setConfirmed(false);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="section">
      <div className="section-heading">
        <div>
          <h2>Authorized Database Watch Subscriptions</h2>
          <p className="muted">Inspect active realtime database watches, mode health metrics, and revoke subscriptions immediately.</p>
        </div>
        <button type="button" className="secondary" disabled={busy} onClick={() => void load()}>Refresh</button>
      </div>

      {health && (
        <div className="metric-grid">
          <article><span>Active watches</span><strong>{health.active_count}</strong></article>
          <article><span>Expired</span><strong>{health.expired_count}</strong></article>
          <article><span>Public</span><strong>{health.public_count}</strong></article>
          <article><span>Owner-scoped</span><strong>{health.owner_count}</strong></article>
          <article><span>Authenticated</span><strong>{health.authenticated_count}</strong></article>
        </div>
      )}

      <div className="admin-operation-form">
        <label>
          Filter by table
          <input type="text" value={tableFilter} onChange={(e) => setTableFilter(e.target.value)} placeholder="Optional table name" />
        </label>
      </div>

      {status && <p className="success" role="status">{status}</p>}
      {error && <p role="alert">{error}</p>}
      {busy && <AdminProgress label="Loading watch subscriptions…" />}

      {!busy && watches.length === 0 ? (
        <p className="muted">No database watch subscriptions recorded.</p>
      ) : (
        <table className="admin-table">
          <thead>
            <tr><th>Table</th><th>Principal</th><th>Mode</th><th>Schema rev</th><th>Status</th><th>Expires</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {watches.map((w) => (
              <tr key={w.ticket_digest}>
                <td><code>{w.table_name}</code></td>
                <td><code>{w.principal}</code></td>
                <td>{w.mode}</td>
                <td>{w.schema_revision}</td>
                <td>{w.active ? "Active" : "Expired"}</td>
                <td>{w.expires_at}</td>
                <td>
                  <button type="button" className="secondary" disabled={busy} onClick={() => { setRevokeTarget(w); setConfirmed(false); }}>
                    Revoke
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {revokeTarget && (
        <AdminDialog title="Revoke Watch Subscription" scope={projectID} busy={busy} onClose={() => setRevokeTarget(null)}>
          <p>Revoke realtime watch on <code>{revokeTarget.table_name}</code> for <code>{revokeTarget.principal}</code>?</p>
          <label>
            <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} /> I confirm immediate revocation of this database watch.
          </label>
          <div className="lifecycle-actions">
            <button type="button" disabled={busy || !confirmed} onClick={() => void confirmRevoke()}>Confirm revoke</button>
            <button type="button" className="secondary" onClick={() => setRevokeTarget(null)}>Cancel</button>
          </div>
        </AdminDialog>
      )}
    </section>
  );
}

function ImportsAndHealthTab({ projectID }: { projectID: string }) {
  const [health, setHealth] = useState<DatabaseHealth | null>(null);
  const [imports, setImports] = useState<ImportCheckpoint[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setBusy(true); setError("");
    try {
      const [h, imp] = await Promise.all([
        dispatchProjectRouter<DatabaseHealth>(readAdminSession(), projectID, "project.database.health", {}),
        dispatchProjectRouter<{ imports: ImportCheckpoint[] }>(readAdminSession(), projectID, "project.database.imports.list", { limit: 50 }),
      ]);
      setHealth(h ?? null);
      setImports(imp?.imports ?? []);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }, [projectID]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <section className="section">
      <div className="section-heading">
        <div>
          <h2>Database Health & Resumable Imports</h2>
          <p className="muted">Live PostgreSQL pool, watch, durable job, workflow approval, and SQLite-to-PostgreSQL import verification status.</p>
        </div>
        <button type="button" className="secondary" disabled={busy} onClick={() => void load()}>Refresh</button>
      </div>

      {error && <p role="alert">{error}</p>}
      {busy && <AdminProgress label="Loading database health and imports…" />}

      {health && (
        <div className="metric-grid">
          <article><span>Connection</span><strong>{health.connected ? "Healthy" : "Unavailable"}</strong></article>
          <article><span>Tables</span><strong>{health.table_count}</strong></article>
          <article><span>Active watches</span><strong>{health.active_watches}</strong></article>
          <article><span>Dead-letter jobs</span><strong>{health.dead_letter_jobs}</strong></article>
          <article><span>Pending approvals</span><strong>{health.pending_approvals}</strong></article>
          <article><span>Pool open / in-use</span><strong>{health.pool_open_conns} / {health.pool_in_use}</strong></article>
          <article><span>Pool waits</span><strong>{health.pool_wait_count} ({health.pool_wait_duration_ms}ms)</strong></article>
          <article><span>Imports (verified / pending)</span><strong>{health.verified_imports} / {health.incomplete_imports}</strong></article>
        </div>
      )}

      <div className="section">
        <h3>Resumable Import Checkpoints</h3>
        {!busy && imports.length === 0 ? (
          <p className="muted">No SQLite-to-PostgreSQL import checkpoints recorded for this project.</p>
        ) : (
          <table className="admin-table">
            <thead>
              <tr><th>Source</th><th>Target</th><th>Next row</th><th>Bytes</th><th>Status</th><th>Fingerprint</th></tr>
            </thead>
            <tbody>
              {imports.map((item) => (
                <tr key={item.target}>
                  <td><code>{item.source}</code></td>
                  <td><code>{item.target}</code></td>
                  <td>{item.next_index}</td>
                  <td>{item.source_bytes}</td>
                  <td>{item.verified ? "Verified" : "In progress / gated"}</td>
                  <td><code>{item.schema_fingerprint.slice(0, 12)}…</code></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </section>
  );
}
