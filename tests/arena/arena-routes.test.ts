import { deepEqual, equal, throws } from "node:assert/strict";
import { test } from "node:test";
import { input, result, snapshot, start, connect, playerInput, interrupt, startMatchedArena, playerSnapshot } from "../../plugins/arena/index.js";
import type { ObservationIntent, PluginContext } from "../../plugins/sdk-typescript/src/index.js";

function context(id: string, observations: ObservationIntent[]): PluginContext {
  return {
    project: { id, active: true },
    plugin: { id: "arena", version: "0.1.0" },
    execution: { operation: "arena.start" },
    plugins: { observe: { fire: (event, payload) => observations.push({ event, payload }) } },
  };
}

test("arena routes execute real project-scoped state transitions and publish sanitized observations", () => {
  const events: ObservationIntent[] = [];
  const first = context("arena-one", events);
  const second = context("arena-two", []);
  const roomId = "shared-room";
  const players = ["player-one", "player-two"];

  throws(() => start(first, { projectId: "arena-two", roomId, players }), /project context mismatch/);
  deepEqual(start(first, { roomId, players }), { projectId: "arena-one", roomId, state: "active", players });
  throws(() => start(first, { roomId, players }), /already started/);
  throws(() => snapshot(second, { roomId }), /arena not found/);
  start(second, { roomId, players: ["other-one", "other-two"] });
  throws(() => input(first, { roomId, playerId: "other-one", sequence: 1 }), /player not in arena/);
  input(first, { roomId, playerId: players[0], sequence: 1, payload: { move: "left" } });
  throws(() => input(first, { roomId, playerId: players[0], sequence: 1 }), /sequence conflict/);
  throws(() => result(first, { roomId, winnerIds: [players[0]], completedAt: "invalid" }), /invalid arena result/);
  equal(snapshot(first, { roomId }).state, "active");
  const finished = result(first, { roomId, winnerIds: [players[0]], completedAt: "2026-11-13T00:00:00.000Z" });
  equal(finished.projectId, "arena-one");
  equal(snapshot(first, { roomId }).state, "finished");
  equal(snapshot(second, { roomId }).state, "active");
  throws(() => result(first, { roomId, winnerIds: [players[0]], completedAt: "2026-11-13T00:00:00.000Z" }), /not active/);
  deepEqual(events, [
    { event: "started", payload: { roomId, playerCount: 2 } },
    { event: "finished", payload: { roomId, winnerCount: 1 } },
  ]);
});

test("arena routes reject absent or inactive host project contexts", () => {
  const inactive = { ...context("inactive", []), project: { id: "inactive", active: false } };
  throws(() => snapshot(inactive, { roomId: "room" }), /host project context required/);
  throws(() => start(undefined as unknown as PluginContext, { roomId: "room", players: ["one", "two"] }), /host project context required/);
});

test("host-owned arena snapshots rehydrate a fresh runtime without replaying prior input", () => {
  const ctx = context("durable-arena", []);
  const roomId = "durable-room";
  const players = ["one", "two"];
  deepEqual(start(ctx, { roomId, players, _brainArena: null }), { projectId: "durable-arena", roomId, players, state: "active" });
  const stored = { state: "active", players, sequences: { one: 3 } };
  equal(snapshot(ctx, { roomId, _brainArena: stored }).state, "active");
  throws(() => input(ctx, { roomId, playerId: "one", sequence: 3, _brainArena: stored }), /sequence conflict/);
  deepEqual(input(ctx, { roomId, playerId: "one", sequence: 4, _brainArena: stored }), { projectId: "durable-arena", roomId, accepted: true });
  const completedAt = "2026-01-01T00:00:00Z";
  const match = result(ctx, { roomId, winnerIds: ["one"], completedAt, _brainArena: stored });
  deepEqual(snapshot(ctx, { roomId, _brainArena: { ...stored, state: "finished", result: { winnerIds: ["one"], completedAt } } }), { projectId: "durable-arena", roomId, players, state: "finished", result: match });
  throws(() => snapshot(ctx, { roomId }), /arena not found/);
  throws(() => snapshot(ctx, { roomId, _brainArena: { ...stored, sequences: { outsider: 3 } } }), /invalid stored sequence/);
});

