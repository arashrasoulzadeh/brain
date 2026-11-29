import assert from "node:assert/strict";
import {
  InitialFetchWriter,
  InitialFetchCompleter,
  SlowConsumerPusher,
  SlowConsumerShifter,
  SlowConsumerSize,
  SubscriptionGrantStore,
  SubscriptionAuthorization,
  SubscriptionOwnerInvalidator,
  SubscriptionEventAppender,
  SubscriptionEventReader,
  SubscriptionTicketIssuer,
  SubscriptionTicketValidator,
  SubscriptionTicketConsumer,
  subscriptionRequest,
  validateBrowserOrigin,
} from "../../plugins/subscriptions/index.js";
import { createRouteHandler } from "../../plugins/sdk-typescript/src/index.js";

const request = subscriptionRequest(
  "dev",
  "subscriptions",
  "0.1.0",
  "subscriptions.open",
  "records.users",
);
if (
  request.params.pluginId !== "subscriptions" ||
  request.params.operation !== "subscriptions.open"
)
  throw new Error("subscriptions plugin contract failed");
if (
  typeof createRouteHandler([
    { operation: "subscriptions.open", function: "open", capability: "subscriptions.open" },
  ])(request) !== "object"
)
  throw new Error("subscriptions handler contract failed");
const ticketMap = new Map();
const ticketIssuer = new SubscriptionTicketIssuer(ticketMap);
const ticketValidator = new SubscriptionTicketValidator(ticketMap);
const ticketConsumer = new SubscriptionTicketConsumer(ticketMap);
const ticket = ticketIssuer.issue("dev", "records.users", "subscriptions.open", 1000, 30_000);
if (
  ticketValidator.validate(ticket.ticket, "dev", "records.users", "subscriptions.open", 2000)
    .projectId !== "dev"
)
  throw new Error("subscription ticket validation failed");
try {
  ticketValidator.validate(ticket.ticket, "prod", "records.users", "subscriptions.open", 2000);
  throw new Error("cross-project ticket accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "invalid subscription ticket") throw error;
}
// Nonfinite expiry and rounding must not produce indefinitely valid tickets.
for (const ttl of [NaN, Infinity, -Infinity, 0, -1]) {
  assert.throws(() => ticketIssuer.issue("dev", "records.users", "subscriptions.open", 1000, ttl), /invalid subscription ticket/);
}
assert.throws(() => ticketIssuer.issue("dev", "records.users", "subscriptions.open", Number.MAX_VALUE, Number.MAX_VALUE), /invalid subscription ticket/);
assert.throws(() => ticketIssuer.issue("dev", "records.users", "subscriptions.open", Number.MAX_VALUE, 1), /invalid subscription ticket/);
for (const expiresAt of [NaN, Infinity, -Infinity]) {
  ticketMap.set(ticket.ticket, { ...ticket, expiresAt });
  assert.throws(() => ticketValidator.validate(ticket.ticket, "dev", "records.users", "subscriptions.open", 2000), /invalid subscription ticket/);
}
ticketMap.set(ticket.ticket, { ...ticket, ticket: "wrong-key" });
assert.throws(() => ticketConsumer.consume(ticket.ticket, "dev", "records.users", "subscriptions.open", 2000), /invalid subscription ticket/);
ticketMap.set(ticket.ticket, ticket);
const oneUse = ticketIssuer.issue("dev", "records.orders", "subscriptions.open", 1000);
ticketConsumer.consume(oneUse.ticket, "dev", "records.orders", "subscriptions.open", 2000);
try {
  ticketConsumer.consume(oneUse.ticket, "dev", "records.orders", "subscriptions.open", 2001);
  throw new Error("replayed subscription ticket accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "invalid subscription ticket") throw error;
}
validateBrowserOrigin("https://app.example.com/", ["https://app.example.com/"]);
try {
  validateBrowserOrigin("https://evil.example.com/", ["https://app.example.com/"]);
  throw new Error("browser origin accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "origin denied") throw error;
}
const grants = new Set<string>();
try {
  new SubscriptionGrantStore(grants).grant("dev:other", "records.users", "user-1");
  throw new Error("malformed project grant accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "invalid subscription grant") throw error;
}
new SubscriptionGrantStore(grants).grant("dev", "records.users", "user-1");
new SubscriptionAuthorization(grants).authorize("dev", "records.users", "user-1");
try {
  new SubscriptionAuthorization(grants).authorize("dev:other", "records.users", "user-1");
  throw new Error("malformed authorization project accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "subscription denied") throw error;
}
try {
  new SubscriptionAuthorization(grants).authorize("dev", "records.users", "user-2");
  throw new Error("unauthorized subscription accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "subscription denied") throw error;
}
new SubscriptionOwnerInvalidator(grants).invalidate("dev", "user-1");
try {
  new SubscriptionOwnerInvalidator(grants).invalidate("dev:other", "user-1");
  throw new Error("malformed invalidation project accepted");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "invalid subscription owner") throw error;
}
try {
  new SubscriptionAuthorization(grants).authorize("dev", "records.users", "user-1");
  throw new Error("old owner subscription survived transfer");
} catch (error) {
  if (!(error instanceof Error) || error.message !== "subscription denied") throw error;
}
const pendingFetch: string[] = [];
let fetching = true;
new InitialFetchWriter(pendingFetch, () => fetching).push("write-during-fetch");
if (
  new InitialFetchCompleter(pendingFetch, () => {
    fetching = false;
  })
    .complete(["snapshot"])
    .join(",") !== "snapshot,write-during-fetch"
)
  throw new Error("initial fetch write lost");
const queueItems: string[] = [];
if (
  !new SlowConsumerPusher(queueItems, 1).push("event-1") ||
  new SlowConsumerPusher(queueItems, 1).push("event-2") ||
  new SlowConsumerSize(queueItems).size() !== 1 ||
  new SlowConsumerShifter(queueItems).shift() !== "event-1"
)
  throw new Error("slow consumer queue failed");
const replayEvents: { sequence: number; value: string }[] = [];
let replaySequence = 0;
const replayAppender = new SubscriptionEventAppender(replayEvents, () => ++replaySequence);
replayAppender.append("one");
replayAppender.append("two");
if (
  new SubscriptionEventReader(replayEvents)
    .since(1)
    .map((event) => event.value)
    .join(",") !== "two"
)
  throw new Error("subscription replay failed");
