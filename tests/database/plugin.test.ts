import assert from "node:assert/strict";
import { test } from "node:test";
import { prepare, preparePublishedRead, preparePublishedWrite } from "../../plugins/database/index.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

const actor = { kind: "operator", id: "operator-1", authenticated: true, level: "authenticated" } as const;
const context: PluginContext = {
  project: { id: "alpha", active: true },
  plugin: { id: "database", version: "0.1.0" },
  execution: { operation: "database.records.list" },
  auth: {
    actor, caller: actor,
    permissions: [{ operation: "database.records.list", capability: "database.records.read", resource: "users" }],
    can: (capability, resource) => capability === "database.records.read" && resource === "users",
  },
  plugins: { observe: { fire() { throw new Error("unexpected observation"); } } },
};

test("database intent is bound to the admitted project, operation and resource", () => {
  assert.deepEqual(prepare(context, { table: "users", limit: 25 }), {
    approved: true, operation: "database.records.list", table: "users",
  });
  assert.throws(() => prepare(context, { table: "users", projectId: "beta" }), /project context mismatch/);
  assert.throws(() => prepare(context, { table: "other" }), /resource mismatch/);
  assert.throws(() => prepare(context, { table: "_brain_outbox" }), /invalid table/);
  assert.throws(() => prepare(context, { table: "users", limit: 101 }), /page size/);
  assert.deepEqual(prepare(context, { table: "users", filters: [{ or: [{ column: "name", operator: "eq", value: "Alice" }] }], order_by: [{ column: "name", direction: "asc" }] }), {
    approved: true, operation: "database.records.list", table: "users",
  });
  assert.throws(() => prepare(context, { table: "users", order_by: [] }), /ordering/);
  assert.throws(() => prepare(context, { table: "users", order_by: null }), /ordering/);
  assert.throws(() => prepare(context, { table: "users", order_by: [{ column: "name", direction: "asc" }], descending: true }), /ordering/);
  assert.throws(() => prepare({ ...context, auth: undefined }, { table: "users" }), /permission required/);
  assert.throws(() => prepare({ ...context, execution: { operation: "database.records.delete" } }, { table: "users" }), /operation mismatch/);
});

test("database aggregate intent uses existing read authorization and bounded input", () => {
  const aggregateContext: PluginContext = {
    ...context,
    execution: { operation: "database.records.aggregate" },
    auth: {
      actor, caller: actor,
      permissions: [{ operation: "database.records.aggregate", capability: "database.records.read", resource: "users" }],
      can: (capability, resource) => capability === "database.records.read" && resource === "users",
    },
  };
  assert.deepEqual(prepare(aggregateContext, { table: "users", metrics: [{ function: "count" }], max_rows: 10 }), {
    approved: true, operation: "database.records.aggregate", table: "users",
  });
  assert.throws(() => prepare(aggregateContext, { table: "users", metrics: [] }), /metrics/);
  assert.throws(() => prepare(aggregateContext, { table: "users", metrics: [{ function: "count" }], max_rows: 1000001 }), /aggregate limit/);
  assert.throws(() => prepare(aggregateContext, { table: "other", metrics: [{ function: "count" }] }), /resource mismatch/);
});

test("database bulk intent stays bound to its exact resource and operation", () => {
  const bulkContext: PluginContext = {
    ...context,
    execution: { operation: "database.records.bulk_insert" },
    auth: {
      actor, caller: actor,
      permissions: [{ operation: "database.records.bulk_insert", capability: "database.records.insert", resource: "users" }],
      can: (capability, resource) => capability === "database.records.insert" && resource === "users",
    },
  };
  assert.deepEqual(prepare(bulkContext, { table: "users", rows: [{ fields: { name: "Alice" } }] }), {
    approved: true, operation: "database.records.bulk_insert", table: "users",
  });
  assert.throws(() => prepare(bulkContext, { table: "users", rows: [] }), /bulk size/);
  assert.throws(() => prepare(bulkContext, { table: "users", rows: Array.from({ length: 101 }, () => ({ fields: {} })) }), /bulk size/);
  assert.throws(() => prepare(bulkContext, { table: "other", rows: [{ fields: {} }] }), /resource mismatch/);
  assert.throws(() => prepare({ ...bulkContext, execution: { operation: "database.records.bulk_delete" } }, { table: "users", rows: [{ fields: {} }] }), /operation mismatch/);
});

