import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

type ActorKind = "operator" | "public" | "user";
type WorkerOperation = "functions.call" | "functions.invoke";
type HostCall = { id: number; operation: string; input: unknown };
type WorkerFrame = {
  ready?: boolean;
  id?: string;
  jsonrpc?: string;
  hostCall?: HostCall;
  result?: { protocol: number; success: boolean; errorCode?: string; payload?: { result: unknown; timings: Record<string, number> } };
};
type WorkerOptions = {
  actor?: ActorKind;
  operation?: WorkerOperation;
  params?: Record<string, unknown>;
  descriptor?: Record<string, unknown>;
  rawRequest?: string;
  responses?: unknown[];
  emptyInput?: boolean;
  invalidDescriptor?: boolean;
};

function runWorker(source: string, options: WorkerOptions = {}): WorkerFrame[] {
  const directory = mkdtempSync(join(tmpdir(), "brain-function-protocol-"));
  try {
    const entrypoint = join(directory, "function.mjs");
    const descriptor = join(directory, "execution.json");
    const operation = options.operation ?? "functions.call";
    const actor = { kind: options.actor ?? "user", id: "fixture" };
    writeFileSync(entrypoint, source);
    writeFileSync(descriptor, JSON.stringify({
      entrypoint, projectId: "alpha", pluginId: "functions", version: "1",
      routes: [{ operation }], ...options.descriptor,
    }));
    const params = {
      protocol: 1, projectId: "alpha", project: { id: "alpha", active: true },
      pluginId: "functions", version: "1", operation,
      hostContext: {
        projectVerified: true, invocationId: "invocation-fixture",
        auth: { actor, caller: actor, permissions: [{ capability: "database.published.read", resource: "items" }] },
      },
      payload: { name: " room " }, ...options.params,
    };
    const request = options.rawRequest ?? JSON.stringify({ jsonrpc: "2.0", id: "fixture", params });
    const input = options.emptyInput ? "" : [request, ...(options.responses ?? []).map((response) => JSON.stringify(response))].join("\n") + "\n";
    // Exercise the real child script and its VM boundary. In CI the child
    // inherits NODE_V8_COVERAGE, but no production sandbox setting changes.
    const result = spawnSync(process.execPath, ["--experimental-vm-modules", "scripts/function-worker.mjs", descriptor], {
      input, encoding: "utf8", timeout: 15000, maxBuffer: 4 * 1024 * 1024,
    });
    assert.ifError(result.error);
    if (options.invalidDescriptor) {
      assert.notEqual(result.status, 0);
      assert.match(result.stderr, /invalid function descriptor/);
      assert.equal(result.stdout, "");
      return [];
    }
    assert.equal(result.status, 0, result.stderr);
    const frames = result.stdout.trim().split("\n").map((line) => JSON.parse(line) as WorkerFrame);
    assert.deepEqual(frames[0], { ready: true });
    return frames;
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
}

function terminal(frames: WorkerFrame[]) {
  const response = frames.at(-1);
  assert.ok(response?.result);
  assert.equal(response.jsonrpc, "2.0");
  assert.equal(response.result.protocol, 1);
  return response.result;
}

function output(frames: WorkerFrame[]): unknown {
  const response = terminal(frames);
  assert.equal(response.success, true);
  assert.ok(response.payload);
  for (const timing of ["compile_ms", "evaluate_ms", "invoke_ms", "node_entry_ms", "descriptor_ms", "source_ms", "helper_ms", "vm_setup_ms"]) {
    assert.ok(Number.isFinite(response.payload.timings[timing]) && response.payload.timings[timing] >= 0);
  }
  return response.payload.result;
}

function failure(frames: WorkerFrame[]) {
  const response = terminal(frames);
  assert.equal(response.success, false);
  assert.equal(response.errorCode, "function execution failed");
  assert.equal(response.payload, undefined);
  assert.equal(frames.length, 2, "rejected request must not reach host bridge");
}

function calls(frames: WorkerFrame[]): HostCall[] {
  return frames.flatMap((frame) => frame.hostCall ? [frame.hostCall] : []);
}

function response(id: number, value: unknown) {
  return { hostResponse: { id, output: value } };
}

test("function worker preserves verified context and pure helpers without exposing Node", () => {
  const frames = runWorker("export default (input, context) => ({ project: context.project.id, value: context.helpers.call('string.trim', input.name), allowed: context.auth.can('database.published.read', 'items'), denied: context.auth.can('database.published.read', 'other'), frozen: Object.isFrozen(context.auth.permissions) && Object.isFrozen(context.project), node: typeof process, invocation: context.execution.invocationId });");
  assert.equal(frames.at(-1)?.id, "fixture");
  assert.deepEqual(output(frames), {
    project: "alpha", value: "room", allowed: true, denied: false,
    frozen: true, node: "undefined", invocation: "invocation-fixture",
  });
  assert.deepEqual(calls(frames), []);
  assert.deepEqual(runWorker("export default () => null;", { emptyInput: true }), [{ ready: true }]);
  assert.equal(output(runWorker("export default input => input;", { params: { payload: undefined } })), null);
});

test("function worker rejects forged descriptors and invocation identities before execution", () => {
  const source = "export default () => true;";
  for (const descriptor of [
    { pluginId: "other" }, { projectId: "" }, { version: "" },
    { routes: [] }, { routes: [{ operation: "other.call" }] },
  ]) {
    runWorker(source, { descriptor, invalidDescriptor: true });
  }
  for (const params of [
    { protocol: 2 }, { projectId: "beta" }, { project: { id: "beta", active: true } },
    { project: { id: "alpha", active: false } }, { pluginId: "other" }, { version: "2" },
    { operation: "functions.invoke" }, { hostContext: { projectVerified: false } },
    { hostContext: { projectVerified: true, invocationId: "" } }, { payload: "x".repeat(1048576) },
  ]) {
    failure(runWorker(source, { params }));
  }
  failure(runWorker(source, { rawRequest: "not JSON" }));
});

test("function worker restricts published operations and preserves ordered host replies", () => {
  const read = "export default async (_, context) => context.plugins.call('database.records.list', { table: 'items' });";
  const publicFrames = runWorker(read, { actor: "public", responses: [response(1, { rows: [] })] });
  assert.deepEqual(calls(publicFrames), [{ id: 1, operation: "database.records.list", input: { table: "items" } }]);
  assert.deepEqual(output(publicFrames), { rows: [] });
  const denied = "export default async (_, context) => { try { await context.plugins.call('database.records.insert', {}); } catch (error) { return error.message; } };";
  const publicDenied = runWorker(denied, { actor: "public" });
  assert.equal(output(publicDenied), "Published function database operation denied");
  assert.deepEqual(calls(publicDenied), []);
  const operatorDenied = runWorker(denied, { actor: "operator" });
  assert.equal(output(operatorDenied), "Plugin bridge unavailable");
  assert.deepEqual(calls(operatorDenied), []);
  const operations = ["database.records.get", "database.records.insert", "database.records.update", "database.records.delete"];
  const userSource = "export default async (_, context) => Promise.all(" + JSON.stringify(operations) + ".map(operation => context.execute(operation)));";
  const userFrames = runWorker(userSource, { responses: operations.map((_, index) => response(index + 1, index)) });
  assert.deepEqual(calls(userFrames), operations.map((operation, index) => ({ id: index + 1, operation, input: null })));
  assert.deepEqual(output(userFrames), [0, 1, 2, 3]);
  const draft = runWorker("export default async (_, context) => context.plugins.call('example.read', { key: 'value' });", {
    operation: "functions.invoke", actor: "operator", responses: [response(1, { approved: true })],
  });
  assert.deepEqual(calls(draft), [{ id: 1, operation: "example.read", input: { key: "value" } }]);
  assert.deepEqual(output(draft), { approved: true });
  const userDenied = runWorker("export default async (_, context) => { try { await context.execute('database.records.transaction'); } catch (error) { return error.message; } };");
  assert.equal(output(userDenied), "Published function database operation denied");
  assert.deepEqual(calls(userDenied), []);
});

test("function worker bounds plugin calls and rejects malformed host replies", () => {
  const read = "export default async (_, context) => { try { return await context.plugins.call('database.records.list', {}); } catch (error) { return error.message; } };";
  for (const responses of [
    [], [response(2, "wrong call")], [{}], [{ hostResponse: { id: 1, output: "x".repeat(1048576) } }],
  ]) {
    const frames = runWorker(read, { responses });
    assert.equal(output(frames), "Plugin bridge unavailable");
    assert.equal(calls(frames).length, 1);
  }
  const rejected = runWorker(read, { responses: [{ hostResponse: { id: 1, error: "denied by broker" } }] });
  assert.equal(output(rejected), "denied by broker");
  assert.equal(calls(rejected).length, 1);
  // A user-defined toJSON can change a captured JSON.stringify result,
  // but it must not turn malformed serialization into a host operation.
  const malformed = runWorker("export default async (_, context) => { Object.prototype.toJSON = () => null; try { await context.execute('database.records.list', {}); } catch (error) { return error.message; } };");
  assert.equal(output(malformed), "Invalid plugin operation");
  assert.deepEqual(calls(malformed), []);
  const invalidOperation = "export default async (_, context) => { const result = []; for (const operation of [7, '', 'x'.repeat(129)]) { try { await context.execute(operation); } catch (error) { result.push(error.message); } } return result; };";
  const invalid = runWorker(invalidOperation);
  assert.deepEqual(output(invalid), ["Plugin operation must be a string", "Invalid plugin operation", "Invalid plugin operation"]);
  assert.deepEqual(calls(invalid), []);
  const tooLarge = runWorker("export default async (_, context) => { try { await context.execute('database.records.list', 'x'.repeat(262145)); } catch (error) { return error.message; } };");
  assert.equal(output(tooLarge), "Plugin call limit exceeded");
  assert.deepEqual(calls(tooLarge), []);
  const bounded = runWorker("export default async (_, context) => { for (let i=0; i<17; i++) { try { await context.execute('database.records.list', {i}); } catch (error) { return error.message; } } };", {
    responses: Array.from({ length: 16 }, (_, index) => response(index + 1, null)),
  });
  assert.equal(output(bounded), "Plugin call limit exceeded");
  assert.deepEqual(calls(bounded), Array.from({ length: 16 }, (_, index) => ({ id: index + 1, operation: "database.records.list", input: { i: index } })));
});

test("function worker fails closed on imports, code generation, handler failure and resource limits", () => {
  for (const source of [
    "import fs from 'node:fs'; export default () => fs;",
    "export default () => Function('return 1')();",
    "export default 7;",
    "export default () => { throw new Error('fixture'); };",
    "export default () => { while (true) {} };",
    "export default () => new Promise(() => {});",
    "export default () => 'x'.repeat(1048576);",
  ]) {
    failure(runWorker(source));
  }
});

test("published function host-call grace period remains bounded", () => {
  const frames = runWorker("export default async (_, context) => { await context.execute('database.records.list', { table: 'items' }); return new Promise(() => {}); };", {
    responses: [response(1, { rows: [] })],
  });
  assert.deepEqual(calls(frames), [{ id: 1, operation: "database.records.list", input: { table: "items" } }]);
  const result = terminal(frames);
  assert.equal(result.success, false);
  assert.equal(result.errorCode, "function execution failed");
  assert.equal(result.payload, undefined);
});
