import assert from "node:assert/strict";
import { test } from "node:test";
import { createMatchmakingQueue } from "../../plugins/matchmaking/queue.js";
import { MatchmakingRouteStore, dispatchRoute, playerStatus } from "../../plugins/matchmaking/routes.js";
import { validateBrowserOrigin, SubscriptionAuthorization, SubscriptionGrantStore, SubscriptionOwnerInvalidator, SubscriptionTicketIssuer, SubscriptionTicketValidator, SubscriptionTicketConsumer } from "../../plugins/subscriptions/authorization.js";
import { SlowConsumerPusher, SubscriptionEventReader } from "../../plugins/subscriptions/stream.js";
import type { SubscriptionTicket } from "../../plugins/subscriptions/types.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("matchmaking queue rejects invalid tickets, handles empty scopes and preserves live tickets", () => {
  const queue = createMatchmakingQueue();
  assert.throws(() => queue.enqueue("alpha", "ranked", "", 1), /invalid matchmaking ticket/);
  assert.throws(() => queue.enqueue("alpha", "ranked", "alice", 1, ""), /invalid matchmaking ticket/);
  assert.deepEqual(queue.match("alpha", "ranked", 2), []);
  assert.deepEqual(queue.cancelIncompatible("alpha", "ranked", "1"), []);
  assert.deepEqual(queue.cancelScope("alpha", "ranked"), []);
  assert.throws(() => queue.cancelScope("alpha", ""), /scope required/);
  assert.throws(() => queue.cancelIncompatible("alpha", "ranked", ""), /invalid matchmaking cancellation/);
  const old = queue.enqueue("alpha", "ranked", "alice", 0, "1");
  const live = queue.enqueue("alpha", "ranked", "bob", 1000, "1");
  assert.deepEqual(queue.expire(60000), [old]);
  assert.deepEqual(queue.peek("alpha", "ranked"), [live]);
  assert.throws(() => queue.requeue(old, 60000), /ticket expired/);
  assert.throws(() => queue.requeue(live, 60000), /active ticket already exists/);
  assert.throws(() => queue.requeue({ ...live, id: "another" }, 60000), /active ticket already exists/);
  assert.deepEqual(queue.cancelScope("alpha", "ranked"), [live]);
  queue.requeue(live, 60000);
  assert.deepEqual(queue.peek("alpha", "ranked"), [live]);
  assert.equal(queue.assign("alpha", "ranked", 0), null);
  assert.equal(queue.assign("alpha", "ranked", 1.5), null);
  queue.pauseAssignments("alpha");
  assert.throws(() => queue.assign("alpha", "ranked", 1), /assignments paused/);
  queue.resumeAssignments("alpha");
  queue.setLifecycleRevision(2);
  assert.throws(() => queue.assign("alpha", "ranked", 1, 60000, 1), /stale matchmaking lifecycle revision/);
  assert.deepEqual(queue.peek("alpha", "ranked"), [live]);
  assert.deepEqual(queue.assign("alpha", "ranked", 1, 60000, 2)?.ticketIds, [live.id]);
});

test("matchmaking routes reject forged match identifiers and missing tickets", () => {
  const store = new MatchmakingRouteStore();
  assert.throws(() => store.execute("status", "missing"), /ticket not found/);
  store.execute("queue", "ticket");
  assert.deepEqual(store.execute("assign", "ticket"), { id: "ticket", status: "assigned" });
  assert.throws(() => dispatchRoute("queue", null), /ticket id is required/);
  const actor = { kind: "user", id: "alpha:alice", authenticated: true, level: "authenticated" } as const;
  const context: PluginContext = {
    project: { id: "alpha", active: true }, plugin: { id: "matchmaking", version: "1" },
    execution: { operation: "matchmaking.player.status" },
    auth: { actor, caller: actor, permissions: [], can: () => true },
    plugins: { observe: { fire() { throw new Error("unexpected observation"); } } },
  };
  const ticket = { id: "ticket", playerId: actor.id, scope: "ranked", status: "assigned", expiresAt: 1000, matchId: "match-1" };
  for (const patch of [{ status: "queued" }, { matchId: 1 }, { matchId: "other" }, { matchId: "match-" + "x".repeat(123) }]) {
    assert.throws(() => playerStatus(context, { id: ticket.id, ticket: { ...ticket, ...patch } }), /invalid stored match identifier/);
  }
  assert.deepEqual(playerStatus(context, { id: ticket.id, ticket }), { id: "ticket", scope: "ranked", status: "assigned", expiresAt: 1000, matchId: "match-1" });
});

