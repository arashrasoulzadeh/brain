import assert from "node:assert/strict";
import { test } from "node:test";
import { prepare } from "../../plugins/database/index.js";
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
