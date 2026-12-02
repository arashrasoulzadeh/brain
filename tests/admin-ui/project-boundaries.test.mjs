import assert from "node:assert/strict";
import { test } from "node:test";
import { app, h, mount, rerender, change, find } from "./dom-harness.mjs";

const Layout = app("[project]/ui/layout.tsx").default;
const Template = app("[project]/ui/template.tsx").default;

test("project layout rejects reserved and malformed route identities", async () => {
  const children = h("p", null, "Project fixture");
  for (const project of ["", "_system", "../other", "two/projects", "project space", "-invalid"]) {
    await assert.rejects(() => Layout({ children, params: Promise.resolve({ project }) }),
      error => typeof error.digest === "string" && error.digest.includes("404"));
  }
  for (const project of ["alpha", "A-1", "project_2"]) {
    const element = await Layout({ children, params: Promise.resolve({ project }) });
    assert.equal(element.props.children, children);
  }
});

test("project template preserves state within a project but discards it on project navigation", async () => {
  function Form() {
    const [value, setValue] = globalThis.React.useState("");
    return h("input", { "aria-label": "Draft", value, onChange: event => setValue(event.target.value) });
  }
  const props = { children: h(Form) };
  await mount(Template, props, { pathname: "/alpha/ui/files", params: { project: "alpha" } });
  await change(find("input"), "alpha private draft");
  assert.equal(find("input").value, "alpha private draft");
  await rerender(Template, props, { pathname: "/alpha/ui/database", params: { project: "alpha" } });
  assert.equal(find("input").value, "alpha private draft");
  await rerender(Template, props, { pathname: "/beta/ui/files", params: { project: "beta" } });
  assert.equal(find("input").value, "");
  await change(find("input"), "beta draft");
  await rerender(Template, props, { pathname: "/alpha/ui/files", params: { project: "alpha" } });
  assert.equal(find("input").value, "");
});
