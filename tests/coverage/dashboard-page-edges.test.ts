import assert from "node:assert/strict";
import { test } from "node:test";
import { authSettingsPage, signupSettingsPage, recordBrowserPage, recordEditPage, tableManagementPage, fileManagementPage, functionManagementPage, workflowManagementPage, liveSessionPage, browserQuickstart } from "../../plugins/dashboard/pages.js";

test("dashboard settings reject malformed configuration and copy approved arrays", () => {
  const auth = { passwordEnabled: true, oidcProviders: ["oidc"], emailRecoveryEnabled: false };
  assert.throws(() => authSettingsPage("alpha", { ...auth, oidcProviders: [""] }), /invalid auth settings/);
  assert.notEqual(authSettingsPage("alpha", auth).settings.oidcProviders, auth.oidcProviders);
  const signup = { enabled: true, allowedDomains: ["example.test"], requireInvite: true };
  for (const domain of ["", "example.test/path"]) {
    assert.throws(() => signupSettingsPage("alpha", { ...signup, allowedDomains: [domain] }), /invalid signup settings/);
  }
  assert.notEqual(signupSettingsPage("alpha", signup).settings.allowedDomains, signup.allowedDomains);
});

test("dashboard record projections expose only approved columns and reject invalid edits", () => {
  const rows = [{ id: "1", name: "fixture", private: "hidden" }];
  assert.throws(() => recordBrowserPage("alpha", "bad/table", rows, ["name"]), /invalid record browser/);
  assert.throws(() => recordBrowserPage("alpha", "items", rows, []), /invalid record browser/);
  assert.deepEqual(recordBrowserPage("alpha", "items", rows, ["name", "missing"]).rows, [{ name: "fixture" }]);
  for (const [id, version, columns] of [["", 0, ["name"]], ["1", 0.5, ["name"]], ["1", -1, ["name"]], ["1", 0, []]] as const) {
    assert.throws(() => recordEditPage("alpha", "items", id, version, rows[0], columns), /invalid record edit/);
  }
  assert.deepEqual(recordEditPage("alpha", "items", "1", 0, rows[0], ["name"]).patch, { name: "fixture" });
  assert.throws(() => tableManagementPage("alpha", ["bad/table"]), /invalid table management/);
  assert.deepEqual(tableManagementPage("alpha", ["items"]).tables, ["items"]);
});

test("dashboard management pages reject invalid summaries and preserve optional metadata", () => {
  const file = { objectId: "file", size: 1, status: "pending" };
  for (const patch of [{ objectId: "" }, { size: 0.5 }, { size: -1 }]) {
    assert.throws(() => fileManagementPage("alpha", [{ ...file, ...patch }]), /invalid file management/);
  }
  assert.deepEqual(fileManagementPage("alpha", [file]).files, [file]);
  const fn = { id: "sample", version: 1, status: "active" };
  for (const patch of [{ id: "" }, { version: 0.5 }, { status: "" }]) {
    assert.throws(() => functionManagementPage("alpha", [{ ...fn, ...patch }]), /invalid function management/);
  }
  assert.deepEqual(functionManagementPage("alpha", [fn]).functions, [fn]);
  const workflow = { id: "workflow", status: "active" };
  for (const patch of [{ id: "" }, { status: "" }, { lastRunAt: Infinity }]) {
    assert.throws(() => workflowManagementPage("alpha", [{ ...workflow, ...patch }]), /invalid workflow management/);
  }
  assert.deepEqual(workflowManagementPage("alpha", [workflow, { ...workflow, lastRunAt: 0 }]).workflows, [workflow, { ...workflow, lastRunAt: 0 }]);
  const live = { id: "room", kind: "game", status: "active", participantCount: 2 };
  for (const patch of [{ id: "" }, { kind: "" }, { status: "" }, { participantCount: -1 }, { participantCount: 0.5 }]) {
    assert.throws(() => liveSessionPage("alpha", [{ ...live, ...patch }]), /invalid live sessions/);
  }
  assert.deepEqual(liveSessionPage("alpha", [live]).sessions, [live]);
  assert.throws(() => browserQuickstart("alpha", "file:///tmp/fixture"), /invalid browser quickstart/);
  assert.equal(browserQuickstart("alpha", "http://localhost:8080/path").apiOrigin, "http://localhost:8080");
});