test("realtime admission and player input derive identity from the trusted user session", () => {
  const ctx = context("socket-arena", []);
  const roomId = "room";
  const players = ["socket-arena:alice", "socket-arena:bob"];
  start(ctx, { roomId, players });
  function user(id: string): PluginContext {
    const actor = { kind: "user" as const, id, authenticated: true, level: "authenticated" as const };
    return { ...ctx, auth: { actor, caller: actor, permissions: [], can: () => true } };
  }
  const alice = user(players[0]);
  const bob = user(players[1]);
  throws(() => connect(ctx, { roomId }), /membership required/);
  throws(() => connect(user("foreign:alice"), { roomId }), /membership required/);
  throws(() => connect(user("socket-arena:outsider"), { roomId }), /membership required/);
  deepEqual(connect(alice, { roomId }), { admitted: true });
  deepEqual(connect(bob, { roomId }), { admitted: true });
  throws(() => playerInput(alice, { roomId, playerId: players[1], sequence: 1 }), /identity mismatch/);
  throws(() => playerInput(alice, { roomId, sequence: "1" }), /invalid action sequence/);
  deepEqual(playerInput(alice, { roomId, sequence: 1 }), { projectId: "socket-arena", roomId, accepted: true });
  throws(() => playerInput(alice, { roomId, sequence: 1 }), /sequence conflict/);
  playerInput(bob, { roomId, sequence: 1 });
  result(ctx, { roomId, winnerIds: [players[0]], completedAt: "2026-01-01T00:00:00Z" });
  throws(() => connect(alice, { roomId }), /membership required/);
  throws(() => playerInput(alice, { roomId, sequence: 2 }), /membership required/);
});

test("arena rejects malformed durable state and unauthorized realtime callers", () => {
  const ctx = context("socket-boundary", []);
  const roomId = "room";
  const players = ["socket-boundary:alice", "socket-boundary:bob"];
  const stored = { state: "active", players, sequences: {} };
  const request = { roomId, _brainArena: stored };
  const actor = { kind: "user" as const, id: players[0], authenticated: true, level: "authenticated" as const };
  const authorized = { ...ctx, auth: { actor, caller: actor, permissions: [], can: () => true } };
  for (const caller of [
    { ...actor, authenticated: false },
    { ...actor, id: "socket-boundary:outsider" },
    { ...actor, id: "foreign:alice" },
  ]) {
    throws(() => connect({ ...authorized, auth: { ...authorized.auth, caller } }, request), /membership required/);
  }
  deepEqual(connect(authorized, request), { admitted: true });
  deepEqual(playerInput(authorized, { ...request, playerId: actor.id, sequence: 1 }), { projectId: ctx.project.id, roomId, accepted: true });
  for (const sequence of [0, -1, 1.5, Number.MAX_SAFE_INTEGER + 1]) {
    throws(() => playerInput(authorized, { ...request, sequence }), /action sequence conflict/);
  }
  for (const malformed of [
    null, {}, { ...stored, state: "waiting" }, { ...stored, sequences: null },
    { ...stored, sequences: 1 }, { ...stored, sequences: [] },
  ]) {
    throws(() => snapshot(ctx, { roomId, _brainArena: malformed }), /invalid stored arena/);
  }
  for (const invalidPlayers of [[players[0]], [players[0], players[0]]]) {
    throws(() => snapshot(ctx, { roomId, _brainArena: { ...stored, players: invalidPlayers } }), /invalid stored players/);
  }
  for (const invalidPlayers of [null, [1, 2], [" ", players[1]], ["x".repeat(129), players[1]], Array(65).fill("a")]) {
    throws(() => snapshot(ctx, { roomId, _brainArena: { ...stored, players: invalidPlayers } }), /invalid arena players/);
  }
  for (const sequence of ["1", 0, 1.5, Number.MAX_SAFE_INTEGER + 1]) {
    throws(() => snapshot(ctx, { roomId, _brainArena: { ...stored, sequences: { [players[0]]: sequence } } }), /invalid stored sequence/);
  }
  throws(() => snapshot(ctx, { roomId: "x".repeat(129), _brainArena: stored }), /invalid arena room/);
  throws(() => start(ctx, { roomId, players, _brainArena: stored }), /already started/);
  throws(() => input(ctx, { ...request, playerId: actor.id, sequence: "1" }), /invalid action sequence/);
});

