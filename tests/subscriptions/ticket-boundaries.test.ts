import assert from "node:assert/strict";
import { test } from "node:test";
import {
  SubscriptionTicketIssuer, SubscriptionTicketValidator, SubscriptionTicketConsumer,
  SubscriptionAuthorization, SubscriptionGrantStore, SubscriptionOwnerInvalidator,
  validateBrowserOrigin, InitialFetchWriter, SlowConsumerPusher, SubscriptionEventReader,
  open, receive, resync, close, inspect, revokeChannel, observeRoomConnected,
} from "../../plugins/subscriptions/index.js";
import type { SubscriptionTicket } from "../../plugins/subscriptions/index.js";
import type { ObservationIntent, PluginContext } from "../../plugins/sdk-typescript/src/index.js";

const channel = "rooms.connected";
const operator = { kind: "operator", id: "operator", authenticated: true, level: "authenticated" } as const;

function context(projectId: string, events: ObservationIntent[] = [], allowed = true): PluginContext {
  return {
    project: { id: projectId, active: true },
    plugin: { id: "subscriptions", version: "0.1.0" },
    execution: { operation: "subscriptions.inspect" },
    auth: { actor: operator, caller: operator, permissions: [], can: (capability, resource) => allowed && resource === channel && ["subscriptions.inspect", "subscriptions.revoke"].includes(capability) },
    plugins: { observe: { fire: (event, payload) => events.push({ event, payload }) } },
  };
}

test("subscription ticket lifetime must be finite and strictly advance the clock", () => {
  const tickets = new Map<string, SubscriptionTicket>();
  const issuer = new SubscriptionTicketIssuer(tickets);
  const validator = new SubscriptionTicketValidator(tickets);
  const consumer = new SubscriptionTicketConsumer(tickets);
  for (const ttl of [NaN, Infinity, -Infinity, 0, -1]) {
    assert.throws(() => issuer.issue("alpha", channel, "subscriptions.open", 1000, ttl), /invalid subscription ticket/);
  }
  assert.throws(() => issuer.issue("alpha", channel, "subscriptions.open", Number.MAX_VALUE, Number.MAX_VALUE), /invalid subscription ticket/);
  assert.throws(() => issuer.issue("alpha", channel, "subscriptions.open", Number.MAX_VALUE, 1), /invalid subscription ticket/);
  for (const now of [NaN, Infinity, -Infinity]) {
    assert.throws(() => issuer.issue("alpha", channel, "subscriptions.open", now), /invalid subscription ticket/);
  }
  assert.throws(() => issuer.issue("alpha", ""), /invalid subscription ticket/);
  assert.throws(() => issuer.issue("alpha", channel, ""), /invalid subscription ticket/);
  assert.equal(tickets.size, 0);
  const ticket = issuer.issue("alpha", channel, "subscriptions.open", 1000, 100);
  assert.equal(ticket.expiresAt, 1100);
  assert.deepEqual(validator.validate(ticket.ticket, "alpha", channel, "subscriptions.open", 1099), ticket);
  for (const expiry of [NaN, Infinity, -Infinity]) {
    tickets.set(ticket.ticket, { ...ticket, expiresAt: expiry });
    assert.throws(() => validator.validate(ticket.ticket, "alpha", channel, "subscriptions.open", 1001), /invalid subscription ticket/);
    assert.throws(() => consumer.consume(ticket.ticket, "alpha", channel, "subscriptions.open", 1001), /invalid subscription ticket/);
    assert.equal(tickets.size, 1);
  }
  tickets.set(ticket.ticket, { ...ticket, ticket: "different-key" });
  assert.throws(() => validator.validate(ticket.ticket, "alpha", channel, "subscriptions.open", 1001), /invalid subscription ticket/);
  tickets.set(ticket.ticket, { ...ticket });
  for (const [token, projectId, name, operation, now] of [
    ["", "alpha", channel, "subscriptions.open", 1001],
    [ticket.ticket, "alpha", "", "subscriptions.open", 1001],
    [ticket.ticket, "alpha", channel, "", 1001],
    [ticket.ticket, "alpha", channel, "subscriptions.open", NaN],
    [ticket.ticket, "alpha", "other", "subscriptions.open", 1001],
    [ticket.ticket, "alpha", channel, "other.operation", 1001],
    [ticket.ticket, "alpha", channel, "subscriptions.open", 1100],
  ] as const) {
    assert.throws(() => validator.validate(token, projectId, name, operation, now), /invalid subscription ticket/);
  }
  const copy = validator.validate(ticket.ticket, "alpha", channel, "subscriptions.open", 1001);
  copy.expiresAt = Infinity;
  assert.equal(validator.validate(ticket.ticket, "alpha", channel, "subscriptions.open", 1001).expiresAt, 1100);
  assert.deepEqual(consumer.consume(ticket.ticket, "alpha", channel, "subscriptions.open", 1001), ticket);
  assert.equal(tickets.size, 0);
});

