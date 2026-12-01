import assert from "node:assert/strict";
import { test } from "node:test";
import { FormAuditRecorder, FormAuditReader } from "../../plugins/dashboard/audit.js";
import { customViewOrigin, restrictedFrame, validateBridgeMessage, validateCsrfToken } from "../../plugins/dashboard/bridge.js";
import { createViewReplacementRegistry, customAdminView, pluginHealthContribution, projectOverviewContribution, hostOwnedAdminView } from "../../plugins/dashboard/views.js";
import { createScheduleStore, createRecordChangeTriggerStore } from "../../plugins/functions/scheduling.js";
import type { FormAudit } from "../../plugins/dashboard/types.js";

test("dashboard audit rejects malformed identity, action and time, and isolates returned entries", () => {
  const entries: FormAudit[] = [];
  const recorder = new FormAuditRecorder(entries);
  const reader = new FormAuditReader(entries);
  for (const [project, actor, action, time] of [
    ["bad/project", "alice", "update", 1], ["alpha", "", "update", 1],
    ["alpha", "alice", "", 1], ["alpha", "alice", "update", NaN],
    ["alpha", "alice", "update", Infinity],
  ] as const) {
    assert.throws(() => recorder.record(project, actor, action, time), /invalid form audit/);
  }
  assert.deepEqual(entries, []);
  recorder.record("alpha", "alice", "update", 1);
  recorder.record("beta", "bob", "create", 2);
  const result = reader.list("alpha");
  assert.deepEqual(result, [{ projectId: "alpha", actorId: "alice", action: "update", occurredAt: 1 }]);
  assert.notEqual(result[0], entries[0]);
  assert.deepEqual(reader.list("other"), []);
});

test("dashboard bridge rejects recursive credential fields and mismatched execution identities", () => {
  const context = { projectId: "alpha", invocationId: "invocation" };
  const msg = { protocol: 1, ...context, operation: "read" };
  const validate = (message: unknown, ctx = context) => validateBridgeMessage(message, ctx, ["read"]);
  for (const payload of [null, 1, "safe", [], [{ title: "safe" }, [null, { enabled: true }]]]) {
    assert.deepEqual(validate({ ...msg, payload }), { ...msg, payload });
  }
  for (const key of ["accessToken", "secret", "password", "credential", "api_key", "confirmation", "destructive"]) {
    assert.throws(() => validate({ ...msg, payload: [{ nested: { [key]: "private" } }] }), /invalid bridge message/);
  }
  for (const invalid of [null, 1, { ...msg, protocol: 2 }, { ...msg, projectId: "other" },
    { ...msg, invocationId: "other" }, { ...msg, operation: 1 }, { ...msg, operation: "" },
    { ...msg, operation: "write" }, { ...msg, extra: true }]) {
    assert.throws(() => validate(invalid), /invalid bridge message/);
  }
  assert.throws(() => validate(msg, { ...context, projectId: "" }), /invalid bridge message/);
  assert.throws(() => validate(msg, { ...context, invocationId: "" }), /invalid bridge message/);
  for (const [expected, provided] of [["", ""], ["abc", ""], ["abc", "ab"], ["abc", "abd"]]) {
    assert.throws(() => validateCsrfToken(expected, provided), /csrf validation failed/);
  }
  validateCsrfToken("abc", "abc");
  for (const origin of ["http://example.test", "file:///tmp/test"]) {
    assert.throws(() => customViewOrigin(origin, "alpha"), /invalid custom view origin/);
    assert.throws(() => restrictedFrame(origin, "alpha", "/view"), /invalid restricted frame/);
  }
  assert.throws(() => customViewOrigin("https://example.test", " "), /invalid custom view origin/);
  assert.throws(() => restrictedFrame("https://example.test", " ", "/view"), /invalid restricted frame/);
  assert.throws(() => restrictedFrame("https://example.test", "alpha", "view"), /invalid restricted frame/);
  assert.deepEqual(restrictedFrame("https://example.test/path", "alpha", "/view"), { src: "https://example.test/view", projectId: "alpha", sandbox: "allow-scripts" });
});

