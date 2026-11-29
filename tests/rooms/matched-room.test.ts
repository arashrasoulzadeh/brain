import { deepEqual, throws } from "node:assert/strict";
import { test } from "node:test";
import { provisionMatchedRoom } from "../../plugins/rooms/index.js";
import type { ObservationIntent, PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("matched room provision validates the host-owned membership and emits only on creation", () => {
  const events: ObservationIntent[] = [];
  const actor = { kind: "user" as const, id: "alpha:alice", authenticated: true, level: "authenticated" as const };
  const ctx: PluginContext = {
    project: { id: "alpha", active: true },
    plugin: { id: "rooms", version: "0.1.0" },
    execution: { operation: "rooms.player.provision" },
    auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "rooms.player.provision" && resource === "match-123" },
    plugins: { observe: { fire: (event, payload) => events.push({ event, payload }) } },
  };
  const room = { id: "match-123", matchId: "match-123", members: ["alpha:alice", "alpha:bob"], maxPlayers: 2, closed: false };
  const input = { id: room.id, room, created: true };
  deepEqual(provisionMatchedRoom(ctx, input), { roomId: room.id, memberCount: 2, created: true });
  deepEqual(provisionMatchedRoom(ctx, { ...input, created: false }), { roomId: room.id, memberCount: 2, created: false });
  throws(() => provisionMatchedRoom(ctx, { ...input, room: { ...room, members: ["alpha:bob", "alpha:charlie"] } }), /membership/);
  throws(() => provisionMatchedRoom(ctx, { ...input, room: { ...room, members: ["alpha:alice", "beta:bob"] } }), /membership/);
  throws(() => provisionMatchedRoom(ctx, { ...input, room: { ...room, members: ["alpha:alice", "alpha:alice"] } }), /membership/);
  throws(() => provisionMatchedRoom(ctx, { ...input, room: { ...room, closed: true } }), /membership/);
  deepEqual(events, [
    { event: "created", payload: { roomId: room.id } },
    { event: "membership.changed", payload: { roomId: room.id } },
  ]);
});