test("origin, grant and queue helpers reject malformed inputs", () => {
  for (const origin of ["", "not a URL", "ftp://example.com/", "https://name@example.com/", "https://name:secret@example.com/", "https://example.com/path", "https://example.com/?x=1", "https://example.com/#fragment"]) {
    assert.throws(() => validateBrowserOrigin(origin, [origin]), /origin denied/);
  }
  validateBrowserOrigin("http://localhost:3000", ["http://localhost:3000"]);
  const grants = new Set<string>();
  const store = new SubscriptionGrantStore(grants);
  const authorization = new SubscriptionAuthorization(grants);
  const invalidator = new SubscriptionOwnerInvalidator(grants);
  for (const [name, actor] of [["", "alice"], [channel, ""]]) {
    assert.throws(() => store.grant("alpha", name, actor), /invalid subscription grant/);
    assert.throws(() => authorization.authorize("alpha", name, actor), /subscription denied/);
  }
  assert.throws(() => invalidator.invalidate("alpha", ""), /invalid subscription owner/);
  store.grant("alpha", channel, "alice");
  store.grant("beta", channel, "alice");
  store.grant("alpha", channel, "bob");
  invalidator.invalidate("alpha", "alice");
  authorization.authorize("beta", channel, "alice");
  authorization.authorize("alpha", channel, "bob");
  assert.throws(() => authorization.authorize("alpha", channel, "alice"), /subscription denied/);
  for (const capacity of [0, -1, 1.5, Infinity, NaN]) assert.throws(() => new SlowConsumerPusher([], capacity), /invalid queue capacity/);
  for (const cursor of [-1, 1.5, NaN]) assert.throws(() => new SubscriptionEventReader([]).since(cursor), /invalid subscription cursor/);
  const pending: string[] = [];
  new InitialFetchWriter(pending, () => false).push("not queued");
  assert.deepEqual(pending, []);
});