test("subscription origin and grant validation fail closed without changing unrelated owners", () => {
  for (const origin of ["", "not a URL", "ftp://example.test", "https://user@example.test", "https://user:password@example.test", "https://example.test/path", "https://example.test/?x=1", "https://example.test/#x"]) {
    assert.throws(() => validateBrowserOrigin(origin, [origin]), /origin denied/);
  }
  assert.throws(() => validateBrowserOrigin("https://example.test", []), /origin denied/);
  validateBrowserOrigin("https://example.test", ["https://example.test"]);
  const grants = new Set<string>();
  const store = new SubscriptionGrantStore(grants);
  const auth = new SubscriptionAuthorization(grants);
  const invalidate = new SubscriptionOwnerInvalidator(grants);
  for (const [channel, actor] of [["", "alice"], ["news", ""]]) {
    assert.throws(() => store.grant("alpha", channel, actor), /invalid subscription grant/);
    assert.throws(() => auth.authorize("alpha", channel, actor), /subscription denied/);
  }
  assert.throws(() => invalidate.invalidate("alpha", ""), /invalid subscription owner/);
  store.grant("alpha", "news", "alice");
  store.grant("alpha", "news", "bob");
  store.grant("beta", "news", "alice");
  invalidate.invalidate("alpha", "alice");
  assert.throws(() => auth.authorize("alpha", "news", "alice"), /subscription denied/);
  auth.authorize("alpha", "news", "bob");
  auth.authorize("beta", "news", "alice");
});

test("subscription tickets reject invalid times and forged persisted claims without consumption", () => {
  const tickets = new Map<string, SubscriptionTicket>();
  const issuer = new SubscriptionTicketIssuer(tickets);
  const validator = new SubscriptionTicketValidator(tickets);
  const consumer = new SubscriptionTicketConsumer(tickets);
  for (const [channel, operation, now, ttl] of [["", "open", 0, 1], ["news", "", 0, 1], ["news", "open", NaN, 1], ["news", "open", 0, Infinity], ["news", "open", 0, 0], ["news", "open", Number.MAX_VALUE, Number.MAX_VALUE], ["news", "open", Number.MAX_SAFE_INTEGER, 0.1]] as const) {
    assert.throws(() => issuer.issue("alpha", channel, operation, now, ttl), /invalid subscription ticket/);
  }
  const ticket = issuer.issue("alpha", "news", "open", 0, 100);
  for (const [id, project, channel, operation, now] of [["", "alpha", "news", "open", 1], [ticket.ticket, "alpha", "", "open", 1], [ticket.ticket, "alpha", "news", "", 1], [ticket.ticket, "alpha", "news", "open", NaN], ["missing", "alpha", "news", "open", 1], [ticket.ticket, "beta", "news", "open", 1], [ticket.ticket, "alpha", "other", "open", 1], [ticket.ticket, "alpha", "news", "other", 1], [ticket.ticket, "alpha", "news", "open", 100]] as const) {
    assert.throws(() => consumer.consume(id, project, channel, operation, now), /invalid subscription ticket/);
    assert.equal(tickets.size, 1);
  }
  for (const patch of [{ ticket: "forged" }, { expiresAt: Infinity }]) {
    tickets.set(ticket.ticket, { ...ticket, ...patch });
    assert.throws(() => validator.validate(ticket.ticket, "alpha", "news", "open", 1), /invalid subscription ticket/);
  }
  tickets.set(ticket.ticket, ticket);
  assert.deepEqual(consumer.consume(ticket.ticket, "alpha", "news", "open", 1), ticket);
  assert.equal(tickets.size, 0);
});

test("subscription stream enforces queue capacity and cursor boundaries", () => {
  for (const capacity of [0, -1, 0.5, Infinity]) assert.throws(() => new SlowConsumerPusher([], capacity), /invalid queue capacity/);
  const queue: number[] = [];
  const push = new SlowConsumerPusher(queue, 1);
  assert.equal(push.push(1), true);
  assert.equal(push.push(2), false);
  assert.deepEqual(queue, [1]);
  const reader = new SubscriptionEventReader([{ sequence: 1, value: "one" }, { sequence: 2, value: "two" }]);
  for (const cursor of [-1, 0.5, NaN, Infinity]) assert.throws(() => reader.since(cursor), /invalid subscription cursor/);
  assert.deepEqual(reader.since(1), [{ sequence: 2, value: "two" }]);
});
