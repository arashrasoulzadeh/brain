"use client";
import { useEffect, useRef, useState } from "react";
import { readAdminSession } from "../lib/admin-api";
import type { AdminContribution } from "../lib/admin-registry";
import { AdminActionError, adminPageRevision, invokeAdminAction } from "../lib/admin-sdk";
import { AdminInventory } from "./admin-inventory";
import { AdminDialog, AdminProgress } from "./admin-dialog";
import { PluginManageLink } from "./plugin-manage-link";

type Row = { row_index: number; row: Record<string, unknown> };
type Page = { table: string; revision: string; total_rows: number; offset: number; next_offset?: number; rows: Row[] };
type Column = { name: string; types: string[]; present: number; missing: number };
type Schema = { table: string; revision: string; exists: boolean; total_rows: number; columns: Column[]; offset: number; next_offset?: number };
type Edit = { operation: string; table: string; revision?: string; row?: Row; column?: string };

function object(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}
function rowPage(value: unknown, table: string): Page {
  if (!object(value) || value.table !== table || typeof value.revision !== "string" ||
      !Number.isSafeInteger(value.total_rows) || !Number.isSafeInteger(value.offset) ||
      !Array.isArray(value.rows) || !value.rows.every(row => object(row) && Number.isSafeInteger(row.row_index) && object(row.row))) {
    throw new Error("Invalid database row page");
  }
  return value as Page;
}
function schemaPage(value: unknown, table: string): Schema {
  if (!object(value) || value.table !== table || typeof value.revision !== "string" || typeof value.exists !== "boolean" ||
      !Array.isArray(value.columns) || !value.columns.every(column => object(column) && typeof column.name === "string" && Array.isArray(column.types))) {
    throw new Error("Invalid database schema profile");
  }
  return value as Schema;
}
function checkSafeNumbers(value: unknown): void {
  if (typeof value === "number" && (!Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value)))) {
    throw new Error("This JSON contains a number outside the browser's safe range. Use a precision-preserving API client.");
  }
  if (value && typeof value === "object") Object.values(value).forEach(checkSafeNumbers);
}
function rowValue(source: string): Record<string, unknown> {
  const value: unknown = JSON.parse(source);
  if (!object(value)) throw new Error("A row must be a JSON object");
  checkSafeNumbers(value);
  return value;
}

