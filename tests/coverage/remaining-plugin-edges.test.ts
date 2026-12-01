import assert from "node:assert/strict";
import { test } from "node:test";
import { createArena, interruptExpiredActionRoom } from "../../plugins/arena/state-machine.js";
import { diagnoseSource } from "../../plugins/functions/compiler.js";
import { publish } from "../../plugins/functions/routes.js";
import { IdempotentCreateStore } from "../../plugins/tables/records.js";

test("arena rejects invalid rosters, measurement counts and non-finite expiry inputs", () => {
  const arena = createArena("alpha", "edge-room");
  for (const players of [[], ["alice"], ["alice", "alice"], ["alice", " "]]) {
    assert.throws(() => arena.start(players), /invalid arena players/);
    assert.equal(arena.getState(), "waiting");
  }
  arena.start(["alice", "bob"]);
  for (const iterations of [0, -1, 0.5, Infinity, NaN]) {
    assert.throws(() => arena.measure(iterations), /invalid measurement iterations/);
  }
  assert.equal(arena.measure(1).iterations, 1);
  assert.throws(() => interruptExpiredActionRoom("waiting", 1, 0), /not expired/);
  for (const [now, expires] of [[NaN, 0], [1, Infinity], [1, 2]]) {
    assert.throws(() => interruptExpiredActionRoom("active", now, expires), /not expired/);
  }
  assert.equal(interruptExpiredActionRoom("active", 2, 2), "interrupted");
});

test("compiler diagnostic identifies missing main package and preserves exact source lines", () => {
  assert.deepEqual(diagnoseSource("package library\nimport \"os\""), [
    { line: 2, message: "unsupported import" }, { line: 1, message: "package main required" },
  ]);
  assert.deepEqual(diagnoseSource("package main\nfunc main() {}"), []);
});

test("function publication requires a complete named version and string source", () => {
  for (const input of [null, undefined, {}, { name: "sample", source: 42, version: "1" }, { name: "sample", source: "code" }]) {
    assert.throws(() => publish(input), /function name, source, and version are required/);
  }
  assert.deepEqual(publish({ name: " sample ", source: "code", version: " 1 " }), { name: "sample", version: "1", published: true });
});

test("table idempotent create never invokes its factory without a retry key", () => {
  const store = new IdempotentCreateStore<{ id: string }>();
  assert.throws(() => store.create("alpha", "", () => { throw new Error("factory executed"); }), /idempotency key required/);
  const first = store.create("alpha", "retry", () => ({ id: "one" }));
  assert.equal(store.create("alpha", "retry", () => { throw new Error("factory replayed"); }), first);
  assert.deepEqual(store.create("beta", "retry", () => ({ id: "two" })), { id: "two" });
});
