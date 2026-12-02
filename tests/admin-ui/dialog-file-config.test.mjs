import assert from "node:assert/strict";
import { test } from "node:test";
import { app, h, act, mount, find, button, click, change, submit, text, stubFetch, json } from "./dom-harness.mjs";

const { AdminDialog, AdminProgress } = app("components/admin-dialog.tsx");
const { AdminConfigForm } = app("components/admin-config-form.tsx");
const { FileUploadField, FileDownloadResult } = app("components/admin-file-controls.tsx");
const { ADMIN_FILE_LIMIT } = app("lib/admin-file-data.ts");

test("native admin dialog restores focus and prevents cancellation while busy", async () => {
  let closed = 0;
  function Fixture() {
    const [open, setOpen] = globalThis.React.useState(false);
    const [busy, setBusy] = globalThis.React.useState(false);
    return h("div", null, h("button", { onClick: () => setOpen(true) }, "Open fixture"),
      open && h(AdminDialog, { title: "Fixture", scope: "alpha", busy,
        onClose: () => { closed++; setOpen(false); } },
        h("button", { onClick: () => setBusy(true) }, "Begin"),
        h("button", { onClick: () => setBusy(false) }, "Finish")));
  }
  await mount(Fixture);
  const trigger = button("Open fixture");
  trigger.focus();
  await click(trigger);
  const dialog = find("dialog");
  assert.equal(dialog.hasAttribute("open"), true);
  assert.equal(document.getElementById(dialog.getAttribute("aria-labelledby")).textContent, "Fixture");
  await click(button("Begin"));
  assert.equal(find('[aria-label="Close dialog"]').disabled, true);
  assert.equal(find(".admin-dialog-body").getAttribute("aria-busy"), "true");
  const denied = new window.Event("cancel", { bubbles: true, cancelable: true });
  await act(async () => dialog.dispatchEvent(denied));
  assert.equal(denied.defaultPrevented, true);
  assert.equal(closed, 0);
  await click(button("Finish"));
  const allowed = new window.Event("cancel", { bubbles: true, cancelable: true });
  await act(async () => dialog.dispatchEvent(allowed));
  assert.equal(allowed.defaultPrevented, true);
  assert.equal(closed, 1);
  assert.equal(document.querySelector("dialog"), null);
  assert.equal(document.activeElement, trigger);
  await mount(AdminProgress, { label: "Saving", percent: 42.6 });
  assert.equal(find("progress").value, 42.6);
  assert.match(text(), /Saving · 43%/);
  await mount(AdminProgress, { label: "Waiting" });
  assert.equal(find("progress").hasAttribute("value"), false);
});

test("configuration form converts file limits and reports refresh failure after a successful save", async () => {
  const calls = [];
  let refreshes = 0;
  stubFetch((url, init) => { calls.push({ url, body: JSON.parse(init.body) }); return json({ status: "success" }); });
  const props = { token: "fixture-token", projectID: "alpha", pluginID: "files", version: "2",
    schema: { maxUploadBytes: "int", apiToken: "string", password: "string", signingSecret: "string", enabled: "bool", title: "string" },
    configuredFields: ["apiToken"], publicConfig: { title: "visible", enabled: true },
    onSaved: async () => { refreshes++; throw new Error("refresh unavailable"); } };
  await mount(AdminConfigForm, props);
  assert.match(text(), /100 MB \(default\)/);
  assert.match(text(), /Configured \(hidden\)/);
  assert.match(text(), /visible/);
  await click(button("Edit settings"));
  assert.equal(document.querySelectorAll('input[type="password"]').length, 3);
  assert.equal(find('input[type="number"]').placeholder, "100");
  assert.equal(find('input[type="text"]').placeholder, "visible");
  await submit(find("form"));
  assert.equal(calls.length, 0);
  await change(find('input[type="number"]'), "0");
  await submit(find("form"));
  assert.match(text(), /File limit must be greater than zero/);
  assert.equal(calls.length, 0);
  await change(find('input[type="number"]'), "0.001024");
  await submit(find("form"));
  assert.equal(calls.length, 0);
  await click(button("Confirm settings"));
  assert.deepEqual(calls, [{ url: "/alpha/admin/actions", body: { operation: "plugin.configure", project_id: "alpha", plugin_id: "files", version: "2", values: { maxUploadBytes: 1024 }, confirmed: true } }]);
  assert.equal(refreshes, 1);
  assert.match(text(), /Configuration saved; refresh failed: Error: refresh unavailable/);
  await click(find('[aria-label="Close dialog"]'));
  assert.equal(document.querySelector("dialog"), null);
  await mount(AdminConfigForm, { ...props, configuredFields: ["maxUploadBytes"], maxUploadBytes: 1024 });
  assert.match(text(), /0\.001024 MB/);
  assert.doesNotMatch(text(), /0\.001024 MB \(default\)/);
});

