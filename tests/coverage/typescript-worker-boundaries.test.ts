import assert from "node:assert/strict";
import { test } from "node:test";
import { spawnSync } from "node:child_process";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

function fixture(source: string) {
  const directory = mkdtempSync(join(tmpdir(), "brain-worker-edges-"));
  const entrypoint = join(directory, "plugin.mjs");
  const descriptor = join(directory, "execution.json");
  writeFileSync(entrypoint, source);
  const identity = { projectId: "alpha", pluginId: "sample", version: "1" };
  function run(routes: unknown[], frames: unknown[] = [], extra: Record<string, unknown> = {}) {
    writeFileSync(descriptor, JSON.stringify({ ...identity, entrypoint, routes, ...extra }));
    return spawnSync(process.execPath, ["scripts/typescript-worker.mjs", descriptor], {
      input: frames.map(frame => JSON.stringify(frame)).join("\n") + "\n",
      encoding: "utf8", timeout: 10000, env: { ...process.env, BRAIN_WORKER_READY: "0" },
    });
  }
  function frame(operation: string, payload: unknown, extra: Record<string, unknown> = {}) {
    return { id: operation, params: { ...identity, protocol: 1, operation, payload, ...extra } };
  }
  return { run, frame, cleanup: () => rmSync(directory, { recursive: true, force: true }) };
}

test("worker rejects missing and invalid execution descriptors before processing requests", () => {
  const missing = spawnSync(process.execPath, ["scripts/typescript-worker.mjs"], { encoding: "utf8", timeout: 5000 });
  assert.equal(missing.status, 64);
  assert.match(missing.stderr, /descriptor path is required/);
  const f = fixture("export {};");
  try {
    for (const invalid of [{ entrypoint: "" }, { projectId: "" }, { pluginId: "" }, { version: "" }, { routes: {} }]) {
      const result = f.run([], [], invalid);
      assert.equal(result.status, 65, result.stderr);
      assert.match(result.stderr, /invalid execution descriptor/);
    }
    for (const route of [
      { operation: "run", function: "missing" },
      { operation: "run", function: "missing", helper: "sdk.context" },
      { operation: "run", function: "missing", helper: "sdk.request" },
      { operation: "run", function: "missing", helper: "unknown" },
      { operation: "run", function: "missing", helper: "sdk.pipeline", pipeline: { steps: [], return: "$steps.missing" } },
      { operation: "run", function: "missing", helper: "sdk.response", response: { input: [], output: {} } },
    ]) {
      const result = f.run([route]);
      assert.equal(result.status, 65, result.stderr);
      assert.match(result.stderr, /must export handle/);
    }
  } finally { f.cleanup(); }
});

test("worker dispatch preserves trusted context and denies host-only operations", () => {
  const f = fixture(`export function functions() {
    return { mapped(request, context) {
      return { payload: request.params.payload, project: context.project, auth: context.auth.caller,
        can: context.auth.can("sample.read", "item"), defaultGrant: context.auth.can("sample.list"),
        has: context.plugins.has("other"), versioned: context.plugins.has("other@1"), invalid: context.plugins.has(1),
        execution: context.execution, config: context.config };
    }};
  }
  export function direct(payload) { return payload; }
  export function fail() { throw "fixture"; }`);
  try {
    const routes = [
      { operation: "mapped", function: "mapped" }, { operation: "direct", function: "direct" },
      { operation: "fail", function: "fail" }, { operation: "missing", function: "missing" },
      { operation: "model", helper: "host.model" }, { operation: "call", helper: "host.call" },
    ];
    const auth = { caller: { kind: "plugin", id: "fixture", authenticated: false, level: "system" }, permissions: [
      null, { operation: "other", capability: "wrong", resource: "" },
      { operation: "mapped", capability: "", resource: "" },
      { operation: "mapped", capability: "sample.read", resource: "item" },
      { operation: "mapped", capability: "sample.list", resource: "" },
    ] };
    const frames = [
      f.frame("mapped", { value: 1 }, { hostContext: { auth, available: ["other@1"], projectVerified: true, invocationId: "one", config: { enabled: true } } }),
      f.frame("direct", null), f.frame("fail", {}), f.frame("missing", {}), f.frame("model", {}), f.frame("call", {}),
      f.frame("unregistered", {}), f.frame("direct", { project_id: "beta" }),
      f.frame("direct", {}, { projectId: "beta" }), f.frame("direct", {}, { project: { id: "alpha", active: false } }),
    ];
    const result = f.run(routes, frames);
    assert.equal(result.status, 0, result.stderr);
    const rows = result.stdout.trim().split("\n").map(line => JSON.parse(line));
    assert.deepEqual(rows[0].result.payload, {
      payload: { value: 1 }, project: { id: "alpha", active: true },
      auth: { kind: "plugin", id: "fixture", authenticated: false, level: "system" },
      can: true, defaultGrant: true, has: true, versioned: true, invalid: false,
      execution: { operation: "mapped", invocationId: "one" }, config: { enabled: true },
    });
    assert.equal(rows[1].result.payload, null);
    assert.deepEqual(rows.slice(2).map(row => row.errorCode), [
      "plugin execution failed", "declared plugin function is not exported: missing", "host-only operation", "host-only operation",
      "operation not declared in plugin manifest", "host project context mismatch", "execution context mismatch", "project model mismatch",
    ]);
  } finally { f.cleanup(); }
});

test("worker observation limits fail closed for oversized and malformed events", () => {
  const f = fixture(`export function publish(context, payload) {
    for (let i = 0; i < payload.count; i++) context.plugins.observe.fire("event", payload.fields);
    return { accepted: true };
  }`);
  try {
    const routes = [{ operation: "publish", function: "publish", helper: "sdk.context" }];
    const fields = { name: "fixture", count: 1, active: true };
    const frames = [
      f.frame("publish", { count: 16, fields }),
      f.frame("publish", { count: 17, fields }),
      f.frame("publish", { count: 1, fields: null }),
      f.frame("publish", { count: 1, fields: [] }),
      f.frame("publish", { count: 1, fields: { ...fields, name: "é".repeat(513) } }),
      f.frame("publish", { count: 1, fields: { ...fields, name: "x".repeat(17000) } }),
      f.frame("publish", { count: 1, fields: { ...fields, count: "1" } }),
    ];
    const result = f.run(routes, frames, { events: [{ name: "event", fields: { name: "string", count: "number", active: "boolean" } }] });
    assert.equal(result.status, 0, result.stderr);
    const rows = result.stdout.trim().split("\n").map(line => JSON.parse(line));
    assert.equal(rows[0].result.observations.length, 16);
    assert.deepEqual(rows.slice(1).map(row => row.errorCode), [
      "observation event limit exceeded", "undeclared or invalid observation", "undeclared or invalid observation",
      "invalid observation fields", "observation payload too large", "invalid observation fields",
    ]);
    assert.ok(rows.slice(1).every(row => row.result === undefined));
  } finally { f.cleanup(); }
});
