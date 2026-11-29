import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

type Frame = { id?: string; ready?: boolean; errorCode?: string; result?: { protocol: number; success: boolean; payload: unknown; observations?: unknown } };
type Route = { operation: string; function?: string; helper?: string; pipeline?: unknown; response?: unknown };
type Options = { descriptor?: Record<string, unknown>; source?: string; ready?: boolean; noDescriptor?: boolean };

const base = { protocol: 1, projectId: "alpha", pluginId: "fixture", version: "1", operation: "read" };
const line = (id: string, params: Record<string, unknown> = {}) => JSON.stringify({ jsonrpc: "2.0", id, params: { ...base, ...params } });
const direct: Route = { operation: "read", function: "read" };

function run(routes: Route[], lines: string[], options: Options = {}) {
  const root = mkdtempSync(join(tmpdir(), "brain-manifest-worker-"));
  try {
    const entrypoint = join(root, "fixture.mjs");
    const descriptor = join(root, "descriptor.json");
    writeFileSync(entrypoint, options.source ?? "export function read(input) { return input; }");
    writeFileSync(descriptor, JSON.stringify({ entrypoint, projectId: "alpha", pluginId: "fixture", version: "1", routes, ...options.descriptor }));
    const result = spawnSync(process.execPath, ["scripts/typescript-worker.mjs", ...(options.noDescriptor ? [] : [descriptor])], {
      input: lines.join("\n") + "\n", encoding: "utf8", timeout: 5000,
      maxBuffer: 4 * 1024 * 1024, env: { ...process.env, BRAIN_WORKER_READY: options.ready ? "1" : "0" },
    });
    assert.ifError(result.error);
    return { status: result.status, stderr: result.stderr, frames: result.stdout.trim() ? result.stdout.trim().split("\n").map(value => JSON.parse(value) as Frame) : [] };
  } finally { rmSync(root, { recursive: true, force: true }); }
}

function success(frame: Frame, payload: unknown) {
  assert.deepEqual(frame.result, { protocol: 1, success: true, payload });
  assert.equal(frame.errorCode, undefined);
}

test("manifest worker enforces the raw UTF-8 byte limit and recovers after rejection", () => {
  const ascii = line("ascii", { payload: "x".repeat(1048576) });
  const multibyte = line("multibyte", { payload: "界".repeat(360000) });
  assert.ok(multibyte.length < 1048576 && Buffer.byteLength(multibyte) > 1048576);
  const empty = line("boundary", { payload: "" });
  const boundary = line("boundary", { payload: "x".repeat(1048576 - Buffer.byteLength(empty)) });
  assert.equal(Buffer.byteLength(boundary), 1048576);
  const result = run([direct], [ascii, multibyte, boundary, " ".repeat(1048577), "{", "", line("next", { payload: "valid" })], {
    source: "export function read(input) { return input.length; }", ready: true,
  });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(result.frames[0], { ready: true });
  for (const index of [1, 2, 4]) {
    assert.equal(result.frames[index].id, "");
    assert.equal(result.frames[index].errorCode, "request too large");
    assert.equal(result.frames[index].result, undefined);
  }
  success(result.frames[3], 1048576 - Buffer.byteLength(empty));
  assert.equal(result.frames[5].id, "");
  assert.equal(typeof result.frames[5].errorCode, "string");
  success(result.frames[6], 5);
});

test("manifest worker rejects invalid descriptors and unavailable exports", () => {
  assert.equal(run([direct], [], { noDescriptor: true }).status, 64);
  for (const descriptor of [
    { entrypoint: null }, { projectId: "" }, { pluginId: "" }, { version: "" }, { routes: null },
  ]) assert.equal(run([direct], [], { descriptor }).status, 65);
  for (const route of [
    { operation: "read", function: "missing" },
    { operation: "read", function: "missing", helper: "sdk.context" },
    { operation: "read", helper: "sdk.dispatch" },
    { operation: "read", helper: "sdk.request" },
    { operation: "read", helper: "unknown" },
  ]) assert.equal(run([route], []).status, 65);
  const hostOnly = run([{ operation: "read", helper: "host.model" }, { operation: "call", helper: "host.call" }], [line("one"), line("two", { operation: "call" })]);
  assert.equal(hostOnly.status, 0);
  assert.deepEqual(hostOnly.frames.map(frame => frame.errorCode), ["host-only operation", "host-only operation"]);
});