test("file upload controls distinguish text, absent files, rejected sizes and binary transfer", async () => {
  const binary = [], data = [];
  function Fixture() {
    const [value, setValue] = globalThis.React.useState("");
    return h(FileUploadField, { value, disabled: false, limit: 50000, onData: next => { data.push(next); setValue(next); },
      onFile: () => assert.fail("unexpected legacy file read"), onBinary: file => { binary.push(file); setValue("binary"); },
      onReading: () => assert.fail("unexpected file reading"), onProgress: () => assert.fail("unexpected file progress") });
  }
  await mount(Fixture);
  await click(button("Choose a file"));
  const pick = async file => {
    const input = find('input[type="file"]');
    Object.defineProperty(input, "files", { configurable: true, value: file ? [file] : [] });
    await act(async () => input.dispatchEvent(new window.Event("change", { bubbles: true })));
  };
  await pick(undefined);
  assert.equal(binary.length, 0);
  await pick(new window.File([new Uint8Array(50001)], "large.bin"));
  assert.match(text(), /Choose a file of 0\.05 MB or less/);
  assert.equal(binary.length, 0);
  const file = new window.File([new Uint8Array(ADMIN_FILE_LIMIT + 1)], "binary.bin", { type: "application/octet-stream" });
  await pick(file);
  assert.deepEqual(binary, [file]);
  assert.match(text(), /binary.bin.*ready to upload/);
  await click(button("Enter text"));
  assert.equal(document.querySelector('input[type="file"]'), null);
  await change(find("textarea"), "typed");
  assert.equal(data.at(-1), "typed");
  await click(button("Enter text"));
  assert.equal(find("textarea").value, "typed");
  await click(button("Choose a file"));
  assert.equal(data.at(-1), "");
  assert.doesNotMatch(text(), /ready to upload/);
});

test("file download rendering rejects malformed results and distinguishes binary and text metadata", async () => {
  const contribution = { projectID: "alpha", pluginID: "files", version: "1" };
  for (const result of [null, 1, {}, { key: 1, data: "text" }, { key: "file", data: 1 }]) {
    await mount(FileDownloadResult, { result, contribution });
    assert.match(text(), /Invalid file response/);
  }
  await mount(FileDownloadResult, { result: { key: "file", data: "é" }, contribution });
  assert.match(text(), /file · 2 bytes/);
  assert.ok(button("Save file"));
  await mount(FileDownloadResult, { result: { key: "file", data: "data:application/octet-stream;base64,AP8=", metadata: { filename: "fixture.bin", size_bytes: 2 } }, contribution });
  assert.match(text(), /fixture.bin · 2 bytes/);
  assert.match(text(), /size bytes/);
  assert.ok(button("Save original file"));
  assert.ok(button("Save stored text"));
  await mount(FileDownloadResult, { result: { key: "file", streamed: true }, contribution });
  await click(button("Save original file"));
  assert.match(text(), /Sign in to download/);
});
