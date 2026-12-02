import assert from "node:assert/strict";
import { test } from "node:test";
import { createInvocationCommitStore, createInvocationRequest, loadDeclaredInputs, validateInvocationResult, parseInvocationResult, validateWriteIntents, executeFixture } from "../../plugins/functions/invocation.js";
import type { FunctionInvocationRequest, FunctionInvocationResult, FunctionWriteIntent } from "../../plugins/functions/invocation.js";
import { createApprovalStore, createFunctionDraftStore, createFunctionPublicationStore, createSharedPackageStore, publishSharedHelperArtifact, validateStaleInputVersions } from "../../plugins/functions/publication.js";
import { rejectPluginCredentials, rejectPluginHostResources, rejectSandboxEscapeAttempt, authorizeDeploymentPlugin, createDeploymentHookSet, validateSourceProject } from "../../plugins/functions/sandbox.js";
import { registerProjectWorkflowAction, redactRunStatus, runProjectWorkflow } from "../../plugins/functions/workflow.js";
import type { ProjectWorkflowAction } from "../../plugins/functions/workflow.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("function request, result and write intent validation rejects malformed inputs", () => {
  const request = { projectId: "alpha", functionId: "sample", version: "1", inputs: { name: "test" }, idempotencyKey: "retry" };
  for (const patch of [{ functionId: "" }, { version: "" }, { idempotencyKey: "" }, { inputs: null }, { inputs: 1 }]) {
    assert.throws(() => createInvocationRequest({ ...request, ...patch } as FunctionInvocationRequest), /invalid function invocation request/);
  }
  assert.notEqual(createInvocationRequest(request).inputs, request.inputs);
  for (const value of [null, 1]) {
    assert.throws(() => loadDeclaredInputs(value as unknown as Record<string, unknown>, ["name"]), /invalid input declaration/);
  }
  assert.throws(() => loadDeclaredInputs(request.inputs, ["bad/name"]), /invalid input declaration/);
  assert.throws(() => loadDeclaredInputs(request.inputs, ["missing"]), /declared input missing/);
  assert.deepEqual(loadDeclaredInputs(request.inputs, ["name"]), request.inputs);
  const result = { success: true, output: 1, diagnostics: [] };
  for (const patch of [{ success: 1 }, { diagnostics: Array(21).fill("x") }, { diagnostics: ["x".repeat(4097)] },
    { error: "failure" }, { success: false }]) {
    assert.throws(() => validateInvocationResult({ ...result, ...patch } as FunctionInvocationResult), /invalid function invocation result/);
  }
  for (const invalid of [null, 1, {}, { ...result, extra: true }]) assert.throws(() => parseInvocationResult(invalid));
  assert.deepEqual(parseInvocationResult(result), result);
  for (const intent of [null, { operation: "other", path: "items" }, ...["", "a/../b", "/a", "a/", "a//b"].map(path => ({ operation: "set", path }))]) {
    assert.throws(() => validateWriteIntents([intent as FunctionWriteIntent], ["items"]), /invalid write intent/);
  }
  assert.throws(() => validateWriteIntents([{ operation: "set", path: "other" }], ["items"]), /not declared/);
  const intents: FunctionWriteIntent[] = [{ operation: "set", path: "items", value: 1 }, { operation: "delete", path: "items" }];
  const accepted = validateWriteIntents(intents, ["items"]);
  assert.deepEqual(accepted, intents);
  assert.notEqual(accepted[0], intents[0]);
  assert.deepEqual(executeFixture(() => { throw "failure"; }), { success: false, error: "fixture execution failed", diagnostics: [] });
});

