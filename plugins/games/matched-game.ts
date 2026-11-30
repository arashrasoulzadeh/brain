import { requireProjectInput, requiredString, type PluginContext } from "../sdk-typescript/src/index.js";
import { initializeTicTacToe, validateTicTacToeMove, ticTacToeWinner, ticTacToeDraw, validateTicTacToeRuleResult } from "./tic-tac-toe.js";
import { validateTicTacToeCommandPayload } from "./recovery.js";
import type { TicTacToeState } from "./index.js";

type GameView = Pick<TicTacToeState, "board" | "turn"> & { status: "active" | "finished"; winnerId: string | null; draw: boolean };
type GameRecord = { projectId: string; roomId: string; pluginVersion: string; players: [string, string]; revision: number; game: GameView };

function admit(context: PluginContext, input: unknown, operation: string) {
  const payload = requireProjectInput(context, input);
  const roomId = requiredString(payload.roomId, "room id required");
  const actor = context.auth?.caller;
  if (context.execution.operation !== operation || !actor?.authenticated || actor.kind !== "user" ||
      !context.auth?.can("games.play", roomId)) throw new Error("game authorization required");
  const players = payload.players;
  if (!Array.isArray(players) || players.length !== 2 || players[0] === players[1] ||
      players.some(p => typeof p !== "string" || !p.startsWith(context.project.id + ":") || p.length > 128 ||
        p.length === context.project.id.length + 1) || !players.includes(actor.id) || !Object.hasOwn(payload, "_brainGame"))
    throw new Error("host game membership required");
  return { payload, roomId, player: actor.id, players: [players[0], players[1]] as [string, string] };
}

function record(state: TicTacToeState, revision: number, pluginVersion: string): GameRecord {
  const winnerId = ticTacToeWinner(state) ?? null;
  const draw = ticTacToeDraw(state);
  return { projectId: state.projectId, roomId: state.roomId, pluginVersion, players: [state.players[0], state.players[1]], revision,
    game: { board: [...state.board], turn: state.turn, status: winnerId || draw ? "finished" : "active", winnerId, draw } };
}

function restore(context: PluginContext, roomId: string, players: [string, string], raw: unknown): GameRecord {
  const stored = raw as Partial<GameRecord> | null;
  if (!stored || stored.projectId !== context.project.id || stored.roomId !== roomId || stored.pluginVersion !== context.plugin.version ||
      !Array.isArray(stored.players) || stored.players.length !== 2 || stored.players.some((p, i) => p !== players[i]) ||
      typeof stored.revision !== "number" || !Number.isSafeInteger(stored.revision) || stored.revision < 0 ||
      !stored.game) throw new Error("invalid stored game");
  const value = validateTicTacToeRuleResult({ board: stored.game.board, turn: stored.game.turn, status: stored.game.status });
  const x = value.board.filter(cell => cell === "X").length;
  const o = value.board.filter(cell => cell === "O").length;
  if (x + o !== stored.revision || (x !== o && x !== o + 1) ||
      value.turn !== players[x === o ? 0 : 1]) throw new Error("invalid stored game");
  const projected = record({ projectId: context.project.id, roomId, players, board: value.board, turn: value.turn, status: "active" }, stored.revision, context.plugin.version);
  if (projected.game.status !== stored.game.status || projected.game.draw !== stored.game.draw ||
      projected.game.winnerId !== stored.game.winnerId) throw new Error("invalid stored game");
  return projected;
}

export function startTicTacToe(context: PluginContext, input: unknown): GameRecord {
  const { payload, roomId, players } = admit(context, input, "games.player.start");
  if (payload._brainGame !== null) return restore(context, roomId, players, payload._brainGame);
  return record(initializeTicTacToe(context.project.id, roomId, ...players), 0, context.plugin.version);
}

export function moveTicTacToe(context: PluginContext, input: unknown): GameRecord {
  const { payload, roomId, player, players } = admit(context, input, "games.player.move");
  const stored = restore(context, roomId, players, payload._brainGame);
  if (payload.expectedRevision !== stored.revision) throw new Error("game revision conflict");
  const { cell } = validateTicTacToeCommandPayload({ cell: payload.cell });
  if (stored.game.status !== "active") throw new Error("invalid tic-tac-toe move");
  const state: TicTacToeState = { projectId: stored.projectId, roomId, players,
    board: stored.game.board, turn: stored.game.turn, status: "active" };
  const next = record(validateTicTacToeMove(state, player, cell), stored.revision + 1, context.plugin.version);
  if (next.game.status === "finished") {
    context.plugins.observe.fire("finished", { roomId, revision: next.revision, winnerCount: next.game.draw ? 0 : 1, draw: next.game.draw });
  }
  return next;
}

export function snapshotTicTacToe(context: PluginContext, input: unknown): GameRecord {
  const { payload, roomId, players } = admit(context, input, "games.player.snapshot");
  return restore(context, roomId, players, payload._brainGame);
}

export function connectTicTacToe(context: PluginContext, input: unknown): GameRecord {
  const { payload, roomId, players } = admit(context, input, "games.player.connect");
  return restore(context, roomId, players, payload._brainGame);
}

export function watchTicTacToe(context: PluginContext, input: unknown): GameRecord {
  const { payload, roomId, players } = admit(context, input, "games.player.watch");
  return restore(context, roomId, players, payload._brainGame);
}
