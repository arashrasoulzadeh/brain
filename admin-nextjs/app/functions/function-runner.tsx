"use client";

import { useEffect, useRef, useState } from "react";
import { adminHeaders, readAdminSession, projectAdminURL, ADMIN_SESSION_CHANGED } from "../lib/admin-api";
import { functionInput, functionNameError } from "../lib/function-studio";
import { AdminProgress } from "../components/admin-dialog";

type RunTimings = {
  compile_ms?: number;
  evaluate_ms?: number;
  invoke_ms?: number;
};

type RunResult = {
  status: "success" | "error";
  message: string;
  source: string;
  input: string;
  durationMs?: number;
  requestId?: string;
  timings?: RunTimings;
  databaseTransaction?: unknown;
  ranAt: string;
};

type SavedFixture = {
  name: string;
  input: string;
};

const BUILTIN_PRESETS: readonly SavedFixture[] = [
  { name: "Empty object", input: "{}" },
  { name: "Sample payload", input: '{\n  "action": "ping",\n  "value": 42\n}' },
  { name: "Array input", input: '[\n  { "id": 1, "name": "alpha" }\n]' },
];

function fixtureStorageKey(project: string, name: string): string {
  return `brain.studio.fixtures:${project}:${name}`;
}

function loadSavedFixtures(project: string, name: string): SavedFixture[] {
  if (typeof window === "undefined" || !project || !name) return [];
  try {
    const raw = window.localStorage.getItem(fixtureStorageKey(project, name));
    if (!raw) return [];
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is SavedFixture => Boolean(item && typeof item === "object" && typeof (item as SavedFixture).name === "string" && typeof (item as SavedFixture).input === "string")).slice(0, 12);
  } catch {
    return [];
  }
}

function persistSavedFixtures(project: string, name: string, items: SavedFixture[]) {
  if (typeof window === "undefined" || !project || !name) return;
  try {
    window.localStorage.setItem(fixtureStorageKey(project, name), JSON.stringify(items.slice(0, 12)));
  } catch {
    // Ignore storage quota / private-browsing failures.
  }
}

