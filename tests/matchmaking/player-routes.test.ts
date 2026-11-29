import { deepEqual, throws } from "node:assert/strict";
import { test } from "node:test";
import { playerQueue, playerStatus, playerCancel } from "../../plugins/matchmaking/index.js";
import type { ObservationIntent, PluginContext } from "../../plugins/sdk-typescript/src/index.js";

function context(operation: string, events: ObservationIntent[], id = "alpha:alice", allowed = true): PluginContext {
  const actor = { kind: "user" as const, id, authenticated: true, level: "authenticated" as const };
  return {
    project: { id: "alpha", active: true },
    plugin: { id: "matchmaking", version: "0.1.0" },
    execution: { operation },
    auth: { actor, caller: actor, permissions: [], can: (capability, resource) => allowed && capability === operation && resource === "ticket-1" },
    plugins: { observe: { fire: (event, payload) => events.push({ event, payload }) } },
  };
}

test("player ticket routes require the admitted user, exact grant and durable owned snapshot", () => {
  const events: ObservationIntent[] = [];
  const input = {
    id: "ticket-1",
    ticket: { id: "ticket-1", playerId: "alpha:alice", scope: "casual", status: "queued", createdAt: 1000, expiresAt: 61000, pluginVersion: "0.1.0", private: "not exposed" },
  };
  const ctx = context("matchmaking.player.queue", events);
  const view = { id: "ticket-1", scope: "casual", status: "queued", expiresAt: 61000 };
  deepEqual(playerQueue(ctx, input), view);
  throws(() => playerQueue(ctx, { id: input.id }), /owned ticket/);
  throws(() => playerQueue(ctx, { ...input, projectId: "beta" }), /project context mismatch/);
  throws(() => playerQueue(context("matchmaking.player.queue", events, "alpha:bob"), input), /owned ticket/);
  throws(() => playerQueue(context("matchmaking.player.queue", events, "beta:alice"), input), /player authorization/);
  throws(() => playerQueue(context("matchmaking.player.queue", events, "alpha:alice", false), input), /player authorization/);
  throws(() => playerQueue({ ...ctx, auth: undefined }, input), /player authorization/);
  throws(() => playerQueue(ctx, { ...input, id: "other" }), /player authorization/);
  throws(() => playerQueue(ctx, { ...input, ticket: { ...input.ticket, status: "assigned" } }), /owned ticket/);
  const status = context("matchmaking.player.status", events);
  deepEqual(playerStatus(status, input), view);
  throws(() => playerStatus(status, { ...input, ticket: { id: input.id, status: "queued" } }), /owned ticket/);
  deepEqual(playerStatus(status, { ...input, ticket: { ...input.ticket, status: "expired" } }), { ...view, status: "expired" });
  throws(() => playerQueue(ctx, { ...input, ticket: { ...input.ticket, expiresAt: 0 } }), /owned ticket/);
  deepEqual(playerStatus(status, { ...input, ticket: { ...input.ticket, status: "assigned" } }), { ...view, status: "assigned" });
  deepEqual(playerCancel(context("matchmaking.player.cancel", events), { ...input, ticket: { ...input.ticket, status: "cancelled" } }), { ...view, status: "cancelled" });
  throws(() => playerCancel(ctx, input), /player authorization/);
  deepEqual(events, [
    { event: "queued", payload: { status: "queued" } },
    { event: "cancelled", payload: { status: "cancelled" } },
  ]);
});
