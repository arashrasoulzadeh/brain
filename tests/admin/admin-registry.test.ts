import assert from "node:assert/strict";
import { test } from "node:test";
import { adminContributions, adminPageExtensions, adminLegacyContributions, adminEmbeddedExtensions, adminLegacyRootPages, adminAliasMatches, inventorySelectionOperation, inventoryActionValues } from "../../admin-nextjs/app/lib/admin-registry.js";
import type { AdminCatalog } from "../../admin-nextjs/app/lib/admin-registry.js";

test("admin contributions require exact project, version, readiness and grants", () => {
  const catalog: AdminCatalog = {
    manifests: [{ ID: "custom", Title: "Custom", Description: "", Version: "1", Capabilities: ["read"], Routes: [{ Operation: "custom.list", Capability: "read" }], ExtensionPoints: [], SourceFiles: [], Imports: [], PluginImports: [], Dependencies: [], Admin: { version: 1, pages: [{ id: "list", title: "List", actions: [{ title: "List", operation: "custom.list" }] }] } }],
    installations: [{ ProjectID: "one", PluginID: "custom", Version: "1", Enabled: true, Ready: true, Draining: false, Grants: ["read"] }],
  };
  assert.equal(adminContributions("one", catalog)[0].href, "/one/ui/extensions/custom/1/list");
  catalog.manifests![0].Admin!.pages[0].legacy_route = "records";
  assert.equal(adminLegacyContributions("one", catalog, "records").length, 1);
  assert.deepEqual(adminLegacyContributions("two", catalog, "records"), []);
  assert.deepEqual(adminContributions("two", catalog), []);
  const installation = catalog.installations![0];
  for (const change of [{ Version: "2" }, { Ready: false }, { Enabled: false }, { Draining: true }, { Grants: [] }]) {
    assert.deepEqual(adminContributions("one", { ...catalog, installations: [{ ...installation, ...change }] }), []);
  }
});

test("cross-plugin contributions remain project scoped", () => {
  const page = { id: "list", title: "Rooms", actions: [] };
  const target = { projectID: "one", pluginID: "rooms", version: "1", page, href: "/rooms" };
  const extension = { ...target, pluginID: "custom", href: "/custom", page: { ...page, extends: "rooms/list" } };
  assert.deepEqual(adminPageExtensions(target, [extension, { ...extension, projectID: "two" }]), [extension]);
});

test("embedded tabs require target opt-in and preserve standalone access", () => {
  const target = { projectID: "one", pluginID: "rooms", version: "1", href: "/rooms", page: { id: "list", title: "Rooms", actions: [] } };
  const extension = { ...target, pluginID: "custom", href: "/custom", page: { ...target.page, extends: "rooms/list", extends_slot: "tab" as const } };
  assert.deepEqual(adminEmbeddedExtensions(target, [extension]), []);
  const enabled = { ...target, page: { ...target.page, extension_slots: ["tab" as const] } };
  assert.deepEqual(adminEmbeddedExtensions(enabled, [extension, { ...extension, projectID: "two" }]), [extension]);
  assert.deepEqual(adminLegacyRootPages([enabled, extension]), [enabled]);
  assert.deepEqual(adminLegacyRootPages([extension]), [extension]);
});

test("the old live sessions link is a compatibility alias only for room and matchmaking pages", () => {
  const contribution = { projectID: "one", pluginID: "rooms", version: "1", href: "/one/ui/extensions/rooms/1/operations", page: { id: "operations", title: "Rooms", actions: [], legacy_route: "rooms" } };
  assert.equal(adminAliasMatches(contribution, "rooms"), true);
  assert.equal(adminAliasMatches(contribution, "live-sessions"), true);
  assert.equal(adminAliasMatches({ ...contribution, pluginID: "matchmaking", page: { ...contribution.page, legacy_route: "matchmaking" } }, "live-sessions"), true);
  assert.equal(adminAliasMatches({ ...contribution, pluginID: "unrelated" }, "live-sessions"), false);
  assert.equal(adminAliasMatches(contribution, "matchmaking"), false);
});

test("inventory selects its reviewed action and retains the resource only inside matching actions", () => {
  const page = {
    id: "records", title: "Relational Database",
    inventory: { kind: "table_names" as const, capability: "database.schema.read", title: "Tables", select_field: "table", operation: "database.tables.describe" },
    actions: [
      { title: "Browse", operation: "database.records.list", read_only: true, fields: [{ name: "table", type: "string" as const, required: true }] },
      { title: "Inspect", operation: "database.tables.describe", read_only: true, fields: [{ name: "table", type: "string" as const, required: true }] },
      { title: "Insert", operation: "database.records.insert", fields: [{ name: "table", type: "string" as const, required: true }] },
      { title: "List", operation: "database.tables.list", read_only: true },
    ],
  };
  assert.equal(inventorySelectionOperation(page), "database.tables.describe");
  assert.deepEqual(inventoryActionValues(page, "database.tables.describe", {}, false, "test"), { table: "test" });
  assert.deepEqual(inventoryActionValues(page, "database.records.insert", { table: "test", filters: "[]" }, true), { table: "test" });
  assert.deepEqual(inventoryActionValues(page, "database.tables.list", { table: "test" }, true), {});
  assert.deepEqual(inventoryActionValues(page, "database.records.list", { table: "test" }, false), {});
  assert.equal(inventorySelectionOperation({ ...page, actions: page.actions.filter(action => action.operation !== "database.tables.describe") }), undefined);
  assert.deepEqual(inventoryActionValues(page, "database.records.insert", { table: "test" }, true, undefined, false), {});
});
