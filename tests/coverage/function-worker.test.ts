import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { test } from "node:test";

const worker = resolve("scripts/function-worker.mjs");
type Frame = {
  ready?: boolean;
  id?: string;
  hostCall?: { id: number; operation: string; input: unknown };
  result?: { protocol: number; success: boolean; errorCode?: string; payload?: { result: unknown; timings: Record<string, number> } };
};

function invocation(kind = "public", operation = "functions.call") {
  return {
    jsonrpc: "2.0", id: "fixture",
    params: {
      protocol: 1, projectId: "coverage", project: { id: "coverage", active: true },
      pluginId: "functions", version: "1", operation, payload: { text: "  hello  " },
      hostContext: { projectVerified: true, invocationId: "call-1",
        auth: { actor: { kind }, caller: { id: "caller" }, permissions: [{ capability: "read", resource: "items" }] } },
    },
  };
}

function run(source: string, lines: string[], operation = "functions.call", descriptorPatch: Record<string, unknown> = {}) {
  const dir = mkdtempSync(join(tmpdir(), "brain-function-worker-"));
  try {
    const entrypoint = join(dir, "function.mjs");
    const descriptor = join(dir, "descriptor.json");
    writeFileSync(entrypoint, source);
    writeFileSync(descriptor, JSON.stringify({
      pluginId: "functions", projectId: "coverage", version: "1", entrypoint,
      routes: [{ operation }], ...descriptorPatch,
    }));
    const child = spawnSync(process.execPath, ["--experimental-vm-modules", worker, descriptor], {
      input: lines.length ? lines.join("\n") + "\n" : "", encoding: "utf8",
      env: process.env, timeout: 15000, maxBuffer: 3 * 1024 * 1024,
    });
    assert.ifError(child.error);
    const frames: Frame[] = child.stdout.trim().split("\n").filter(Boolean).map(line => JSON.parse(line));
    return { status: child.status, stderr: child.stderr, frames };
  } finally { rmSync(dir, { recursive: true, force: true }); }
}

function success(frames: Frame[], expected: unknown) {
  assert.deepEqual(frames[0], { ready: true });
  const reply = frames.at(-1);
  assert.equal(reply?.id, "fixture");
  assert.equal(reply?.result?.protocol, 1);
  assert.equal(reply?.result?.success, true);
  assert.deepEqual(reply?.result?.payload?.result, expected);
  const timings = reply?.result?.payload?.timings;
  assert.ok(timings);
  for (const key of ["compile_ms", "evaluate_ms", "invoke_ms", "node_entry_ms", "descriptor_ms", "source_ms", "helper_ms", "vm_setup_ms"]) {
    assert.ok(Number.isFinite(timings[key]) && timings[key] >= 0, key);
  }
}

function failure(frames: Frame[], id?: string) {
  assert.deepEqual(frames[0], { ready: true });
  assert.equal(frames.at(-1)?.id, id);
  assert.deepEqual(frames.at(-1)?.result, { protocol: 1, success: false, errorCode: "function execution failed" });
}

test("function worker executes actual sandbox with verified context and bounded results", () => {
  const source = `export default (input, ctx) => ({
    text: ctx.helpers.call("string.trim", input.text),
    project: ctx.project.id, invocation: ctx.execution.invocationId,
    allowed: ctx.auth.can("read", "items"), denied: ctx.auth.can("read"),
    frozen: Object.isFrozen(ctx.auth.permissions), process: typeof process,
  })`;
  const result = run(source, [JSON.stringify(invocation())]);
  assert.equal(result.status, 0, result.stderr);
  success(result.frames, { text: "hello", project: "coverage", invocation: "call-1", allowed: true, denied: false, frozen: true, process: "undefined" });
  const missing = invocation();
  const noPayload = { ...missing, params: { ...missing.params, payload: undefined } };
  success(run("export default input => input", [JSON.stringify(noPayload)]).frames, null);
  const empty = run(source, []);
  assert.equal(empty.status, 0, empty.stderr);
  assert.deepEqual(empty.frames, [{ ready: true }]);
});

test("function worker rejects invalid descriptors, invocation identities and oversized raw frames", () => {
  const source = "export default () => 'ok'";
  for (const patch of [{ pluginId: "other" }, { projectId: "" }, { version: "" }, { routes: [] }, { routes: [{ operation: "other" }] }]) {
    const result = run(source, [], "functions.call", patch);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /invalid function descriptor/);
    assert.deepEqual(result.frames, []);
  }
  const valid = invocation();
  for (const patch of [{ protocol: 2 }, { projectId: "other" }, { project: { id: "other", active: true } },
    { project: { id: "coverage", active: false } }, { pluginId: "other" }, { version: "2" }, { operation: "other" },
    { hostContext: { ...valid.params.hostContext, projectVerified: false } },
    { hostContext: { ...valid.params.hostContext, invocationId: "" } }]) {
    failure(run(source, [JSON.stringify({ ...valid, params: { ...valid.params, ...patch } })]).frames, "fixture");
  }
  failure(run(source, ["{"]).frames);
  const line = JSON.stringify(valid);
  const exact = line + " ".repeat(1048576 - Buffer.byteLength(line));
  success(run(source, [exact]).frames, "ok");
  failure(run(source, [exact + " "]).frames);
  const unicode = JSON.stringify({ ...valid, params: { ...valid.params, payload: { text: "é".repeat(524288) } } });
  assert.ok(Buffer.byteLength(unicode) > 1048576);
  failure(run(source, [unicode]).frames);
});

