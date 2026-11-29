import { deepEqual, throws } from "node:assert/strict";
import { test } from "node:test";
import { playerMatch } from "../../plugins/matchmaking/index.js";
import type { ObservationIntent, PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("player match proposes only an admitted complete FIFO group", () => {
  const events: ObservationIntent[] = [];
  const actor = { kind: "user" as const, id: "alpha:alice", authenticated: true, level: "authenticated" as const };
  const ctx: PluginContext = {
    project: { id: "alpha", active: true },
    plugin: { id: "matchmaking", version: "0.1.0" },
    execution: { operation: "matchmaking.player.match" },
    auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "matchmaking.player.match" && resource === "alice" },
    plugins: { observe: { fire: (event, payload) => events.push({ event, payload }) } },
  };
  const input = {
    id: "alice",
    ticket: { id: "alice", playerId: actor.id, scope: "casual", status: "queued", expiresAt: 61000 },
    matchSize: 2,
    candidates: ["bob", "alice"],
  };
  deepEqual(playerMatch(ctx, { ...input, candidates: ["alice"] }), { ticketIds: [] });
  deepEqual(playerMatch(ctx, { ...input, candidates: ["bob", "charlie"] }), { ticketIds: [] });
  throws(() => playerMatch(ctx, { ...input, candidates: ["alice", "alice"] }), /invalid matchmaking candidates/);
  throws(() => playerMatch(ctx, { ...input, matchSize: 65 }), /invalid matchmaking candidates/);
  throws(() => playerMatch(ctx, { ...input, ticket: { ...input.ticket, playerId: "alpha:bob" } }), /owned ticket/);
  deepEqual(playerMatch(ctx, input), { ticketIds: ["bob", "alice"] });
  deepEqual(playerMatch(ctx, { ...input, ticket: { ...input.ticket, status: "assigned", matchId: "match-123" }, candidates: [] }), { ticketIds: [] });
  deepEqual(events, [{ event: "assigned", payload: { status: "assigned" } }]);
});
