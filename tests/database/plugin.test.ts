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

test("database intent rejects malformed projections, filters and record fields", () => {
  for (const [payload, message] of [
    [{ table: 1 }, /invalid table/],
    [{ table: "x".repeat(64) }, /invalid table/],
    [{ fields: null }, /invalid record fields/],
    [{ fields: "name" }, /invalid record fields/],
    [{ fields: [] }, /invalid record fields/],
    [{ filters: {} }, /invalid filters/],
    [{ filters: Array(33).fill({}) }, /invalid filters/],
    [{ columns: {} }, /invalid projection/],
    [{ columns: Array(129).fill("name") }, /invalid projection/],
    [{ columns: [1] }, /invalid projection/],
    [{ columns: ["x".repeat(64)] }, /invalid projection/],
    [{ order_by: Array(5).fill({ column: "name" }) }, /ordering/],
    ...["1", 0.5, 0].map(limit => [{ limit }, /page size/] as const),
  ] as const) {
    assert.throws(() => prepare(context, { table: "users", ...payload }), message);
  }
  assert.throws(() => prepare(context, { table: "users", columns: ["bad/name"] }));
  assert.deepEqual(prepare(context, { table: "users", fields: {}, filters: [], columns: ["name"], limit: 100 }),
    { approved: true, operation: "database.records.list", table: "users" });
  for (const invalid of [
    { ...context, plugin: { ...context.plugin, id: "other" } },
    { ...context, auth: { ...context.auth!, permissions: [] } },
    { ...context, auth: { ...context.auth!, permissions: [...context.auth!.permissions, ...context.auth!.permissions] } },
  ]) assert.throws(() => prepare(invalid, { table: "users" }), /permission required/);
});

test("database aggregate, bulk and transaction approvals enforce bounded collection shapes", () => {
  const withOperation = (operation: string, resource = "users"): PluginContext => ({
    ...context, execution: { operation },
    auth: { actor, caller: actor, permissions: [{ operation, capability: operation, resource }], can: () => true },
  });
  const aggregate = withOperation("database.records.aggregate");
  const metrics = [{ function: "count" }];
  for (const bad of [null, {}, Array(9).fill(metrics[0])]) {
    assert.throws(() => prepare(aggregate, { table: "users", metrics: bad }), /invalid database metrics/);
  }
  for (const max_rows of ["1", 0.5, 0, 1000001]) {
    assert.throws(() => prepare(aggregate, { table: "users", metrics, max_rows }), /aggregate limit/);
  }
  assert.equal(prepare(aggregate, { table: "users", metrics }).approved, true);
  for (const op of ["bulk_insert", "bulk_update", "bulk_delete"]) {
    const ctx = withOperation("database.records." + op);
    for (const rows of [null, {}, [], Array(101).fill({})]) {
      assert.throws(() => prepare(ctx, { table: "users", rows }), /bulk size/);
    }
    assert.equal(prepare(ctx, { table: "users", rows: [{}] }).approved, true);
  }
  const transaction = withOperation("database.records.transaction", "");
  assert.throws(() => prepare(transaction, {}), /transaction size/);
  assert.throws(() => prepare(transaction, { operations: {} }), /transaction size/);
  assert.equal(prepare(transaction, { operations: Array(16).fill({}) }).approved, true);
});

test("published database routes reject missing resources and delegated same-kind identities", () => {
  const user = { kind: "user", id: "alpha:alice", authenticated: true, level: "authenticated" } as const;
  const operation = "database.published.user.list";
  const ctx: PluginContext = {
    ...context, execution: { operation },
    auth: { actor: user, caller: user, permissions: [{ operation, capability: "database.published.read", resource: "users" }], can: () => true },
  };
  assert.equal(preparePublishedRead(ctx, { table: "users" }).approved, true);
  for (const auth of [
    { ...ctx.auth!, actor: { ...user, id: "alpha:bob" } },
    { ...ctx.auth!, caller: { ...user, authenticated: false } },
    { ...ctx.auth!, can: () => false },
  ]) assert.throws(() => preparePublishedRead({ ...ctx, auth }, { table: "users" }), /authorization required/);
  const emptyResource = { ...ctx, auth: { ...ctx.auth!, permissions: [{ operation, capability: "database.published.read", resource: "" }] } };
  assert.throws(() => preparePublishedRead(emptyResource, {}), /authorization required/);
});

test("database intent validates bounded relationship includes", () => {
  assert.deepEqual(prepare(context, {
    table: "users",
    include: [{ name: "board", columns: ["id", "title"], limit: 5 }],
  }), {
    approved: true, operation: "database.records.list", table: "users",
  });
  for (const include of [
    "board",
    [],
    Array.from({ length: 5 }, (_, i) => ({ name: `rel_${i}` })),
    [null],
    [[]],
    [{ name: 123 }],
    [{ name: "_brain_outbox" }],
    [{ name: "bad;sql" }],
    [{ name: "a".repeat(64) }],
    [{ name: "board", limit: 0 }],
    [{ name: "board", limit: 26 }],
    [{ name: "board", limit: 1.5 }],
    [{ name: "board", columns: "id" }],
    [{ name: "board", columns: Array.from({ length: 65 }, (_, i) => `c_${i}`) }],
    [{ name: "board", columns: [123] }],
    [{ name: "board", columns: ["bad;sql"] }],
  ]) {
    assert.throws(() => prepare(context, { table: "users", include }), /relationship include|invalid identifier/);
  }
});
