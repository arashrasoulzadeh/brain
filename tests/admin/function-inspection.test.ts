import assert from "node:assert/strict";
import { test } from "node:test";
import {
  MAX_FUNCTION_SOURCE_BYTES,
  curlCommandForFunction,
  diffSourceLines,
  extractFunctionMethod,
  functionInput,
  functionMethods,
  functionNameError,
  functionPermissions,
  functionTemplate,
  functionTemplateCatalog,
  functionVersion,
  preflightSourceChecks,
  publishedDatabasePermissions,
  sourceByteLength,
  studioSnippets,
} from "../../admin-nextjs/app/lib/function-studio.js";
import {
  failureReasonSummary,
  filterFunctionDrafts,
  filterFunctionLogs,
  functionCatalogPage,
  functionCatalogRows,
  functionCatalogSummary,
  functionLogDistribution,
  functionLogMetrics,
  projectFunctionRecords,
} from "../../admin-nextjs/app/lib/function-inspection.js";
test("function list filters name, publication and visibility without changing input", () => {
  const drafts = [{ name: "Zulu" }, { name: "Alpha", public: true, published_at: "2026-01-01" }, { name: "Beta", public: true }];
  assert.deepEqual(filterFunctionDrafts(drafts, "", "", "").map(x => x.name), ["Alpha", "Beta", "Zulu"]);
  assert.deepEqual(filterFunctionDrafts(drafts, " AL ", "public", "published"), [drafts[1]]);
  assert.deepEqual(filterFunctionDrafts(drafts, "", "private", "draft"), [drafts[0]]);
  assert.deepEqual(filterFunctionDrafts(drafts, "missing", "", ""), []);
  assert.equal(drafts[0].name, "Zulu");
});
test("log filtering and metrics use the loaded execution records", () => {
  const logs = [
    { status: "SUCCESS", duration_ms: 10, created_at: "2026-01-01", request_id: "abc" },
    { status: "failure", duration_ms: 90, created_at: "2026-01-03", error: "Denied" },
    { status: "success", duration_ms: 20, created_at: "2026-01-02", method: "GET" },
  ];
  assert.deepEqual(filterFunctionLogs(logs, "", "all"), [logs[1], logs[2], logs[0]]);
  assert.deepEqual(filterFunctionLogs(logs, " DENIED ", "failure"), [logs[1]]);
  assert.deepEqual(filterFunctionLogs(logs, "abc", "success"), [logs[0]]);
  assert.deepEqual(filterFunctionLogs(logs, "GET", "success"), [logs[2]]);
  assert.deepEqual(functionLogMetrics(logs), { successful: 2, average: 40, p95: 90 });
  assert.deepEqual(functionLogMetrics([]), { successful: 0, average: null, p95: null });
});

test("function catalog counts only authorized project records and keeps publication independent of visibility", () => {
  const records = [
    { project_id: "dev", name: "alpha", source: "secret source", created_at: "2026-01-01", public: true, method: "GET", version: 1 },
    { project_id: "dev", name: "beta", created_at: "2026-01-02", published_at: "2026-01-03", public: false, method: "POST", version: 3 },
    { project_id: "other", name: "outside", created_at: "2026-01-04", public: true },
  ];
  const scoped = projectFunctionRecords(records, "dev");
  assert.equal(scoped.length, 2);
  assert.equal("source" in scoped[0], false);
  assert.deepEqual(functionCatalogSummary(scoped), { total: 2, published: 1, unpublished: 1, public: 1 });
  assert.deepEqual(functionCatalogRows(scoped, { query: "", visibility: "private", publication: "published", method: "POST", sort: "newest" }).map(row => row.name), ["beta"]);
  assert.deepEqual(functionCatalogRows(scoped, { query: "", visibility: "", publication: "", method: "", sort: "version" }).map(row => row.name), ["beta", "alpha"]);
  assert.deepEqual(functionCatalogPage(scoped, 9, 1), { page: 1, pages: 2, start: 2, end: 2, rows: [scoped[1]] });
  assert.deepEqual(functionCatalogPage([], 9, 10), { page: 0, pages: 1, start: 0, end: 0, rows: [] });
  assert.equal(records[0].name, "alpha");
});

