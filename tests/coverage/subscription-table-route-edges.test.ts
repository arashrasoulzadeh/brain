import assert from "node:assert/strict";
import { test } from "node:test";
import { open, receive, resync, close, inspect, revokeChannel, observeRoomConnected } from "../../plugins/subscriptions/routes.js";
import { createApiChangeCapture, createDirectSQLChangeCapture, createTransactionalChangeCapture } from "../../plugins/tables/capture.js";
import { TableStore, read, write, schema, mutateTableRow, administerSchema } from "../../plugins/tables/routes.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

function fixture(projectId: string, operation: string, pluginId = "subscriptions") {
  const events: unknown[] = [];
  const actor = { kind: "operator", id: "root", authenticated: true, level: "authenticated" } as const;
  const context: PluginContext = {
    project: { id: projectId, active: true }, plugin: { id: pluginId, version: "1" },
    execution: { operation }, auth: { actor, caller: actor, permissions: [], can: () => true },
    plugins: { observe: { fire(event, payload) { events.push({ event, payload }); } } },
  };
  return { context, events };
}

const channel = "rooms.connected";

test("durable subscription routes validate host stream snapshots and ticket allocations", () => {
  const { context, events } = fixture("durable-coverage", "subscriptions.open");
  const stream = { sequence: 4, events: [{ sequence: 4, value: { roomId: "room", reconnected: false } }], seen: ["event-4"] };
  const ticket = { ticket: "host-ticket", projectId: context.project.id, channel, operation: "subscriptions.open", expiresAt: Date.now() + 60000 };
  for (const stored of [null, {}, { stream: { ...stream, sequence: 0.5 } }, { stream: { ...stream, events: null } }, { stream: { ...stream, seen: {} } }]) {
    assert.throws(() => open(context, { channel, _brainSubscriptions: stored }), /invalid stored subscription/);
  }
  for (const allocation of [undefined, { ...ticket, projectId: "other" }, { ...ticket, channel: "other" }, { ...ticket, operation: "other" }, { ...ticket, ticket: 1 }, { ...ticket, ticket: "" }, { ...ticket, expiresAt: Infinity }, { ...ticket, expiresAt: 1 }]) {
    assert.throws(() => open(context, { channel, _brainSubscriptions: { stream, allocation } }), /invalid stored ticket allocation/);
  }
  assert.deepEqual(events, []);
  assert.deepEqual(open(context, { channel, _brainSubscriptions: { stream, allocation: ticket } }), { ...ticket, cursor: 4 });
  const payload = { channel, ticket: ticket.ticket, _brainSubscriptions: { stream, ticket } };
  assert.throws(() => receive(context, { ...payload, _brainSubscriptions: { stream } }), /invalid subscription ticket/);
  for (const cursor of ["3", 0.5, -1, 5]) assert.throws(() => receive(context, { ...payload, cursor }), /invalid subscription cursor/);
  assert.throws(() => receive(context, payload), /subscription resync required/);
  assert.deepEqual(receive(context, { ...payload, cursor: 3 }), { events: stream.events, cursor: 4 });
  assert.deepEqual(receive(context, { ...payload, cursor: 4 }), { events: [], cursor: 4 });
  assert.deepEqual(resync(context, payload), { events: stream.events, cursor: 4, retainedFrom: 4 });
  assert.deepEqual(resync(context, { ...payload, _brainSubscriptions: { stream: { sequence: 4, events: [], seen: [] }, ticket } }), { events: [], cursor: 4, retainedFrom: 5 });
  assert.deepEqual(close(context, payload), { closed: true });
  assert.deepEqual(inspect(context, payload), { channel, activeTickets: 0, cursor: 4, retainedEvents: 1 });
  assert.deepEqual(inspect(context, { ...payload, _brainSubscriptions: { stream, count: 2 } }), { channel, activeTickets: 2, cursor: 4, retainedEvents: 1 });
  assert.deepEqual(revokeChannel(context, payload), { channel, revoked: 0 });
  assert.deepEqual(revokeChannel(context, { ...payload, _brainSubscriptions: { stream, count: 2 } }), { channel, revoked: 2 });
  assert.deepEqual(events, [{ event: "opened", payload: {} }, { event: "closed", payload: {} }, { event: "closed", payload: {} }]);
});

test("subscription observations deduplicate events, retain a bounded history and isolate projects", () => {
  const { context } = fixture("stream-coverage", "subscriptions.open");
  const other = fixture("other-stream", "subscriptions.open").context;
  assert.deepEqual(inspect(context, { channel }), { channel, activeTickets: 0, cursor: 0, retainedEvents: 0 });
  const subscription = open(context, { channel });
  const event = (id: string) => ({ id, projectId: context.project.id, pluginId: "rooms", version: "1", event: "connected", payload: { roomId: "room", reconnected: false } });
  for (const patch of [{ pluginId: "other" }, { event: "other" }, { payload: null }, { payload: { roomId: 1, reconnected: false } }, { payload: { roomId: "room", reconnected: "false" } }]) {
    assert.throws(() => observeRoomConnected(context, { ...event("bad"), ...patch }), /invalid room observation/);
  }
  observeRoomConnected(context, event("first"));
  observeRoomConnected(context, event("first"));
  for (let i = 0; i < 513; i++) observeRoomConnected(context, event("event-" + i));
  observeRoomConnected(context, event("first"));
  observeRoomConnected(context, event(""));
  const payload = { channel, ticket: subscription.ticket };
  assert.throws(() => receive(context, payload), /subscription resync required/);
  assert.throws(() => receive(other, payload), /invalid subscription ticket/);
  const retained = resync(context, payload);
  assert.equal(retained.cursor, 516);
  assert.equal(retained.events.length, 256);
  assert.equal(retained.retainedFrom, 261);
  assert.deepEqual(inspect(context, { channel }), { channel, activeTickets: 1, cursor: 516, retainedEvents: 256 });
  assert.deepEqual(inspect(other, { channel }), { channel, activeTickets: 0, cursor: 0, retainedEvents: 0 });
  assert.deepEqual(revokeChannel(other, { channel }), { channel, revoked: 0 });
  assert.deepEqual(revokeChannel(context, { channel }), { channel, revoked: 1 });
  assert.throws(() => receive(context, payload), /invalid subscription ticket/);
});