test("manifest worker dispatches factory and map exports without inherited functions", () => {
  const factory = run([direct], [line("factory")], { source: "export function createHandler() { return request => request.params.operation; }" });
  success(factory.frames[0], "read");
  const map = run([direct, { operation: "bad", function: "constructor" }, { operation: "missing", function: "missing" }], [
    line("map", { payload: 7 }), line("bad", { operation: "bad" }), line("missing", { operation: "missing" }),
  ], { source: "export function functions() { return { read: request => request.params.payload }; }" });
  success(map.frames[0], 7);
  assert.equal(map.frames[1].errorCode, "declared plugin function is not exported: constructor");
  assert.equal(map.frames[2].errorCode, "declared plugin function is not exported: missing");
  const thrown = run([direct], [line("throw")], { source: "export function read() { throw 'failure'; }" });
  assert.equal(thrown.frames[0].errorCode, "plugin execution failed");
});

test("manifest worker binds project, dependency and operation-specific permissions", () => {
  const source = "export function read(ctx) { return { actor: ctx.auth.actor.kind, caller: ctx.auth.caller.kind, permission: ctx.auth.can('read'), other: ctx.auth.can('other'), exact: ctx.plugins.has('other@1'), compatible: ctx.plugins.has('other'), absent: ctx.plugins.has('absent'), invalid: ctx.plugins.has(7) }; }";
  const actor = { kind: "user", id: "alice", authenticated: true, level: "authenticated" };
  const hostContext = { available: ["other@1"], auth: { actor, caller: { kind: "host", id: "host", authenticated: false, level: "system" }, permissions: [
    null, { operation: "other", capability: "other", resource: "" }, { operation: "read", capability: "", resource: "" },
    { operation: "read", capability: "other", resource: null }, { operation: "read", capability: "read", resource: "" },
  ] } };
  const result = run([{ ...direct, helper: "sdk.context" }], [
    line("allowed", { hostContext }), line("malformed", { hostContext: { available: false, auth: { actor: { ...actor, id: "" }, caller: { kind: "plugin", id: "p", authenticated: true, level: "system" } } } }),
    line("wrong-project", { project: { id: "beta", active: true } }), line("inactive", { project: { id: "alpha", active: false } }),
    line("forged", { payload: { project_id: "beta" } }), line("version", { version: "2" }), line("plugin", { pluginId: "other" }), "{}",
  ], { source });
  success(result.frames[0], { actor: "user", caller: "host", permission: true, other: false, exact: true, compatible: true, absent: false, invalid: false });
  success(result.frames[1], { actor: "public", caller: "public", permission: false, other: false, exact: false, compatible: false, absent: false, invalid: false });
  assert.deepEqual(result.frames.slice(2).map(frame => frame.errorCode), ["project model mismatch", "project model mismatch", "host project context mismatch", "execution context mismatch", "execution context mismatch", "execution context mismatch"]);
});

