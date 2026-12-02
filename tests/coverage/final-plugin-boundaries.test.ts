import assert from "node:assert/strict";
import { test } from "node:test";
import { createAuthState } from "../../plugins/auth/state.js";
import { createAuthOperations, dispatchRequest } from "../../plugins/auth/service.js";
import { createInvocationCommitStore, invokeDirectHttps } from "../../plugins/functions/invocation.js";
import { createMatchmakingQueue } from "../../plugins/matchmaking/queue.js";
import { open, inspect, revokeChannel } from "../../plugins/subscriptions/routes.js";
import { pluginRequest, type PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("account directory pagination retains exact project and active-session boundaries", () => {
  const state = createAuthState();
  const auth = createAuthOperations(state);
  assert.deepEqual(auth.listAccounts("empty", ""), { rows: [], next: "" });
  const accounts = new Map<string, { username: string; userId: string; passwordHash: string }>();
  state.accounts.set("alpha", accounts);
  for (let i = 54; i >= 0; i--) {
    const username = "user-" + String(i).padStart(2, "0");
    accounts.set(username, { username, userId: "alpha:" + username, passwordHash: "fixture-private" });
  }
  const now = Date.now();
  state.sessions.set("active", { projectId: "alpha", username: "user-00", expiresAt: now + 60000 });
  state.sessions.set("expired", { projectId: "alpha", username: "user-00", expiresAt: now - 1 });
  state.sessions.set("foreign", { projectId: "beta", username: "user-00", expiresAt: now + 60000 });
  const first = auth.listAccounts("alpha", "");
  assert.equal(first.rows.length, 50);
  assert.equal(first.next, "user-49");
  assert.deepEqual(first.rows[0], { username: "user-00", userId: "alpha:user-00", guest: false, activeSessions: 1 });
  const second = auth.listAccounts("alpha", first.next);
  assert.deepEqual(second.rows.map(row => row.username), ["user-50", "user-51", "user-52", "user-53", "user-54"]);
  assert.equal(second.next, "");
  assert.deepEqual(auth.listAccounts("alpha", "user-54"), { rows: [], next: "" });
  assert.equal(JSON.stringify(first).includes("fixture-private"), false);
});

test("authentication administration rejects missing username and unauthorized transient requests", async () => {
  const actor = { kind: "operator" as const, id: "operator", authenticated: true, level: "authenticated" as const };
  const ctx: PluginContext = {
    project: { id: "alpha", active: true }, plugin: { id: "auth", version: "1" },
    execution: { operation: "auth.admin.sessions.revoke" },
    auth: { actor, caller: actor, permissions: [], can: () => true },
    plugins: { observe: { fire() { throw new Error("unexpected observation"); } } },
  };
  const rpc = (payload: unknown) => pluginRequest("auth", "alpha", "auth", "1", "auth.admin.sessions.revoke", payload);
  assert.throws(() => dispatchRequest("revokeSessions", rpc({ username: "alice" })), /operator authorization required/);
  assert.throws(() => dispatchRequest("revokeSessions", rpc({ username: 1 }), ctx), /invalid username/);
  await assert.rejects(async () => dispatchRequest("inspectSessions", rpc({ _brainAuth: {} }), ctx), /invalid username/);
  await assert.rejects(async () => dispatchRequest("reactivateAccount", rpc({ _brainAuth: {} }), ctx), /invalid username/);
});

test("failed HTTPS responses and absent invocation keys never commit effects", async () => {
  const store = createInvocationCommitStore();
  assert.throws(() => store.commit("", [{ write: "fixture" }], 1), /idempotency key required/);
  assert.deepEqual(store.effects(), []);
  assert.equal(store.has(""), false);
  await assert.rejects(invokeDirectHttps("https://example.test/invoke", {}, async () => new Response(null, { status: 503 })), /HTTPS invocation failed: 503/);
});

test("matchmaking cannot assign insufficient tickets and cancellation of absent scope is empty", () => {
  const queue = createMatchmakingQueue();
  assert.deepEqual(queue.cancelScope("alpha", "never_created"), []);
  assert.equal(queue.assign("alpha", "ranked", 2), null);
  const ticket = queue.enqueue("alpha", "ranked", "alice", 1);
  assert.equal(queue.assign("alpha", "ranked", 2), null);
  assert.deepEqual(queue.peek("alpha", "ranked"), [ticket]);
  assert.deepEqual(queue.assign("alpha", "ranked", 1)?.ticketIds, [ticket.id]);
});

test("subscription admission enforces capacity and frees expired tickets before allocating", () => {
  const actor = { kind: "operator" as const, id: "operator", authenticated: true, level: "authenticated" as const };
  const ctx: PluginContext = {
    project: { id: "capacity-fixture", active: true }, plugin: { id: "subscriptions", version: "1" },
    execution: { operation: "subscriptions.open" },
    auth: { actor, caller: actor, permissions: [], can: () => true },
    plugins: { observe: { fire() {} } },
  };
  const input = { channel: "rooms.connected" };
  const previous = Date.now;
  let now = previous();
  Date.now = () => now;
  try {
    const issued = new Set<string>();
    for (let i = 0; i < 4096; i++) issued.add(open(ctx, input).ticket);
    assert.equal(issued.size, 4096);
    assert.equal(inspect(ctx, input).activeTickets, 4096);
    assert.throws(() => open(ctx, input), /subscription capacity reached/);
    now += 30000;
    const renewed = open(ctx, input);
    assert.equal(issued.has(renewed.ticket), false);
    assert.equal(inspect(ctx, input).activeTickets, 1);
    assert.deepEqual(revokeChannel(ctx, input), { channel: input.channel, revoked: 1 });
  } finally { Date.now = previous; }
});