test("table capture validates transaction targets and approved authorization scopes", () => {
  const api = createApiChangeCapture();
  assert.throws(() => api.begin("alpha", "", {}), /invalid API change/);
  api.begin("alpha", "insert", {}).rollback();
  api.begin("alpha", "insert", { id: 1 }).commit();
  assert.deepEqual(api.list("beta"), []);
  assert.deepEqual(api.list("alpha"), [{ projectId: "alpha", operation: "insert", payload: { id: 1 } }]);
  const sql = createDirectSQLChangeCapture();
  assert.throws(() => sql.begin("alpha", "items", ""), /invalid SQL change/);
  sql.begin("alpha", "items", "SELECT 1").commit();
  assert.deepEqual(sql.list("beta"), []);
  const capture = createTransactionalChangeCapture<number>();
  assert.throws(() => capture.begin("alpha", "bad/table", 1, 2), /invalid change target/);
  for (const scope of ["", "private"]) assert.throws(() => capture.beginScoped("alpha", "items", 1, 2, [scope], []), /unapproved authorization scope/);
  const old = ["owner"], next = ["member"];
  capture.beginScoped("alpha", "items", 1, 2, old, next).commit();
  old.push("public");
  const result = capture.listScoped("alpha");
  assert.deepEqual(result, [{ projectId: "alpha", table: "items", oldValue: 1, newValue: 2, oldScope: ["owner"], newScope: ["member"] }]);
  result[0].newScope.push("public");
  assert.deepEqual(capture.listScoped("alpha")[0].newScope, ["member"]);
  assert.deepEqual(capture.listScoped("beta"), []);
});

test("table routes validate host mutation and schema snapshots, and preserve pagination metadata", () => {
  const table = "coverage_table";
  const store = new TableStore();
  assert.deepEqual(store.execute("read", table), { table, rows: [] });
  assert.deepEqual(store.execute("schema", table), { table, columns: [] });
  store.execute("write", table);
  store.execute("write", table, { id: 1 });
  store.execute("write", table, { id: 2, name: "item" });
  assert.deepEqual(store.execute("schema", table), { table, columns: ["id", "name"] });
  for (const fn of [read, write, schema]) assert.throws(() => fn(null), /table is required/);
  for (const row of [undefined, null, 1]) assert.throws(() => write({ table, row }), /row is required/);
  assert.deepEqual(read({ table, rows: [] }), { table, rows: [] });
  const page = { revision: "r1", total_rows: 3, offset: 1 };
  assert.deepEqual(read({ table, rows: [], page }), { table, rows: [], ...page });
  assert.deepEqual(read({ table, rows: [], page: { ...page, next_offset: 2 } }), { table, rows: [], ...page, next_offset: 2 });
  assert.deepEqual(schema({ table, rows: [null, 1, [], { name: "item", id: 1 }] }), { table, columns: ["id", "name"] });
  const { context, events } = fixture("tables-coverage", "tables.update", "tables");
  const snapshot = { table, revision: "r1", updated: true };
  for (const result of [undefined, 1, { ...snapshot, table: "other" }, { ...snapshot, revision: 1 }, { ...snapshot, updated: false }]) {
    assert.throws(() => mutateTableRow(context, { table, result }), /host table mutation snapshot required/);
  }
  assert.deepEqual(mutateTableRow(context, { table, result: snapshot }), snapshot);
  const deleted = { table, revision: "r2", deleted: true };
  const deleting = { ...context, execution: { operation: "tables.delete" } };
  assert.throws(() => mutateTableRow(deleting, { table, result: { ...deleted, deleted: false } }), /host table mutation snapshot required/);
  assert.deepEqual(mutateTableRow(deleting, { table, result: deleted }), deleted);
  assert.throws(() => mutateTableRow({ ...context, execution: { operation: "tables.read" } }, { table, result: deleted }), /host table mutation snapshot required/);
  const reading = { ...context, execution: { operation: "tables.schema.profile" } };
  const profile = { table, revision: "r3", exists: true };
  for (const result of [undefined, 1, { ...profile, table: "other" }, { ...profile, revision: 1 }, { ...profile, exists: 1 }]) {
    assert.throws(() => administerSchema(reading, { table, result }), /host schema snapshot required/);
  }
  assert.deepEqual(administerSchema(reading, { table, result: profile }), profile);
  assert.deepEqual(administerSchema({ ...context, execution: { operation: "tables.admin.schema" } }, { table, result: profile }), profile);
  assert.equal(events.length, 3);
});
