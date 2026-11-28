import assert from "node:assert/strict";
import { test } from "node:test";
import { observeDatabaseTableChanged } from "../../plugins/subscriptions/database-observation.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

const event = { id: "a".repeat(64), projectId: "alpha", pluginId: "database", version: "0.1.0", event: "tableChanged", payload: { table: "items" } };
const context: PluginContext = {
  project: { id: "alpha", active: true },
  plugin: { id: "subscriptions", version: "0.1.0" },
  execution: { operation: "@observe/database/tableChanged" },
  auth: {
    actor: { kind: "host", id: "", authenticated: false, level: "system" },
    caller: { kind: "plugin", id: "database@0.1.0", authenticated: false, level: "system" },
    permissions: [{ operation: "@observe/database/tableChanged", capability: "observe.database.tableChanged", resource: "database.tableChanged:items" }],
    can: (capability, resource) => capability === "observe.database.tableChanged" && resource === "database.tableChanged:items",
  },
  plugins: { observe: { fire() { throw new Error("recursive publication"); } } },
};

test("database invalidation consumer only accepts a host-scoped table envelope", () => {
  assert.deepEqual(observeDatabaseTableChanged(context, event), { recorded: true });
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, projectId: "beta" }), /project context mismatch/);
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, payload: { table: "private" } }), /denied/);
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, payload: { table: "items", owner: "alice" } }), /denied/);
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, id: "short" }), /denied/);
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, id: [event.id] }), /denied/);
  assert.throws(() => observeDatabaseTableChanged(context, { ...event, version: "other" }), /denied/);
  assert.throws(() => observeDatabaseTableChanged({ ...context, auth: undefined }, event), /denied/);
});