test("upsert requires its separately granted capability", () => {
  const upsertContext: PluginContext = {
    ...context,
    execution: { operation: "database.records.upsert" },
    auth: {
      actor, caller: actor,
      permissions: [{ operation: "database.records.upsert", capability: "database.records.upsert", resource: "users" }],
      can: (capability, resource) => capability === "database.records.upsert" && resource === "users",
    },
  };
  const payload = { table: "users", id: "00000000-0000-4000-8000-000000000001", version: "0", fields: { name: "Alice" }, idempotency_key: "upsert" };
  assert.deepEqual(prepare(upsertContext, payload), {
    approved: true, operation: "database.records.upsert", table: "users",
  });
  assert.throws(() => prepare({ ...upsertContext, auth: { ...upsertContext.auth!, can: () => false } }, payload));
  assert.throws(() => prepare(upsertContext, { ...payload, table: "other" }), /resource mismatch/);
});

test("transaction intent requires the parent capability and bounded operations", () => {
  const transactionContext: PluginContext = {
    ...context,
    execution: { operation: "database.records.transaction" },
    auth: {
      actor, caller: actor,
      permissions: [{ operation: "database.records.transaction", capability: "database.records.transaction", resource: "" }],
      can: (capability, resource) => capability === "database.records.transaction" && resource === "",
    },
  };
  assert.deepEqual(prepare(transactionContext, { operations: [{ operation: "records.insert", payload: { table: "users", fields: {} } }] }), {
    approved: true, operation: "database.records.transaction", table: "",
  });
  assert.throws(() => prepare(transactionContext, { operations: [] }), /transaction size/);
  assert.throws(() => prepare(transactionContext, { operations: Array.from({ length: 17 }, () => ({})) }), /transaction size/);
});

test("published database intent cannot inherit operator or delegated identity", () => {
  const anonymous = { kind: "public", id: "", authenticated: false, level: "anonymous" } as const;
  const publishedContext: PluginContext = {
    ...context,
    execution: { operation: "database.published.public.list" },
    auth: {
      actor: anonymous, caller: anonymous,
      permissions: [{ operation: "database.published.public.list", capability: "database.published.read", resource: "users" }],
      can: (capability, resource) => capability === "database.published.read" && resource === "users",
    },
  };
  assert.deepEqual(preparePublishedRead(publishedContext, { table: "users" }), {
    approved: true, operation: "database.published.public.list", table: "users",
  });
  assert.throws(() => preparePublishedRead(publishedContext, { table: "other" }), /resource mismatch/);
  assert.throws(() => preparePublishedRead({ ...publishedContext, auth: { ...publishedContext.auth!, actor } }, { table: "users" }), /authorization/);
  assert.throws(() => prepare(publishedContext, { table: "users" }), /operator authorization/);
});

test("owner write intent requires authenticated same-principal resource authorization", () => {
  const user = { kind: "user", id: "alpha:alice", authenticated: true, level: "authenticated" } as const;
  const anonymous = { kind: "public", id: "", authenticated: false, level: "anonymous" } as const;
  const writeContext: PluginContext = {
    ...context,
    execution: { operation: "database.published.user.insert" },
    auth: {
      actor: user, caller: user,
      permissions: [{ operation: "database.published.user.insert", capability: "database.published.insert", resource: "users" }],
      can: (capability, resource) => capability === "database.published.insert" && resource === "users",
    },
  };
  const payload = { table: "users", fields: { name: "Alice" }, idempotency_key: "retry" };
  assert.deepEqual(preparePublishedWrite(writeContext, payload), {
    approved: true, operation: "database.published.user.insert", table: "users",
  });
  assert.throws(() => preparePublishedWrite({ ...writeContext, auth: { ...writeContext.auth!, actor: anonymous, caller: anonymous } }, payload), /authorization/);
  assert.throws(() => preparePublishedWrite({ ...writeContext, auth: { ...writeContext.auth!, actor } }, payload), /authorization/);
  assert.throws(() => preparePublishedWrite({ ...writeContext, auth: { ...writeContext.auth!, can: () => false } }, payload), /authorization/);
  assert.throws(() => preparePublishedWrite(writeContext, { ...payload, table: "other" }), /resource mismatch/);
});