test("operator interruption requires exact room authorization and retains a terminal snapshot", () => {
  const events: ObservationIntent[] = [];
  const ctx = context("interrupt-project", events);
  const actor = { kind: "operator" as const, id: "operator", authenticated: true, level: "authenticated" as const };
  const admitted: PluginContext = { ...ctx, execution: { operation: "arena.admin.interrupt" }, auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "arena.admin.manage" && resource === "r" } };
  const stored = { state: "active", players: ["a", "b"], sequences: { a: 1 } };
  const request = { roomId: "r", reason: "maintenance", interruptedAt: "2026-01-01T00:00:00Z", _brainArena: stored };
  throws(() => interrupt(ctx, request), /operator authorization/);
  throws(() => interrupt(admitted, { ...request, roomId: "other" }), /operator authorization/);
  throws(() => interrupt(admitted, { roomId: "r", reason: "maintenance" }), /host arena snapshot/);
  throws(() => interrupt(admitted, { ...request, reason: "" }), /reason required/);
  throws(() => interrupt(admitted, { ...request, interruptedAt: "invalid" }), /invalid arena interruption/);
  const finished = interrupt(admitted, request);
  equal(finished.state, "interrupted");
  deepEqual(events, [{ event: "interrupted", payload: { roomId: "r" } }]);
  const terminal = { ...stored, state: "interrupted", interruption: finished.interruption };
  deepEqual(snapshot(ctx, { roomId: "r", _brainArena: terminal }), finished);
  throws(() => input(ctx, { roomId: "r", playerId: "a", sequence: 2, _brainArena: terminal }), /not active/);
  throws(() => result(ctx, { roomId: "r", winnerIds: ["a"], completedAt: request.interruptedAt, _brainArena: terminal }), /not active/);
  throws(() => interrupt(admitted, { ...request, _brainArena: terminal }), /invalid arena interruption/);
});

test("matched Arena startup uses only the durable roster and does not reset an active match", () => {
  const events: ObservationIntent[] = [];
  const ctx = context("matched-arena", events);
  const roomId = "match-123";
  const players = ["matched-arena:alice", "matched-arena:bob"];
  const actor = { kind: "user" as const, id: players[0], authenticated: true, level: "authenticated" as const };
  const admitted: PluginContext = { ...ctx, execution: { operation: "arena.player.start" }, auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "arena.player.start" && resource === roomId } };
  const request = { roomId, players, _brainArena: null };
  throws(() => startMatchedArena(ctx, request), /authorization required/);
  throws(() => startMatchedArena(admitted, { roomId, players }), /membership required/);
  throws(() => startMatchedArena(admitted, { ...request, players: ["matched-arena:bob", "matched-arena:charlie"] }), /membership required/);
  throws(() => startMatchedArena(admitted, { ...request, players: [actor.id, "foreign:bob"] }), /membership required/);
  const view = { projectId: ctx.project.id, roomId, players, state: "active" };
  deepEqual(startMatchedArena(admitted, request), { ...view, created: true });
  const stored = { state: "active", players, sequences: { [actor.id]: 3 } };
  deepEqual(startMatchedArena(admitted, { ...request, _brainArena: stored }), { ...view, created: false });
  throws(() => startMatchedArena(admitted, { ...request, _brainArena: { ...stored, state: "finished" } }), /already ended/);
  deepEqual(events, [{ event: "started", payload: { roomId, playerCount: 2 } }]);
});