export function FunctionRunner({ project, name, source, disabled = false, onComplete }: {
  project: string; name: string; source: string; disabled?: boolean; onComplete?: () => void;
}) {
  const [input, setInput] = useState("{}");
  const [result, setResult] = useState<RunResult>();
  const [history, setHistory] = useState<RunResult[]>([]);
  const [fixtures, setFixtures] = useState<SavedFixture[]>([]);
  const [fixtureName, setFixtureName] = useState("");
  const [fixtureNotice, setFixtureNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);

  useEffect(() => {
    setFixtures(loadSavedFixtures(project, name));
  }, [project, name]);

  useEffect(() => {
    const clear = () => { pending.current?.abort(); pending.current = null; setBusy(false); setResult(undefined); setHistory([]); };
    window.addEventListener(ADMIN_SESSION_CHANGED, clear);
    return () => { window.removeEventListener(ADMIN_SESSION_CHANGED, clear); pending.current?.abort(); pending.current = null; };
  }, [project, name]);

  function formatInputJSON() {
    setFixtureNotice("");
    try {
      const parsed = functionInput(input);
      setInput(JSON.stringify(parsed, null, 2));
    } catch (reason) {
      setFixtureNotice(reason instanceof Error ? reason.message : String(reason));
    }
  }

  function saveCurrentFixture() {
    const label = fixtureName.trim();
    if (!label) {
      setFixtureNotice("Enter a fixture name to save.");
      return;
    }
    try {
      functionInput(input);
    } catch (reason) {
      setFixtureNotice(reason instanceof Error ? reason.message : String(reason));
      return;
    }
    const next = [{ name: label, input }, ...fixtures.filter(item => item.name !== label)].slice(0, 12);
    setFixtures(next);
    persistSavedFixtures(project, name, next);
    setFixtureName("");
    setFixtureNotice(`Saved fixture "${label}".`);
  }

  function removeFixture(label: string) {
    const next = fixtures.filter(item => item.name !== label);
    setFixtures(next);
    persistSavedFixtures(project, name, next);
    setFixtureNotice(`Removed fixture "${label}".`);
  }

  async function run() {
    if (pending.current || disabled) return;
    const token = readAdminSession();
    const snapshot = { source, input };
    let payload: unknown;
    try {
      if (!token || !project) throw new Error("Select an active project and sign in.");
      const error = functionNameError(name);
      if (error) throw new Error(error);
      if (!source.trim()) throw new Error("Function source is required.");
      payload = functionInput(input);
    } catch (reason) {
      const failed: RunResult = { status: "error", message: String(reason instanceof Error ? reason.message : reason), ...snapshot, ranAt: new Date().toISOString() };
      setResult(failed);
      return;
    }
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true); setResult(undefined); setFixtureNotice("");
    const started = performance.now();
    const current = () => !controller.signal.aborted && readAdminSession() === token;
    try {
      const response = await fetch(projectAdminURL(project, "functions"), {
        method: "POST", headers: adminHeaders(token, { "content-type": "application/json" }), signal: controller.signal,
        body: JSON.stringify({ operation: "functions.run", project_id: project, name: name.trim(), source, input: payload }),
      });
      const body = await response.text();
      if (!current()) return;
      if (!response.ok) throw new Error(body || "Execution failed (" + response.status + ").");
      const data = JSON.parse(body) as {
        valid?: boolean;
        result?: unknown;
        request_id?: string;
        duration_ms?: number;
        timings?: RunTimings;
        database_transaction?: unknown;
      };
      if (data.valid !== true || !Object.prototype.hasOwnProperty.call(data, "result")) throw new Error("Unexpected execution response.");
      const entry: RunResult = {
        status: "success",
        message: JSON.stringify(data.result, null, 2) ?? "null",
        durationMs: typeof data.duration_ms === "number" ? data.duration_ms : Math.round(performance.now() - started),
        requestId: data.request_id,
        timings: data.timings,
        databaseTransaction: data.database_transaction,
        ranAt: new Date().toISOString(),
        ...snapshot,
      };
      setResult(entry);
      setHistory(prev => [entry, ...prev].slice(0, 5));
    } catch (reason) {
      if (current()) {
        const failed: RunResult = {
          status: "error",
          message: reason instanceof Error ? reason.message : String(reason),
          durationMs: Math.round(performance.now() - started),
          ranAt: new Date().toISOString(),
          ...snapshot,
        };
        setResult(failed);
        setHistory(prev => [failed, ...prev].slice(0, 5));
      }
    } finally {
      if (pending.current === controller) {
        pending.current = null;
        if (current()) { setBusy(false); onComplete?.(); }
      }
    }
  }

  return <section className="section function-runner" aria-label="Sandbox execution">
    <div className="section-heading">
      <h2>Sandbox execution</h2>
      <div className="function-catalog-actions">
        <button type="button" className="secondary" disabled={busy || disabled} onClick={formatInputJSON}>Format JSON</button>
        <button type="button" disabled={busy || disabled || !project} onClick={() => void run()}>Run test</button>
      </div>
    </div>
    <p className="muted">Runs the current source with JSON input using your operator authorization. It does not publish or save source; execution may create logs. This is not a public caller test.</p>
    <div className="studio-fixture-bar" role="group" aria-label="Test input fixtures">
      {BUILTIN_PRESETS.map(preset => (
        <button key={preset.name} type="button" className="secondary" disabled={busy || disabled} onClick={() => { setInput(preset.input); setFixtureNotice(""); }}>{preset.name}</button>
      ))}
      {fixtures.map(item => (
        <span key={item.name} className="studio-saved-fixture">
          <button type="button" className="secondary" disabled={busy || disabled} onClick={() => { setInput(item.input); setFixtureNotice(""); }}>{item.name}</button>
          <button type="button" className="secondary" aria-label={"Delete fixture " + item.name} disabled={busy || disabled} onClick={() => removeFixture(item.name)}>×</button>
        </span>
      ))}
      {name.trim() && (
        <span className="studio-fixture-save">
          <input aria-label="Fixture name" placeholder="Save fixture as…" value={fixtureName} disabled={busy || disabled} onChange={event => setFixtureName(event.target.value)} />
          <button type="button" className="secondary" disabled={busy || disabled || !fixtureName.trim()} onClick={saveCurrentFixture}>Save fixture</button>
        </span>
      )}
    </div>
    {fixtureNotice && <p className="muted" role="status">{fixtureNotice}</p>}
    <div className="function-runner-grid">
      <label>JSON input<textarea rows={10} value={input} disabled={busy || disabled} onChange={event => setInput(event.target.value)} spellCheck={false} /></label>
      <div className="function-runner-result" aria-live="polite">
        <div className="section-heading">
          <h3>Execution result</h3>
          {result && <button type="button" className="secondary" onClick={() => { if (navigator.clipboard) void navigator.clipboard.writeText(result.message).then(() => setFixtureNotice("Output copied."), () => setFixtureNotice("Clipboard unavailable.")); else setFixtureNotice("Clipboard unavailable."); }}>Copy output</button>}
        </div>
        {busy ? <AdminProgress label="Executing in sandbox…" /> : result ? <>
          {(result.source !== source || result.input !== input) && <p className="muted">Result is from a previous source or input.</p>}
          <p role={result.status === "error" ? "alert" : "status"}>{result.status === "success" ? "Execution succeeded" : "Execution failed"}</p>
          {(result.durationMs !== undefined || result.requestId || result.timings) && (
            <div className="studio-run-telemetry">
              {result.durationMs !== undefined && <span>Total: <strong>{result.durationMs} ms</strong></span>}
              {result.timings?.compile_ms !== undefined && <span>Compile: {result.timings.compile_ms.toFixed(1)} ms</span>}
              {result.timings?.evaluate_ms !== undefined && <span>Eval: {result.timings.evaluate_ms.toFixed(1)} ms</span>}
              {result.timings?.invoke_ms !== undefined && <span>Invoke: {result.timings.invoke_ms.toFixed(1)} ms</span>}
              {result.requestId && <span>ID: <code>{result.requestId}</code></span>}
            </div>
          )}
          <pre>{result.message}</pre>
          {result.databaseTransaction !== undefined && (
            <details className="studio-tx-receipt">
              <summary>Staged database transaction receipt</summary>
              <pre>{JSON.stringify(result.databaseTransaction, null, 2)}</pre>
            </details>
          )}
        </> : <p className="muted">Run a test to view its response.</p>}
      </div>
    </div>
    {history.length > 1 && (
      <div className="studio-run-history">
        <small className="muted">Recent session runs (click to load input)</small>
        <div className="lifecycle-actions">
          {history.map((item, idx) => (
            <button key={item.ranAt + idx} type="button" className="secondary" disabled={busy || disabled} onClick={() => setInput(item.input)}>
              <span className={"status-pill " + (item.status === "success" ? "is-success" : "is-inactive")}>{item.status}</span>
              {" "}{item.durationMs !== undefined ? `${item.durationMs} ms` : ""} · {new Date(item.ranAt).toLocaleTimeString()}
            </button>
          ))}
        </div>
      </div>
    )}
  </section>;
}