test("publication stores reject invalid drafts, approvals, versions and shared helper artifacts", () => {
  const approvals = createApprovalStore();
  assert.throws(() => approvals.request("", "alice"), /invalid approval/);
  assert.throws(() => approvals.request("run", ""), /invalid approval/);
  approvals.request("run", "alice");
  assert.throws(() => approvals.request("run", "bob"), /invalid approval/);
  assert.equal(approvals.approve("missing", "bob"), false);
  assert.equal(approvals.approve("run", ""), false);
  assert.equal(approvals.approve("run", "alice"), false);
  assert.equal(approvals.approve("run", "bob"), true);
  assert.equal(approvals.approve("run", "charlie"), false);
  assert.equal(approvals.isApproved("missing"), false);
  const drafts = createFunctionDraftStore();
  for (const [id, source, time] of [["", "code", 1], ["sample", "", 1], ["sample", "code", Infinity]] as const) {
    assert.throws(() => drafts.save("alpha", id, source, time), /invalid function draft/);
  }
  const draft = drafts.save("alpha", "sample", "package main", 1);
  assert.equal(drafts.get("beta", "sample"), undefined);
  const publications = createFunctionPublicationStore();
  assert.equal(publications.active("alpha", "sample"), undefined);
  assert.equal(publications.get("alpha", "sample", 1), undefined);
  for (const patch of [{ functionId: "" }, { source: "" }]) {
    assert.throws(() => publications.publish({ ...draft, ...patch }, "sha256:abcd", "go1.25", 2), /invalid function publication/);
  }
  for (const [digest, toolchain, time] of [["bad", "go1.25", 2], ["sha256:abcd", "bad", 2], ["sha256:abcd", "go1.25", NaN]] as const) {
    assert.throws(() => publications.publish(draft, digest, toolchain, time), /invalid function publication/);
  }
  assert.equal(publications.publish(draft, "sha256:abcd", "go1.25", 2).version, 1);
  assert.equal(publications.publish(draft, "sha256:ef01", "go1.25.1", 3).version, 2);
  assert.equal(publications.get("alpha", "sample", 99), undefined);
  for (const [id, version] of [["", 1], ["sample", 0.5], ["sample", 0]] as const) {
    assert.throws(() => publications.rollback("alpha", id, version), /invalid function rollback/);
  }
  assert.throws(() => publications.rollback("alpha", "sample", 99), /not found/);
  assert.equal(publications.rollback("alpha", "sample", 1).version, 1);
  const shared = createSharedPackageStore();
  assert.throws(() => shared.save("alpha", "", "code"), /invalid shared package/);
  assert.throws(() => shared.save("alpha", "helper", ""), /invalid shared package/);
  assert.throws(() => shared.load("alpha", "missing"), /not found/);
  for (const [id, source] of [["", "package helper"], ["helper", "package other"]]) {
    assert.throws(() => publishSharedHelperArtifact("alpha", id, source, "sha256:abcd", "go1.25", 4, publications.publish), /invalid shared helper artifact/);
  }
  for (const expected of [{ "bad/name": 1 }, { name: 0.5 }, { name: -1 }, { name: 2 }]) {
    assert.throws(() => validateStaleInputVersions({ name: 1 }, expected as unknown as Record<string, number>), /stale input version/);
  }
  validateStaleInputVersions({ name: 1 }, { name: 1 });
});

test("sandbox validates recursive credential and host resource boundaries and rejects malformed URI encodings", () => {
  rejectPluginCredentials([null, 1, { safe: ["value"] }]);
  rejectPluginHostResources([null, 1, { safe: ["value"] }]);
  assert.throws(() => rejectPluginCredentials([{ nested: { token: "fixture" } }]), /host-owned/);
  for (const input of [[{ docker: "fixture" }], [{ path: "/var/run/fixture" }], [{ path: "/run/fixture" }]]) {
    assert.throws(() => rejectPluginHostResources(input), /host-owned/);
  }
  for (const value of ["%", "", "a%00b", "a/../b", "/tmp/file", "C:\\file", "https://example.test"]) {
    assert.throws(() => rejectSandboxEscapeAttempt(value), /sandbox escape attempt rejected/);
  }
  rejectSandboxEscapeAttempt("relative/file");
  assert.throws(() => validateSourceProject("", ""), /cross-project/);
  for (const [plugin, version] of [["", "1"], ["deploy", ""], ["deploy", "1"]]) {
    assert.throws(() => authorizeDeploymentPlugin(new Set(), "alpha", plugin, version), /grant required/);
  }
  const hook = () => {};
  const hooks = { test: hook, build: hook, preflight: hook, postDeploy: hook };
  for (const key of ["test", "build", "preflight", "postDeploy"] as const) {
    assert.throws(() => createDeploymentHookSet({ ...hooks, [key]: undefined }), /all deployment hooks/);
  }
  assert.deepEqual(createDeploymentHookSet(hooks), hooks);
});

test("workflow action registration and status redaction enforce input boundaries", () => {
  const actions = new Map<string, ProjectWorkflowAction>();
  const action = { projectId: "alpha", id: "sample", operation: "notify.owner", capability: "workflow.project" };
  for (const patch of [{ id: "bad/name" }, { operation: "" }, { capability: "" }]) {
    assert.throws(() => registerProjectWorkflowAction(actions, { ...action, ...patch }), /invalid project workflow action/);
  }
  assert.deepEqual(redactRunStatus([null, 1, { nested: [{ apiKey: "fixture", status: "ok" }] }]),
    [null, 1, { nested: [{ apiKey: "[redacted]", status: "ok" }] }]);
  const context: PluginContext = { project: { id: "alpha", active: true }, plugin: { id: "functions", version: "1" },
    execution: { operation: "functions.invoke" }, plugins: { observe: { fire() {} } } };
  assert.throws(() => runProjectWorkflow(context, createInvocationCommitStore(), "", () => 1, 1), /idempotency key required/);
});
