import assert from "node:assert/strict";
import { test } from "node:test";
import { dispatchRoute, FileRouteStore } from "../../plugins/files/routes.js";
import { AuthorizedUploadWriter, UploadGrantStore, PendingUploadCreator, PendingUploadReader, PendingUploadPublisher, PendingUploadReconciler, reconcileOrphanedObjects } from "../../plugins/files/uploads.js";
import type { PendingUpload } from "../../plugins/files/types.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("file routes distinguish binary streaming from text and preserve host metadata", () => {
  const events: unknown[] = [];
  const ctx: PluginContext = {
    project: { id: "alpha", active: true }, plugin: { id: "files", version: "1" },
    execution: { operation: "files.upload" },
    plugins: { observe: { fire(event, payload) { events.push({ event, payload }); } } },
  };
  const key = "coverage-upload";
  assert.throws(() => dispatchRoute("upload", null, ctx), /file key is required/);
  assert.throws(() => dispatchRoute("upload", { key, data: 42 }, ctx), /file data is required/);
  assert.deepEqual(dispatchRoute("upload", { key, data: "é" }, ctx), { key, uploaded: true, published: false });
  const metadata = { size_bytes: 4096, filename: "fixture.bin", encoding: "binary" };
  assert.deepEqual(dispatchRoute("upload", { key, data: "content", metadata }, ctx), { key, uploaded: true, published: false, metadata });
  assert.deepEqual(dispatchRoute("download", { key, data: "private bytes", metadata, published: true }, ctx),
    { key, streamed: true, published: true, metadata });
  assert.deepEqual(dispatchRoute("download", { key, data: "é", published: false }, ctx),
    { key, data: "é", published: false });
  assert.deepEqual(dispatchRoute("metadata", { key, data: "é", published: true }, ctx), { key, published: true, size: 2 });
  assert.deepEqual(dispatchRoute("metadata", { key, data: "content", metadata }, ctx), { key, published: false, size: 4096, metadata });
  assert.deepEqual(dispatchRoute("publish", { key, published: true, metadata }, ctx), { key, published: true, metadata });
  assert.deepEqual(dispatchRoute("publish", { key }, ctx), { key, published: true });
  assert.deepEqual(dispatchRoute("download", { key }), { key, data: "content", published: true });
  assert.deepEqual(events, [
    { event: "uploaded", payload: { size: 2 } }, { event: "uploaded", payload: { size: 4096 } },
    { event: "published", payload: { published: true } }, { event: "published", payload: { published: true } },
  ]);
  assert.deepEqual(dispatchRoute("upload", { key: "coverage-no-context", data: "x", metadata: 1 }), { key: "coverage-no-context", uploaded: true, published: false });
  assert.deepEqual(dispatchRoute("publish", { key: "coverage-no-context", published: true }), { key: "coverage-no-context", published: true });
  const store = new FileRouteStore();
  assert.throws(() => store.execute("download", "missing"), /file not found/);
  assert.throws(() => store.execute("upload", "fixture", ""), /file data is required/);
});

test("upload grants, metadata and reconciliation reject invalid input before changing stored state", () => {
  const grants = new Set<string>();
  const bytes = new Map<string, number>();
  const authorize = new UploadGrantStore(grants);
  const writer = new AuthorizedUploadWriter(grants, bytes);
  for (const [object, actor] of [["", "alice"], ["object", ""]]) {
    assert.throws(() => authorize.authorize("alpha", object, actor), /invalid upload grant/);
  }
  assert.throws(() => writer.write("alpha", "object", " ", new Uint8Array(1)), /invalid upload actor/);
  assert.throws(() => writer.write("alpha", "object", "alice", new Uint8Array(1)), /upload denied/);
  authorize.authorize("alpha", "object", "alice");
  assert.equal(writer.write("alpha", "object", "alice", new Uint8Array(2)), 2);
  assert.equal(writer.write("alpha", "object", "alice", new Uint8Array(3)), 5);
  assert.throws(() => writer.write("beta", "object", "alice", new Uint8Array(1)), /upload denied/);
  const uploads = new Map<string, PendingUpload>();
  const creator = new PendingUploadCreator(uploads);
  const reader = new PendingUploadReader(uploads);
  const publisher = new PendingUploadPublisher(uploads);
  for (const [type, size, time] of [["", 1, 0], ["text/plain", 0.5, 0], ["text/plain", -1, 0], ["text/plain", 1, Infinity]] as const) {
    assert.throws(() => creator.create("alpha", "object", type, size, time), /invalid upload metadata/);
  }
  assert.equal(reader.get("alpha", "object"), undefined);
  assert.throws(() => publisher.publish("alpha", "object", "etag"), /not confirmed/);
  const pending = creator.create("alpha", "object", "text/plain", 1, 0);
  assert.deepEqual(reader.get("alpha", "object"), pending);
  assert.throws(() => publisher.publish("alpha", "object", ""), /not confirmed/);
  assert.equal(publisher.publish("alpha", "object", "etag").status, "published");
  assert.throws(() => publisher.publish("alpha", "object", "etag"), /not confirmed/);
  creator.create("alpha", "old", "text/plain", 1, 0);
  creator.create("alpha", "recent", "text/plain", 1, 95);
  uploads.set("alpha:legacy", { projectId: "alpha", objectId: "legacy", contentType: "text/plain", size: 1, status: "pending" });
  assert.equal(new PendingUploadReconciler(uploads).reconcile(100, 10), 1);
  assert.equal(reader.get("alpha", "old")?.status, "aborted");
  assert.equal(reader.get("alpha", "recent")?.status, "pending");
  assert.equal(reader.get("alpha", "legacy")?.status, "pending");
  assert.deepEqual(reconcileOrphanedObjects("alpha", ["projects/alpha/objects/old", "projects/alpha/objects/object", "projects/beta/objects/old"], ["object"]), ["projects/alpha/objects/old"]);
});
