import { deepEqual, equal, throws } from "node:assert/strict";
import { test } from "node:test";
import { startTicTacToe, moveTicTacToe, snapshotTicTacToe, connectTicTacToe, watchTicTacToe } from "../../plugins/games/index.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

const players = ["alpha:alice", "alpha:bob"];
function context(player: string, operation: string, fire: PluginContext["plugins"]["observe"]["fire"] = () => { throw new Error("unexpected observation"); }): PluginContext {
  const actor = { kind: "user" as const, id: player, authenticated: true, level: "authenticated" as const };
  return { project: { id: "alpha", active: true }, plugin: { id: "games", version: "0.1.0" },
    execution: { operation }, auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "games.play" && resource === "match-1" },
    plugins: { observe: { fire } } };
}

test("durable tic-tac-toe rejects illegal moves and commits a winning board", () => {
  const base = { roomId: "match-1", players, _brainGame: null };
  const start = context(players[0], "games.player.start");
  let state = startTicTacToe(start, base);
  equal(state.revision, 0);
  deepEqual(state.game.board, Array(9).fill(null));
  const events: unknown[] = [];
  const move = (actor: string, cell: number, revision = state.revision) =>
    moveTicTacToe(context(actor, "games.player.move", (event, payload) => { events.push({ event, payload }); }), { ...base, _brainGame: state, cell, expectedRevision: revision });
  throws(() => move(players[1], 0), /out-of-turn/);
  throws(() => move(players[0], 9), /payload mismatch/);
  state = move(players[0], 0);
  throws(() => move(players[1], 0), /occupied/);
  throws(() => move(players[1], 3, 0), /revision conflict/);
  state = move(players[1], 3);
  state = move(players[0], 1);
  state = move(players[1], 4);
  equal(events.length, 0);
  state = move(players[0], 2);
  equal(state.revision, 5);
  equal(state.game.status, "finished");
  equal(state.game.winnerId, players[0]);
  equal(state.game.draw, false);
  deepEqual(events, [{ event: "finished", payload: { roomId: "match-1", revision: 5, winnerCount: 1, draw: false } }]);
  throws(() => move(players[1], 8), /invalid tic-tac-toe move/);
  deepEqual(startTicTacToe(start, { ...base, _brainGame: state }), state);
  deepEqual(snapshotTicTacToe(context(players[1], "games.player.snapshot"), { ...base, _brainGame: state }), state);
  throws(() => snapshotTicTacToe(context("alpha:outsider", "games.player.snapshot"), { ...base, _brainGame: state }), /membership required/);
  throws(() => snapshotTicTacToe(context(players[0], "games.player.snapshot"), { ...base, _brainGame: { ...state, revision: 1 } }), /stored game/);
});

test("full board without a line finishes in a draw", () => {
  const base = { roomId: "match-1", players, _brainGame: null };
  let state = startTicTacToe(context(players[0], "games.player.start"), base);
  const events: unknown[] = [];
  for (const [i, cell] of [0,1,2,4,3,5,7,6,8].entries()) {
    state = moveTicTacToe(context(players[i % 2], "games.player.move", (event, payload) => { events.push({ event, payload }); }), { ...base, _brainGame: state, cell, expectedRevision: i });
  }
  deepEqual(events, [{ event: "finished", payload: { roomId: "match-1", revision: 9, winnerCount: 0, draw: true } }]);
  equal(state.game.status, "finished");
  equal(state.game.draw, true);
  equal(state.game.winnerId, null);
  equal(state.revision, 9);
});

test("socket admission restores only an existing game for an authorized member", () => {
  const base = { roomId: "match-1", players, _brainGame: null };
  const state = startTicTacToe(context(players[0], "games.player.start"), base);
  const input = { ...base, _brainGame: state };
  deepEqual(connectTicTacToe(context(players[1], "games.player.connect"), input), state);
  throws(() => connectTicTacToe(context(players[1], "games.player.connect"), base), /invalid stored game/);
  throws(() => connectTicTacToe(context("alpha:outsider", "games.player.connect"), input), /membership required/);
  throws(() => connectTicTacToe(context(players[0], "games.player.snapshot"), input), /authorization required/);
});

test("game watch projects the current state only for admitted members", () => {
  const base = { roomId: "match-1", players, _brainGame: null };
  const state = startTicTacToe(context(players[0], "games.player.start"), base);
  const input = { ...base, _brainGame: state };
  deepEqual(watchTicTacToe(context(players[1], "games.player.watch"), input), state);
  throws(() => watchTicTacToe(context("alpha:outsider", "games.player.watch"), input), /membership required/);
  throws(() => watchTicTacToe(context(players[0], "games.player.move"), input), /authorization required/);
});

test("stored game rejects a forged winner, draw or terminal status", () => {
  const base = { roomId: "match-1", players, _brainGame: null };
  const state = startTicTacToe(context(players[0], "games.player.start"), base);
  const reader = context(players[0], "games.player.snapshot");
  for (const patch of [{ winnerId: players[1] }, { draw: true }, { status: "finished" }]) {
    throws(() => snapshotTicTacToe(reader, { ...base, _brainGame: { ...state, game: { ...state.game, ...patch } } }), /invalid stored game/);
  }
  deepEqual(snapshotTicTacToe(reader, { ...base, _brainGame: state }), state);
});