test("player snapshot projects only the admitted player's sequence and public result", () => {
  const events: ObservationIntent[] = [];
  const ctx = context("matched-snapshot", events);
  const roomId = "match-123";
  const players = ["matched-snapshot:alice", "matched-snapshot:bob"];
  const user = (id: string): PluginContext => {
    const actor = { kind: "user" as const, id, authenticated: true, level: "authenticated" as const };
    return { ...ctx, execution: { operation: "arena.player.snapshot" }, auth: { actor, caller: actor, permissions: [],
      can: (capability, resource) => capability === "arena.snapshot" && resource === roomId } };
  };
  const alice = user(players[0]);
  const bob = user(players[1]);
  const stored = { matchId: roomId, state: "active", players, sequences: { [players[0]]: 3, [players[1]]: 7 }, secret: "hidden" };
  const request = { roomId, _brainArena: stored };
  const view = { projectId: ctx.project.id, roomId, state: "active", players, lastSequence: 3 };
  deepEqual(playerSnapshot(alice, request), view);
  deepEqual(playerSnapshot(bob, request), { ...view, lastSequence: 7 });
  deepEqual(playerSnapshot(alice, { ...request, _brainArena: { ...stored, sequences: {} } }), { ...view, lastSequence: 0 });
  throws(() => playerSnapshot(ctx, request), /authorization required/);
  throws(() => playerSnapshot(user("matched-snapshot:outsider"), request), /membership required/);
  throws(() => playerSnapshot(alice, { roomId }), /host matched arena snapshot required/);
  throws(() => playerSnapshot(alice, { ...request, roomId: "other" }), /authorization required/);
  const completedAt = "2026-01-01T00:00:00Z";
  const result = { winnerIds: [players[0]], completedAt };
  deepEqual(playerSnapshot(alice, { ...request, _brainArena: { ...stored, state: "finished", result } }), {
    ...view, state: "finished", result: { ...result, resultId: `${ctx.project.id}:${roomId}-${Date.parse(completedAt)}`, projectId: ctx.project.id, roomId },
  });
  throws(() => playerSnapshot(alice, { ...request, _brainArena: { ...stored, state: "finished", result: { ...result, winnerIds: ["outsider"] } } }), /invalid stored arena result/);
  deepEqual(playerSnapshot(alice, { ...request, _brainArena: { ...stored, state: "interrupted", interruption: { reason: "internal operator note" } } }), { ...view, state: "interrupted" });
  deepEqual(events, []);
});

test("matched player snapshots support explicit draws without invented winners", () => {
  const ctx = context("draw-arena", []);
  const roomId = "match-123";
  const players = ["draw-arena:alice", "draw-arena:bob"];
  const actor = { kind: "user" as const, id: players[0], authenticated: true, level: "authenticated" as const };
  const admitted: PluginContext = { ...ctx, execution: { operation: "arena.player.snapshot" },
    auth: { actor, caller: actor, permissions: [], can: () => true } };
  const completedAt = "2026-01-01T00:00:00Z";
  const stored = { matchId: roomId, state: "finished", players, sequences: {}, result: { winnerIds: [], completedAt, draw: true } };
  const view = playerSnapshot(admitted, { roomId, _brainArena: stored });
  deepEqual(view, { projectId: ctx.project.id, roomId, players, state: "finished", lastSequence: 0,
    result: { resultId: `${ctx.project.id}:${roomId}-${Date.parse(completedAt)}`, projectId: ctx.project.id, roomId,
      winnerIds: [], completedAt, draw: true } });
  throws(() => playerSnapshot(admitted, { roomId, _brainArena: { ...stored, result: { winnerIds: [], completedAt } } }), /invalid stored arena result/);
});

test("operator snapshot preserves a durable draw result", () => {
  const ctx = context("operator-draw", []);
  const roomId = "room";
  const players = ["alice", "bob"];
  const completedAt = "2026-01-01T00:00:00Z";
  const result = { winnerIds: [], completedAt, draw: true };
  deepEqual(snapshot(ctx, { roomId, _brainArena: { state: "finished", players, sequences: {}, result } }), {
    projectId: ctx.project.id, roomId, players, state: "finished",
    result: { ...result, resultId: `${ctx.project.id}:${roomId}-${Date.parse(completedAt)}`, projectId: ctx.project.id, roomId },
  });
});