test("stored subscription snapshots reject malformed tickets and preserve redacted operator scope", () => {
  const events: ObservationIntent[] = [];
  const ctx = context("stored-subscription", events);
  const now = Date.now();
  const ticket = { ticket: "opaque", projectId: ctx.project.id, channel, operation: "subscriptions.open", expiresAt: now + 60_000 };
  const stream = { sequence: 2, events: [{ sequence: 2, value: { roomId: "room", reconnected: true } }], seen: ["event"] };
  const input = { channel, ticket: ticket.ticket, _brainSubscriptions: { stream, ticket, allocation: ticket, count: 2 } };
  assert.deepEqual(open(ctx, input), { ...ticket, cursor: 2 });
  for (const expiry of [NaN, Infinity, -Infinity, now - 1]) {
    const bad = { ...ticket, expiresAt: expiry };
    assert.throws(() => open(ctx, { ...input, _brainSubscriptions: { stream, allocation: bad } }), /invalid stored ticket allocation/);
    assert.throws(() => receive(ctx, { ...input, _brainSubscriptions: { stream, ticket: bad } }), /invalid subscription ticket/);
  }
  assert.throws(() => open(ctx, { channel, _brainSubscriptions: {} }), /invalid stored subscription/);
  assert.throws(() => open(ctx, { channel, _brainSubscriptions: { stream } }), /invalid stored ticket allocation/);
  assert.throws(() => open(ctx, { channel, _brainSubscriptions: { stream, allocation: { ...ticket, projectId: "other" } } }), /invalid stored ticket allocation/);
  assert.throws(() => receive(ctx, { ...input, ticket: "" }), /ticket required/);
  assert.throws(() => receive(ctx, { ...input, _brainSubscriptions: { stream } }), /invalid subscription ticket/);
  for (const cursor of [-1, 1.5, 3, "2", NaN]) assert.throws(() => receive(ctx, { ...input, cursor }), /invalid subscription cursor/);
  assert.throws(() => receive(ctx, input), /subscription resync required/);
  assert.deepEqual(receive(ctx, { ...input, cursor: 1 }), { events: stream.events, cursor: 2 });
  assert.deepEqual(resync(ctx, input), { events: stream.events, cursor: 2, retainedFrom: 2 });
  assert.deepEqual(inspect(ctx, input), { channel, activeTickets: 2, cursor: 2, retainedEvents: 1 });
  assert.deepEqual(inspect(ctx, { ...input, _brainSubscriptions: { stream } }), { channel, activeTickets: 0, cursor: 2, retainedEvents: 1 });
  assert.throws(() => inspect(context(ctx.project.id, [], false), input), /operator authorization required/);
  assert.throws(() => revokeChannel(context(ctx.project.id, [], false), input), /operator authorization required/);
  assert.deepEqual(close(ctx, input), { closed: true });
  assert.deepEqual(revokeChannel(ctx, input), { channel, revoked: 2 });
  assert.deepEqual(revokeChannel(ctx, { ...input, _brainSubscriptions: { stream, count: 0 } }), { channel, revoked: 0 });
  assert.deepEqual(events.map(event => event.event), ["opened", "closed", "closed"]);
});

test("room observation retention requires resync and channel revocation remains project scoped", () => {
  const events: ObservationIntent[] = [];
  const first = context("retention-subscription", events);
  const second = context("other-subscription");
  assert.deepEqual(inspect(first, { channel }), { channel, activeTickets: 0, cursor: 0, retainedEvents: 0 });
  const a = open(first, { channel });
  const b = open(second, { channel });
  const request = { channel, ticket: a.ticket };
  assert.deepEqual(receive(first, request), { cursor: 0, events: [] });
  const event = { id: "same", projectId: first.project.id, pluginId: "rooms", version: "1", event: "connected", payload: { roomId: "room", reconnected: false } };
  observeRoomConnected(first, event);
  observeRoomConnected(first, event);
  assert.equal(receive(first, request).cursor, 1);
  for (const bad of [{ ...event, pluginId: "other" }, { ...event, event: "wrong" }, { ...event, payload: null }, { ...event, payload: { roomId: 1, reconnected: false } }, { ...event, payload: { roomId: "room", reconnected: 1 } }]) {
    assert.throws(() => observeRoomConnected(first, bad), /invalid room observation/);
  }
  for (let i = 0; i < 520; i++) observeRoomConnected(first, { ...event, id: "event-" + i });
  assert.throws(() => receive(first, request), /subscription resync required/);
  const snapshot = resync(first, request);
  assert.equal(snapshot.cursor, 521);
  assert.equal(snapshot.retainedFrom, 266);
  assert.equal(snapshot.events.length, 256);
  assert.deepEqual(inspect(first, { channel }), { channel, activeTickets: 1, cursor: 521, retainedEvents: 256 });
  assert.deepEqual(revokeChannel(first, { channel }), { channel, revoked: 1 });
  assert.deepEqual(revokeChannel(first, { channel }), { channel, revoked: 0 });
  assert.throws(() => receive(first, request), /invalid subscription ticket/);
  assert.deepEqual(receive(second, { channel, ticket: b.ticket }), { cursor: 0, events: [] });
  close(second, { channel, ticket: b.ticket });
});