test("studio templates and input checks follow the host function contract", () => {
  for (const method of functionMethods) {
    for (const template of ["echo", "health", "transform"] as const) {
      const source = functionTemplate(template, method);
      assert.match(source, new RegExp("method: '" + method + "'"));
      assert.match(source, /export default async function handler/);
    }
  }
  assert.equal(functionNameError("hello-world"), "");
  assert.notEqual(functionNameError("2bad"), "");
  assert.notEqual(functionNameError("bad/name"), "");
  assert.equal(functionVersion("3"), 3);
  assert.equal(functionVersion("1.5"), undefined);
  assert.equal(functionVersion("0"), undefined);
  assert.deepEqual(functionPermissions("functions.invoke, , functions.invoke, tables.read"), ["functions.invoke", "tables.read"]);
  assert.deepEqual(functionInput('{"x":1}'), { x: 1 });
  assert.equal(functionInput("null"), null);
  assert.throws(() => functionInput("{"), /valid JSON/);
});

test("published database scope distinguishes pinned, revoked and pending grants", () => {
  const read = "database.published.read:test";
  const update = "database.published.update:test";
  const insert = "database.published.insert:test";
  assert.deepEqual(publishedDatabasePermissions([read, update, "database.records.read", "database.published.read:*", "database.published.read:_brain_private"], read + "\n" + insert), [
    { permission: insert, status: "revoked" },
    { permission: read, status: "pinned" },
    { permission: update, status: "republish" },
  ]);
  assert.deepEqual(publishedDatabasePermissions([], undefined), []);
  assert.deepEqual(publishedDatabasePermissions([read, read], undefined), [{ permission: read, status: "republish" }]);
});

test("studio preflight, diff, curl, snippets and extended templates follow host contracts", () => {
  assert.equal(functionTemplateCatalog.length, 5);
  assert.ok(studioSnippets.length >= 4);
  for (const item of functionTemplateCatalog) {
    const src = functionTemplate(item.id, item.defaultMethod);
    assert.equal(extractFunctionMethod(src), item.defaultMethod);
    assert.ok(preflightSourceChecks(src).every(check => check.ok), item.id);
    assert.ok(sourceByteLength(src) > 0 && sourceByteLength(src) < MAX_FUNCTION_SOURCE_BYTES);
  }
  assert.equal(extractFunctionMethod("export default () => null"), null);
  const badChecks = preflightSourceChecks("import fs from 'node:fs';\nconst x = 1;");
  assert.equal(badChecks.find(c => c.id === "export-default")?.ok, false);
  assert.equal(badChecks.find(c => c.id === "method-config")?.ok, false);
  assert.equal(badChecks.find(c => c.id === "sandbox-safe")?.ok, false);
  assert.equal(preflightSourceChecks("").find(c => c.id === "non-empty")?.ok, false);
  assert.equal(preflightSourceChecks("a".repeat(MAX_FUNCTION_SOURCE_BYTES + 1)).find(c => c.id === "non-empty")?.ok, false);

  const same = diffSourceLines("a\nb", "a\nb");
  assert.deepEqual(same.map(l => l.kind), ["same", "same"]);
  const changed = diffSourceLines("line1\nold\nline3", "line1\nnew\nline3\nextra");
  assert.deepEqual(changed.map(l => `${l.kind}:${l.line}`), ["same:line1", "remove:old", "add:new", "same:line3", "add:extra"]);
  const bigA = Array.from({ length: 501 }, (_, i) => `a${i}`).join("\n");
  const bigB = Array.from({ length: 501 }, (_, i) => `b${i}`).join("\n");
  const bigDiff = diffSourceLines(bigA, bigB);
  assert.equal(bigDiff.length, 1002);

  assert.equal(curlCommandForFunction("https://brain.test/dev/functions/hi", "GET"), 'curl -fsS "https://brain.test/dev/functions/hi"');
  assert.match(curlCommandForFunction("https://brain.test/dev/functions/hi", "POST", '{"a":"it\'s"}'), /it'\\''s/);
});

test("log distribution and failure reason summary aggregate loaded execution logs", () => {
  const logs = [
    { status: "success", duration_ms: 10, created_at: "2026-01-01" },
    { status: "failed", duration_ms: 40, created_at: "2026-01-02", reason: "timeout" },
    { status: "failed", duration_ms: 80, created_at: "2026-01-03", error: "timeout" },
    { status: "failed", duration_ms: 20, created_at: "2026-01-04", message: "denied" },
    { status: "failed", duration_ms: 30, created_at: "2026-01-05" },
  ];
  assert.deepEqual(functionLogDistribution(logs), { total: 5, successful: 1, failed: 4, min: 10, p50: 30, p95: 80, max: 80 });
  assert.deepEqual(functionLogDistribution([]), { total: 0, successful: 0, failed: 0, min: null, p50: null, p95: null, max: null });
  assert.deepEqual(failureReasonSummary(logs), [
    { reason: "timeout", count: 2 },
    { reason: "denied", count: 1 },
    { reason: "Execution failed", count: 1 },
  ]);
});