test("manifest worker validates observation schemas and discards failed publication", () => {
  const source = "export function read(ctx, input) { for (let i=0; i<(input.count ?? 1); i++) ctx.plugins.observe.fire(input.event, input.payload); return true; }";
  const events = [{ name: "changed", fields: { name: "string", enabled: "boolean", count: "number" } }, { name: "host", source: "host", fields: {} }];
  const valid = { name: "item", enabled: true, count: 3 };
  const inputs = [
    { event: "changed", payload: valid },
    { event: "host", payload: {} },
    { event: "changed", payload: null },
    { event: "changed", payload: [] },
    { event: "changed", payload: "bad" },
    { event: "changed", payload: { ...valid, name: "界".repeat(6000) } },
    { event: "changed", payload: { ...valid, name: "界".repeat(400) } },
    { event: "changed", payload: { name: "item", enabled: true, other: 3 } },
    { event: "changed", payload: { ...valid, count: "3" } },
    { event: "changed", payload: valid, count: 17 },
  ];
  const result = run([{ ...direct, helper: "sdk.context" }], inputs.map((payload, i) => line(String(i), { payload })), { source, descriptor: { events } });
  assert.deepEqual(result.frames[0].result?.observations, [{ event: "changed", payload: valid }]);
  assert.deepEqual(result.frames.slice(1).map(frame => frame.errorCode), [
    "undeclared or invalid observation", "undeclared or invalid observation", "undeclared or invalid observation", "undeclared or invalid observation",
    "observation payload too large", "invalid observation fields", "invalid observation fields", "invalid observation fields", "observation event limit exceeded",
  ]);
  assert.ok(result.frames.slice(1).every(frame => frame.result === undefined));
});

test("manifest worker validates declarative response and pipeline contracts", () => {
  const response = (spec: unknown): Route => ({ operation: "read", helper: "sdk.response", response: spec });
  const pipeline = (spec: unknown): Route => ({ operation: "read", helper: "sdk.pipeline", pipeline: spec });
  const declarative = { declarative: true, entrypoint: null };
  for (const spec of [
    null, { input: {}, output: {} }, { input: [], output: [] }, { input: [], output: {} },
    { input: [], output: { constructor: true } }, { input: [], output: { value: "$unknown" } },
    { input: [{ name: "x", type: "value", trim: true }], output: { value: 1 } },
    { input: [{ name: "x", type: "string", default: 1 }], output: { value: 1 } },
    { input: [{ name: "x", type: "string", trim: "yes" }], output: { value: 1 } },
    { input: [{ name: "x", type: "string", required: "yes" }], output: { value: 1 } },
    { input: [{ name: "x", type: "string", required: true }], output: { value: 1 } },
    { input: [{ name: "x", type: "string" }, { name: "x", type: "value" }], output: { value: 1 } },
  ]) assert.equal(run([response(spec)], [], { descriptor: declarative }).status, 65);
  const mapped = run([response({ input: [{ name: "name", type: "string", default: " default ", trim: true }], output: { name: "$input.name", project: "$project.id", plugin: "$plugin.id", actor: "$auth.actor.kind", n: 1, nil: null } })], [line("mapped")], { descriptor: declarative });
  success(mapped.frames[0], { name: "default", project: "alpha", plugin: "fixture", actor: "public", n: 1, nil: null });
  for (const spec of [
    null, { steps: {}, return: "$input" }, { steps: [], return: 1 }, { steps: [], return: "$steps.missing" },
    { steps: [{ save: "x", helper: "unknown", input: "$input" }], return: "$steps.x" },
    { steps: [{ save: "x", helper: "value.identity", input: "$input.constructor" }], return: "$steps.x" },
  ]) assert.equal(run([pipeline(spec)], [], { descriptor: declarative }).status, 65);
  const events = [{ name: "changed", fields: { name: "string" } }];
  const fired = run([pipeline({ steps: [{ save: "sent", helper: "observe.fire", input: "$input" }], return: "$steps.sent" })], [
    line("valid", { payload: { event: "changed", payload: { name: "x" } } }),
    line("invalid", { payload: {} }),
  ], { descriptor: { ...declarative, events } });
  assert.deepEqual(fired.frames[0].result, { protocol: 1, success: true, payload: null, observations: [{ event: "changed", payload: { name: "x" } }] });
  assert.equal(fired.frames[1].errorCode, "invalid observation input");
  const missing = run([pipeline({ steps: [], return: "$input.missing" })], [line("missing", { payload: {} })], { descriptor: declarative });
  assert.equal(missing.frames[0].errorCode, "missing pipeline value");
});