export function DatabasePanel({ contribution }: { contribution: AdminContribution }) {
  const [table, setTable] = useState("");
  const [page, setPage] = useState<Page>();
  const [schema, setSchema] = useState<Schema>();
  const [history, setHistory] = useState([0]);
  const [schemaHistory, setSchemaHistory] = useState([0]);
  const [refresh, setRefresh] = useState(0);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [edit, setEdit] = useState<Edit>();
  const [json, setJSON] = useState("{}");
  const [column, setColumn] = useState("");
  const [target, setTarget] = useState("");
  const [newTable, setNewTable] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const has = (operation: string) => contribution.page.actions.some(action => action.operation === operation);
  const call = (operation: string, payload: unknown, signal: AbortSignal, read = false) =>
    invokeAdminAction(readAdminSession(), contribution, operation, payload, signal, read);
  useEffect(() => () => pending.current?.abort(), []);

  async function load(name: string, offsets = [0], columnOffsets = [0]) {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true); setError(""); setPage(undefined); setSchema(undefined);
    setTable(name); setHistory(offsets); setSchemaHistory(columnOffsets);
    try {
      const failures: string[] = [];
      if (has("tables.read")) {
        try {
          const value = await call("tables.read", { table: name, offset: offsets[offsets.length - 1], limit: 25 }, controller.signal, true);
          if (!controller.signal.aborted) setPage(rowPage(value, name));
        } catch (reason) { failures.push("Rows: " + String(reason)); }
      }
      if (has("tables.schema.profile")) {
        try {
          const value = await call("tables.schema.profile", { table: name, offset: columnOffsets[columnOffsets.length - 1], limit: 25 }, controller.signal, true);
          if (!controller.signal.aborted) setSchema(schemaPage(value, name));
        } catch (reason) { failures.push("Schema: " + String(reason)); }
      }
      if (!controller.signal.aborted && failures.length) setError(failures.join(" · "));
    } catch (reason) {
      if (!controller.signal.aborted) { setPage(undefined); setSchema(undefined); setError(String(reason)); }
    } finally {
      if (pending.current === controller) { pending.current = null; if (!controller.signal.aborted) setBusy(false); }
    }
  }

  // Recheck read permission without replacing the snapshot beneath an edit.
  useEffect(() => {
    if (!table || (!page && !schema)) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function check() {
      if (controller.signal.aborted) return;
      if (!pending.current && !document.hidden) {
        try {
          if (page) await adminPageRevision(readAdminSession(), contribution, controller.signal, { operation: "tables.read", payload: { table, offset: page.offset, limit: 25 } });
          if (schema) await adminPageRevision(readAdminSession(), contribution, controller.signal, { operation: "tables.schema.profile", payload: { table, offset: schema.offset, limit: 25 } });
        } catch (reason) {
          if (!controller.signal.aborted && !pending.current) {
            setPage(undefined); setSchema(undefined); setEdit(undefined); setJSON("{}"); setConfirmed(false); setError(String(reason));
          }
        }
      }
      if (!controller.signal.aborted) timer = setTimeout(() => void check(), 5000);
    }
    timer = setTimeout(() => void check(), 5000);
    return () => { controller.abort(); clearTimeout(timer); };
  }, [contribution, table, page, schema]);

  function begin(operation: string, row?: Row, field?: string) {
    if (busy) return;
    setError(""); setMessage(""); setConfirmed(false);
    setJSON(row ? JSON.stringify(row.row, null, 2) : operation === "tables.admin.add-column" ? "null" : "{}");
    setColumn(field ?? ""); setTarget(""); setNewTable("");
    setEdit({ operation, table, row, column: field, revision: row ? page?.revision : schema?.revision });
  }
  async function save() {
    if (!edit || pending.current || !confirmed) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true); setError("");
    let changed = false;
    let conflict = false;
    let name = edit.table;
    try {
      const payload: Record<string, unknown> = { table: name };
      if (edit.operation === "tables.admin.create") {
        name = newTable.trim(); if (!name) throw new Error("Table name is required"); payload.table = name;
      } else if (edit.operation === "tables.write") {
        payload.row = rowValue(json);
      } else if (edit.row) {
        if (!edit.revision) throw new Error("Read the row page again");
        payload.revision = edit.revision; payload.row_index = edit.row.row_index;
        if (edit.operation === "tables.update") { checkSafeNumbers(edit.row.row); payload.row = rowValue(json); }
      } else {
        if (!edit.revision || !column.trim()) throw new Error("Read the schema and enter a column");
        payload.revision = edit.revision; payload.column = column.trim();
        if (edit.operation === "tables.admin.rename-column") {
          if (!target.trim()) throw new Error("New column name is required"); payload.new_column = target.trim();
        }
        if (edit.operation === "tables.admin.add-column") {
          payload.default = JSON.parse(json); checkSafeNumbers(payload.default);
        }
      }
      await call(edit.operation, payload, controller.signal);
      if (!controller.signal.aborted) { changed = true; setMessage("Database change saved."); }
    } catch (reason) {
      if (!controller.signal.aborted) {
        conflict = reason instanceof AdminActionError && reason.status === 409;
        setError(conflict ? "The table changed while you were editing. No change was applied. The latest page will be loaded; select the row or column again before retrying." : String(reason));
      }
    } finally {
      if (pending.current === controller) { pending.current = null; if (!controller.signal.aborted) setBusy(false); }
      setConfirmed(false);
    }
    if (!controller.signal.aborted && (changed || conflict)) {
      setEdit(undefined); setJSON("{}"); setRefresh(value => value + 1);
      await load(name, changed && edit.operation === "tables.admin.create" ? [0] : history, changed && edit.operation === "tables.admin.create" ? [0] : schemaHistory);
      if (conflict) setError("The table changed while you were editing. No change was applied. Review the refreshed data and select the row or column again.");
    }
  }

  const columns = [...new Set((page?.rows ?? []).flatMap(row => Object.keys(row.row)))].sort();
  const scope = contribution.projectID + " · " + contribution.pluginID + "@" + contribution.version;
  const title = contribution.page.actions.find(action => action.operation === edit?.operation)?.title ?? "Database change";
  return <section className="section admin-action-panel">
    <div className="section-heading"><div><h2>Database</h2><p className="muted">{scope}</p></div><PluginManageLink projectID={contribution.projectID} pluginID={contribution.pluginID} version={contribution.version} /></div>
    {has("tables.admin.create") && <button type="button" disabled={busy} onClick={() => begin("tables.admin.create")}>Create table</button>}
    {contribution.page.inventory && <AdminInventory contribution={contribution} refresh={refresh} disabled={busy || !!edit} onSelect={name => { setMessage(""); void load(name); }} />}
    {table && <section className="admin-inventory-panel">
      <div className="section-heading"><h3>{table}</h3><div className="lifecycle-actions">
        <button type="button" className="secondary" disabled={busy || !!edit} onClick={() => void load(table, history, schemaHistory)}>Refresh table</button>
        {has("tables.write") && <button type="button" disabled={busy || !!edit} onClick={() => begin("tables.write")}>Add row</button>}
      </div></div>
      {page && <><p className="muted">{page.total_rows} rows · page {history.length}</p>
        <div className="table-wrap"><table><thead><tr><th>Row</th>{columns.map(name => <th key={name}>{name}</th>)}<th>Actions</th></tr></thead>
          <tbody>{page.rows.map(row => <tr key={row.row_index}><td>{row.row_index}</td>{columns.map(name => <td key={name}><code>{Object.prototype.hasOwnProperty.call(row.row, name) ? JSON.stringify(row.row[name]) : "—"}</code></td>)}<td><div className="lifecycle-actions">
            {has("tables.update") && <button type="button" className="secondary" disabled={busy || !!edit} onClick={() => begin("tables.update", row)}>Edit</button>}
            {has("tables.delete") && <button type="button" className="danger" disabled={busy || !!edit} onClick={() => begin("tables.delete", row)}>Delete</button>}
          </div></td></tr>)}</tbody></table></div>
        {!page.rows.length && <p>No rows on this page.</p>}
        <div className="lifecycle-actions"><button type="button" disabled={busy || history.length < 2} onClick={() => void load(table, history.slice(0, -1), schemaHistory)}>Previous rows</button><button type="button" disabled={busy || page.next_offset === undefined} onClick={() => page.next_offset !== undefined && void load(table, [...history, page.next_offset], schemaHistory)}>Next rows</button></div>
      </>}
      {schema && <section><div className="section-heading"><h3>Observed columns</h3>{has("tables.admin.add-column") && <button type="button" disabled={busy || !schema.exists || !schema.total_rows} onClick={() => begin("tables.admin.add-column")}>Add column to rows</button>}</div>
        <p className="muted">JSON field profiles, not SQL column constraints.</p>
        <div className="table-wrap"><table><thead><tr><th>Column</th><th>Types</th><th>Present</th><th>Missing</th><th>Actions</th></tr></thead><tbody>
          {schema.columns.map(field => <tr key={field.name}><td>{field.name}</td><td>{field.types.join(", ")}</td><td>{field.present}</td><td>{field.missing}</td><td><div className="lifecycle-actions">
            {has("tables.admin.rename-column") && <button type="button" className="secondary" disabled={busy} onClick={() => begin("tables.admin.rename-column", undefined, field.name)}>Rename</button>}
            {has("tables.admin.drop-column") && <button type="button" className="danger" disabled={busy} onClick={() => begin("tables.admin.drop-column", undefined, field.name)}>Drop</button>}
          </div></td></tr>)}
        </tbody></table></div><div className="lifecycle-actions"><button type="button" disabled={busy || schemaHistory.length < 2} onClick={() => void load(table, history, schemaHistory.slice(0,-1))}>Previous columns</button><button type="button" disabled={busy || schema.next_offset === undefined} onClick={() => schema.next_offset !== undefined && void load(table, history, [...schemaHistory, schema.next_offset])}>Next columns</button></div>
      </section>}
    </section>}
    {message && <p role="status">{message}</p>}
    {!edit && error && <p role="alert">{error}</p>}
    {!edit && busy && <AdminProgress label="Loading database…" />}
    {edit && <AdminDialog title={title} scope={scope + " · " + (edit.table || "new table")} busy={busy} onClose={() => { if (!busy) { setEdit(undefined); setJSON("{}"); setConfirmed(false); } }}>
      {edit.operation === "tables.admin.create" && <label>Table name<input disabled={busy || confirmed} value={newTable} onChange={event => setNewTable(event.target.value)} /></label>}
      {edit.row && <p>Selected row {edit.row.row_index}</p>}
      {["tables.admin.add-column", "tables.admin.rename-column", "tables.admin.drop-column"].includes(edit.operation) && <label>Column<input disabled={busy || confirmed || !!edit.column} value={column} onChange={event => setColumn(event.target.value)} /></label>}
      {edit.operation === "tables.admin.rename-column" && <label>New column name<input disabled={busy || confirmed} value={target} onChange={event => setTarget(event.target.value)} /></label>}
      {["tables.write", "tables.update", "tables.admin.add-column"].includes(edit.operation) && <label>{edit.operation === "tables.admin.add-column" ? "Default JSON value" : "Row JSON"}<textarea rows={10} disabled={busy || confirmed} value={json} onChange={event => setJSON(event.target.value)} /></label>}
      {edit.operation === "tables.delete" && <pre>{json}</pre>}
      {confirmed ? <section className="admin-confirmation"><p>Apply this change to {edit.table || newTable}? {edit.operation.startsWith("tables.admin.") && edit.operation !== "tables.admin.create" ? "This affects all applicable rows." : ""}</p><div className="lifecycle-actions"><button type="button" disabled={busy} onClick={() => void save()}>Confirm action</button><button type="button" className="secondary" disabled={busy} onClick={() => setConfirmed(false)}>Cancel confirmation</button></div></section> : <button type="button" disabled={busy} onClick={() => setConfirmed(true)}>Review change</button>}
      {error && <p role="alert">{error}</p>}
      {busy && <AdminProgress label="Saving database change…" />}
    </AdminDialog>}
  </section>;
}