test("dashboard views validate project and require exact replacement authorization before auditing", () => {
  const registry = createViewReplacementRegistry();
  for (const args of [["", "overview", "plugin"], ["alpha", "", "plugin"], ["alpha", "overview", ""]]) {
    assert.throws(() => registry.activate(args[0], args[1], args[2]), /invalid view replacement/);
  }
  assert.deepEqual(registry.activate("alpha", "overview", "plugin"), { projectId: "alpha", view: "overview", pluginId: "plugin" });
  assert.equal(registry.active("alpha", "overview"), "plugin");
  assert.equal(registry.active("beta", "overview"), undefined);
  const deniedAudit = () => { throw new Error("unexpected audit"); };
  assert.throws(() => registry.submit("", "alpha", "overview", () => true, deniedAudit), /host project context mismatch/);
  assert.throws(() => registry.submit("alpha", "beta", "overview", () => true, deniedAudit), /host project context mismatch/);
  assert.throws(() => registry.submit("alpha", "alpha", "overview", () => false, deniedAudit), /authorization denied/);
  assert.throws(() => registry.submit("alpha", "alpha", "missing", () => true, deniedAudit), /replacement not found/);
  const calls: unknown[] = [];
  assert.deepEqual(registry.submit("alpha", "alpha", "overview", (p, v) => p === "alpha" && v === "overview",
    (...args) => { calls.push(args); }), { projectId: "alpha", view: "overview", pluginId: "plugin" });
  assert.deepEqual(calls, [["alpha", "overview", "plugin"]]);
  for (const view of [customAdminView, pluginHealthContribution, projectOverviewContribution, hostOwnedAdminView]) {
    assert.equal(view("alpha").projectId, "alpha");
    assert.throws(() => view("bad/project"));
  }
});

test("function schedule and trigger stores reject invalid time, version and cross-project claims", () => {
  const schedules = createScheduleStore();
  const cron = "* * * * *";
  for (const [id, expression, time] of [["", cron, 1], ["sample", "*", 1], ["sample", cron, -1], ["sample", cron, 0.5]] as const) {
    assert.throws(() => schedules.add("alpha", id, expression, time), /invalid schedule/);
  }
  schedules.add("alpha", "sample", cron, 10);
  schedules.add("alpha", "sample", cron, 20);
  schedules.add("beta", "sample", cron, 30);
  for (const [worker, now, lease] of [["", 10, 1], ["worker", 0.5, 1], ["worker", 10, 0.5], ["worker", 10, 0]] as const) {
    assert.throws(() => schedules.claim("alpha", "sample", worker, now, lease), /invalid schedule claim/);
  }
  assert.equal(schedules.claim("alpha", "sample", "worker", 9, 1), false);
  assert.equal(schedules.claim("alpha", "missing", "worker", 30, 1), false);
  assert.equal(schedules.claim("other", "sample", "worker", 30, 1), false);
  assert.equal(schedules.claim("alpha", "sample", "worker", 10, 1), true);
  for (const [id, utc] of [["", "2026-01-01T00:00:00.000Z"], ["sample", "2026-01-01"], ["sample", "2026-99-99T00:00:00.000Z"]]) {
    assert.throws(() => schedules.recordOccurrence("alpha", id, utc), /invalid UTC occurrence/);
  }
  assert.equal(schedules.enqueueLatestMissed("alpha", "missing", 30), undefined);
  assert.equal(schedules.enqueueLatestMissed("alpha", "sample", 9), undefined);
  assert.equal(schedules.enqueueLatestMissed("alpha", "sample", 30)?.dueAt, 20);
  assert.equal(schedules.enqueueLatestMissed("alpha", "sample", 30), undefined);
  for (const now of [-1, 0.5]) assert.throws(() => schedules.enqueueLatestMissed("alpha", "sample", now), /invalid schedule time/);
  for (const [id, version, now] of [["", 1, 1], ["sample", 0, 1], ["sample", 1.5, 1], ["sample", 1, -1], ["sample", 1, 0.5]] as const) {
    assert.throws(() => schedules.enqueueVersion("alpha", id, version, now), /invalid function enqueue/);
  }
  const triggers = createRecordChangeTriggerStore();
  for (const [collection, operation, id, version] of [["", "insert", "sample", 1], ["items", "", "sample", 1], ["items", "insert", "", 1], ["items", "insert", "sample", 0], ["items", "insert", "sample", 1.5]] as const) {
    assert.throws(() => triggers.add("alpha", collection, operation, { functionId: id, version }), /invalid record trigger/);
  }
  const trigger = triggers.add("alpha", "items", "insert", { functionId: "sample", version: 1 });
  assert.deepEqual(triggers.dispatch("alpha", "items", "insert", true), [trigger]);
  assert.deepEqual(triggers.dispatch("alpha", "items", "insert", true, ["sample"]), []);
  assert.deepEqual(triggers.dispatch("alpha", "items", "insert", false), []);
  assert.deepEqual(triggers.match("beta", "items", "insert"), []);
  assert.deepEqual(triggers.match("alpha", "other", "insert"), []);
  assert.deepEqual(triggers.match("alpha", "items", "update"), []);
});
