"use client";

import { useState } from "react";
import { AdminDialog, AdminProgress } from "../components/admin-dialog";
import { curlCommandForFunction, diffSourceLines } from "../lib/function-studio";

export type PublishedVersionRecord = {
  version: number;
  method: string;
  source: string;
  digest: string;
  database_grants?: string;
};

export function FunctionPublicationPanel({
  project,
  name,
  draftSource,
  savedVersion,
  activePublication,
  publishedAt,
  isPublic,
  route,
  publishedVersions,
  busy,
  onCopy,
  onRollback,
  onDelete,
  onLoadToEditor,
}: {
  project: string;
  name: string;
  draftSource: string;
  savedVersion: number;
  activePublication?: number;
  publishedAt?: string;
  isPublic: boolean;
  route: string;
  publishedVersions?: Record<string, PublishedVersionRecord>;
  busy: boolean;
  onCopy: (text: string, successLabel: string) => void;
  onRollback: (version: number) => Promise<void>;
  onDelete: () => Promise<void>;
  onLoadToEditor: (source: string, version: number) => void;
}) {
  const [inspectVersion, setInspectVersion] = useState<PublishedVersionRecord | null>(null);
  const [compareVersion, setCompareVersion] = useState<PublishedVersionRecord | null>(null);
  const [rollbackTarget, setRollbackTarget] = useState<PublishedVersionRecord | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [showActiveDiff, setShowActiveDiff] = useState(false);

  const versions = Object.values(publishedVersions ?? {}).sort((a, b) => b.version - a.version);
  const activeRecord = activePublication ? publishedVersions?.[String(activePublication)] : undefined;
  const activeDiff = activeRecord ? diffSourceLines(activeRecord.source, draftSource) : [];
  const hasDraftDiff = activeDiff.some(line => line.kind !== "same");
  const curlSnippet = route && activeRecord ? curlCommandForFunction(route, activeRecord.method) : "";

  return (
    <div className="function-publication-workspace">
      <section className="section">
        <div className="section-heading">
          <div>
            <h2>Current publication</h2>
            <p className="muted">The published source, method and database scope are pinned independently of the editable draft. A new publication never overwrites an existing version.</p>
          </div>
          {activeRecord && (
            <button type="button" className="secondary" onClick={() => setShowActiveDiff(value => !value)}>
              {showActiveDiff ? "Hide draft diff" : hasDraftDiff ? "Compare draft vs live" : "Draft matches live"}
            </button>
          )}
        </div>
        {publishedAt ? (
          <>
            <div className="table-wrap">
              <table>
                <tbody>
                  <tr><th scope="row">Last published</th><td><time dateTime={publishedAt}>{new Date(publishedAt).toLocaleString()}</time></td></tr>
                  <tr><th scope="row">Current saved source version</th><td>{savedVersion}</td></tr>
                  <tr><th scope="row">Active published version</th><td>{activePublication ?? "—"}</td></tr>
                  <tr><th scope="row">Published method</th><td>{activeRecord?.method ?? "—"}</td></tr>
                  <tr><th scope="row">Artifact digest</th><td><code>{activeRecord?.digest ? activeRecord.digest.slice(0, 24) + "…" : "—"}</code></td></tr>
                  <tr><th scope="row">Configured visibility</th><td>{isPublic ? "Public" : "Private"}</td></tr>
                  <tr>
                    <th scope="row">Route</th>
                    <td>
                      <code>{route}</code>{" "}
                      <button type="button" className="secondary" onClick={() => onCopy(route, "URL copied")}>Copy URL</button>
                      {curlSnippet && <>{" "}<button type="button" className="secondary" onClick={() => onCopy(curlSnippet, "curl command copied")}>Copy curl</button></>}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            {curlSnippet && (
              <details className="studio-curl-details">
                <summary>HTTP invocation example (curl)</summary>
                <pre>{curlSnippet}</pre>
              </details>
            )}
          </>
        ) : (
          <div className="empty-panel">No publication recorded. Publish from the editor when ready.</div>
        )}
        {showActiveDiff && activeRecord && (
          <div className="studio-diff-panel" aria-label="Draft versus active publication diff">
            <div className="section-heading">
              <strong>Diff: published v{activeRecord.version} → current editor draft</strong>
              <span className="muted">{hasDraftDiff ? "Changes detected" : "Identical source"}</span>
            </div>
            <pre className="studio-diff-code">
              {activeDiff.map((entry, idx) => (
                <div key={idx} className={"studio-diff-line is-" + entry.kind}>
                  <span className="studio-diff-gutter">{entry.kind === "add" ? "+" : entry.kind === "remove" ? "-" : " "}</span>
                  <span>{entry.line || " "}</span>
                </div>
              ))}
            </pre>
          </div>
        )}
      </section>

      <section className="section">
        <div className="section-heading">
          <div>
            <h2>Published version history</h2>
            <p className="muted">Immutable pinned snapshots ({versions.length} retained). Roll back atomically to any verified prior version without modifying the editable draft.</p>
          </div>
        </div>
        {!versions.length ? (
          <div className="empty-panel">No immutable versions have been published yet.</div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Version</th>
                  <th scope="col">Status</th>
                  <th scope="col">Method</th>
                  <th scope="col">Digest</th>
                  <th scope="col">Pinned DB grants</th>
                  <th scope="col">Actions</th>
                </tr>
              </thead>
              <tbody>
                {versions.map(record => {
                  const isActive = record.version === activePublication;
                  const grants = (record.database_grants ?? "").split("\n").filter(Boolean);
                  return (
                    <tr key={record.version}>
                      <td><strong>v{record.version}</strong></td>
                      <td><span className={"status-pill " + (isActive ? "is-success" : "is-inactive")}>{isActive ? "Active" : "Archived"}</span></td>
                      <td><code>{record.method}</code></td>
                      <td><code title={record.digest}>{record.digest.slice(0, 18)}…</code></td>
                      <td>{grants.length ? grants.length + " grant(s)" : "None"}</td>
                      <td>
                        <div className="lifecycle-actions">
                          <button type="button" className="secondary" onClick={() => setInspectVersion(record)}>Inspect</button>
                          <button type="button" className="secondary" onClick={() => setCompareVersion(record)}>Diff draft</button>
                          <button type="button" className="secondary" disabled={busy} onClick={() => onLoadToEditor(record.source, record.version)}>Load to editor</button>
                          {!isActive && (
                            <button type="button" disabled={busy} onClick={() => setRollbackTarget(record)}>Roll back</button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="section studio-danger-zone">
        <div className="section-heading">
          <div>
            <h2>Danger zone</h2>
            <p className="muted">Delete this function draft permanently from project <code>{project}</code>. Disable public visibility in Settings before deleting.</p>
          </div>
          <button type="button" className="danger" disabled={busy || isPublic} onClick={() => setDeleteOpen(true)}>Delete function</button>
        </div>
        {isPublic && <p className="muted">Public route visibility is currently enabled. Switch to private in Settings before deleting.</p>}
      </section>

      {inspectVersion && (
        <AdminDialog title={`Published version v${inspectVersion.version}`} scope={`${project} · ${name}`} onClose={() => setInspectVersion(null)}>
          <p className="muted">Method: <code>{inspectVersion.method}</code> · Digest: <code>{inspectVersion.digest}</code></p>
          {inspectVersion.database_grants && (
            <p className="muted">Pinned DB grants: <code>{inspectVersion.database_grants.split("\n").join(", ")}</code></p>
          )}
          <pre className="studio-source-preview">{inspectVersion.source}</pre>
          <div className="lifecycle-actions">
            <button type="button" className="secondary" onClick={() => onCopy(inspectVersion.source, `v${inspectVersion.version} source copied`)}>Copy source</button>
            <button type="button" className="secondary" onClick={() => { onLoadToEditor(inspectVersion.source, inspectVersion.version); setInspectVersion(null); }}>Load into editor</button>
          </div>
        </AdminDialog>
      )}

      {compareVersion && (
        <AdminDialog title={`Diff v${compareVersion.version} → current draft`} scope={`${project} · ${name}`} onClose={() => setCompareVersion(null)}>
          <pre className="studio-diff-code">
            {diffSourceLines(compareVersion.source, draftSource).map((entry, idx) => (
              <div key={idx} className={"studio-diff-line is-" + entry.kind}>
                <span className="studio-diff-gutter">{entry.kind === "add" ? "+" : entry.kind === "remove" ? "-" : " "}</span>
                <span>{entry.line || " "}</span>
              </div>
            ))}
          </pre>
        </AdminDialog>
      )}

      {rollbackTarget && (
        <AdminDialog title={`Roll back to version ${rollbackTarget.version}`} scope={`${project} · ${name}`} busy={busy} onClose={() => setRollbackTarget(null)}>
          <p>Atomically switch the active published version pointer from <strong>v{activePublication ?? "—"}</strong> to immutable snapshot <strong>v{rollbackTarget.version}</strong> (<code>{rollbackTarget.method}</code>)?</p>
          <p className="muted">The host verifies the stored SHA-256 digest and HTTP method contract before switching traffic. Your editable draft source is preserved.</p>
          <div className="lifecycle-actions">
            <button type="button" disabled={busy} onClick={() => { void onRollback(rollbackTarget.version).then(() => setRollbackTarget(null)); }}>Confirm rollback</button>
            <button type="button" className="secondary" disabled={busy} onClick={() => setRollbackTarget(null)}>Cancel</button>
          </div>
          {busy && <AdminProgress label="Rolling back active publication…" />}
        </AdminDialog>
      )}

      {deleteOpen && (
        <AdminDialog title={`Delete function ${name}`} scope={`${project} · ${name}`} busy={busy} onClose={() => setDeleteOpen(false)}>
          <p>Permanently remove function <strong>{name}</strong> and its retained publication snapshots from project <code>{project}</code>? This cannot be undone.</p>
          <div className="lifecycle-actions">
            <button type="button" className="danger" disabled={busy} onClick={() => { void onDelete().then(() => setDeleteOpen(false)); }}>Confirm delete</button>
            <button type="button" className="secondary" disabled={busy} onClick={() => setDeleteOpen(false)}>Cancel</button>
          </div>
          {busy && <AdminProgress label="Deleting function…" />}
        </AdminDialog>
      )}
    </div>
  );
}
