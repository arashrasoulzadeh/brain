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