test("function worker serializes real bridge calls and enforces public/user/draft scope", () => {
  const source = `export default async (input, ctx) => {
    const a = await ctx.execute("database.records.get", { id: "one" });
    const b = await ctx.plugins.call("database.records.list");
    return [a, b];
  }`;
  const host = (id: number, output: unknown) => JSON.stringify({ hostResponse: { id, output } });
  const result = run(source, [JSON.stringify(invocation()), host(1, { id: "one" }), host(2, ["one"])]);
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(result.frames.slice(1, 3), [
    { hostCall: { id: 1, operation: "database.records.get", input: { id: "one" } } },
    { hostCall: { id: 2, operation: "database.records.list", input: null } },
  ]);
  success(result.frames, [{ id: "one" }, ["one"]]);
  const write = 'export default async (_, ctx) => ctx.execute("database.records.insert", {fields:{name:"x"}})';
  const denied = run(write, [JSON.stringify(invocation())]);
  failure(denied.frames, "fixture");
  assert.equal(denied.frames.length, 2);
  const allowed = run(write, [JSON.stringify(invocation("user")), host(1, { inserted: true })]);
  assert.equal(allowed.frames[1].hostCall?.operation, "database.records.insert");
  success(allowed.frames, { inserted: true });
  const draft = run('export default (_,ctx) => ctx.execute("tables.read", {table:"items"})',
    [JSON.stringify(invocation("operator", "functions.invoke")), host(1, [])], "functions.invoke");
  assert.equal(draft.frames[1].hostCall?.operation, "tables.read");
  success(draft.frames, []);
  failure(run(write, [JSON.stringify(invocation("operator"))]).frames, "fixture");
  for (const response of [host(2, null), "{}", "{", JSON.stringify({ hostResponse: { id: 1, error: "private reason" } })]) {
    const broken = run(source, [JSON.stringify(invocation()), response]);
    failure(broken.frames, "fixture");
    assert.equal(broken.frames.length, 3);
    assert.ok(!JSON.stringify(broken.frames).includes("private reason"));
  }
  failure(run(source, [JSON.stringify(invocation())]).frames, "fixture");
});

test("function worker rejects forbidden imports, invalid exports, invalid calls and oversized output", () => {
  for (const source of [
    'import fs from "node:fs"; export default () => fs',
    "export default 42",
    "export default () => { throw new Error('private reason') }",
    "export default () => 'x'.repeat(1048576)",
    "export default (_,ctx) => ctx.execute(123)",
    "export default (_,ctx) => ctx.execute('')",
    "export default (_,ctx) => ctx.execute('x'.repeat(129))",
    "export default (_,ctx) => ctx.execute('database.records.get', 'x'.repeat(262144))",
    "export default () => new Promise(() => {})",
  ]) {
    const result = run(source, [JSON.stringify(invocation())]);
    assert.equal(result.status, 0, result.stderr);
    failure(result.frames, "fixture");
    assert.equal(result.frames.length, 2);
  }
});

test("function worker rejects a non-object bridge envelope even with altered sandbox serialization", () => {
  const source = `export default async (_, ctx) => {
    Object.prototype.toJSON = () => null;
    try {
      await ctx.execute("database.records.get", {});
    } catch (error) {
      if (error.message !== "Invalid plugin operation") throw error;
      throw new Error("bridge correctly rejected malformed envelope");
    }
    throw new Error("unexpected bridge admission");
  }`;
  const result = run(source, [JSON.stringify(invocation())]);
  assert.equal(result.status, 0, result.stderr);
  failure(result.frames, "fixture");
  assert.equal(result.frames.length, 2);
});

test("published function with a completed host call still has a finite execution deadline", () => {
  const source = `export default async (_, ctx) => {
    await ctx.execute("database.records.get", {id:"one"});
    return new Promise(() => {});
  }`;
  const response = JSON.stringify({ hostResponse: { id: 1, output: { id: "one" } } });
  const result = run(source, [JSON.stringify(invocation()), response]);
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(result.frames[1], { hostCall: { id: 1, operation: "database.records.get", input: { id: "one" } } });
  failure(result.frames, "fixture");
  assert.equal(result.frames.length, 3);
});
