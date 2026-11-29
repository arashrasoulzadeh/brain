import { createProjectMap, requireProjectInput, requiredString, validateProjectId, requireOperator, type PluginContext } from "../sdk-typescript/src/index.js";
import type { ArenaState, ArenaMeasurement, DurableMatchResult } from "./types.js";
import { validateMatchResult } from "./match-results.js";

const arenas = createProjectMap<ReturnType<typeof createArena>>();

export type ArenaRuntime = {
  projectId: string;
  roomId: string;
  state: ArenaState;
  players: string[];
  sequences: Map<string, number>;
};
export function createArenaRuntime(projectId: string, roomId: string): ArenaRuntime {
  validateProjectId(projectId, "invalid arena project");
  validateProjectId(roomId, "invalid arena room");
  return { projectId, roomId, state: "waiting", players: [], sequences: new Map() };
}

export class ArenaStateReader {
  constructor(private readonly runtime: ArenaRuntime) {}
  read(): ArenaState {
    return this.runtime.state;
  }
}

export class ArenaStarter {
  constructor(private readonly runtime: ArenaRuntime) {}
  start(players: readonly string[]): void {
    if (this.runtime.state !== "waiting") throw new Error("arena already started");
    if (
      players.length < 2 ||
      new Set(players).size !== players.length ||
      players.some((player) => !player.trim())
    )
      throw new Error("invalid arena players");
    this.runtime.players = [...players];
    this.runtime.state = "active";
  }
}

export class ArenaActionRecorder {
  constructor(private readonly runtime: ArenaRuntime) {}
  record(playerId: string, sequence: number, payload: unknown): void {
    if (this.runtime.state !== "active") throw new Error("arena is not active");
    if (!this.runtime.players.includes(playerId)) throw new Error("player not in arena");
    if (!Number.isSafeInteger(sequence) || sequence <= (this.runtime.sequences.get(playerId) ?? 0))
      throw new Error("action sequence conflict");
    void payload;
    this.runtime.sequences.set(playerId, sequence);
  }
}

export class ArenaMeasurer {
  constructor(private readonly runtime: ArenaRuntime) {}
  measure(iterations: number): ArenaMeasurement {
    if (!Number.isInteger(iterations) || iterations < 1)
      throw new Error("invalid measurement iterations");
    const start = globalThis.performance.now();
    let memoryBytes = 0;
    for (let index = 0; index < iterations; index += 1)
      memoryBytes += JSON.stringify({
        state: this.runtime.state,
        players: this.runtime.players,
        sequences: [...this.runtime.sequences],
      }).length;
    return { iterations, elapsedMs: globalThis.performance.now() - start, memoryBytes };
  }
}

export class ArenaFinisher {
  constructor(private readonly runtime: ArenaRuntime) {}
  finish(winnerIds: readonly string[], completedAt: string): DurableMatchResult {
    if (this.runtime.state !== "active") throw new Error("arena is not active");
    if (
      !winnerIds.length ||
      new Set(winnerIds).size !== winnerIds.length ||
      winnerIds.some((winner) => !this.runtime.players.includes(winner)) ||
      !Number.isFinite(Date.parse(completedAt))
    )
      throw new Error("invalid arena result");
    const result = {
      resultId: `${this.runtime.projectId}:${this.runtime.roomId}-${Date.parse(completedAt)}`,
      projectId: this.runtime.projectId,
      roomId: this.runtime.roomId,
      winnerIds: [...winnerIds],
      completedAt,
    };
    validateMatchResult(result);
    this.runtime.state = "finished";
    return result;
  }
}

type RestoredArena = Readonly<{ state: ArenaState; players: string[]; sequences: Map<string, number> }>;

export function createArena(projectId: string, roomId: string, restored?: RestoredArena) {
  const runtime = createArenaRuntime(projectId, roomId);
  if (restored) {
    runtime.state = restored.state;
    runtime.players = [...restored.players];
    runtime.sequences = new Map(restored.sequences);
  }
  const reader = new ArenaStateReader(runtime);
  const starter = new ArenaStarter(runtime);
  const actions = new ArenaActionRecorder(runtime);
  const measurer = new ArenaMeasurer(runtime);
  const finisher = new ArenaFinisher(runtime);
  return {
    projectId,
    roomId,
    getState: reader.read.bind(reader),
    start: starter.start.bind(starter),
    action: actions.record.bind(actions),
    measure: measurer.measure.bind(measurer),
    result: finisher.finish.bind(finisher),
    get players() {
      return runtime.players;
    },
  };
}

export function arenaStartCommand(
  arena: ReturnType<typeof createArena>,
  projectId: string,
  roomId: string,
  players: readonly string[],
): ReturnType<typeof createArena> {
  validateProjectId(projectId, "arena project mismatch");
  if (arena.projectId !== projectId || arena.roomId !== roomId)
    throw new Error("arena project mismatch");
  arena.start(players);
  return arena;
}

export function interruptExpiredActionRoom(
  state: ArenaState,
  now: number,
  expiresAt: number,
): ArenaState {
  if (state !== "active" || !Number.isFinite(now) || !Number.isFinite(expiresAt) || now < expiresAt)
    throw new Error("action room has not expired");
  return "interrupted";
}

/** Operator-managed arena lifecycle; player routes below require a host-authenticated member. */
export function start(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const roomId = routeRoomId(payload);
  const projectId = context.project.id;
  const durable = Object.hasOwn(payload, "_brainArena");
  if (durable ? payload._brainArena !== null : arenas.get(projectId, roomId)) throw new Error("arena already started");
  const players = playerList(payload.players);
  const arena = createArena(projectId, roomId);
  arena.start(players);
  context.plugins.observe.fire("started", { roomId, playerCount: players.length });
  if (!durable) arenas.set(projectId, roomId, arena);
  return arenaSnapshot(arena);
}

export function input(context: PluginContext, request: unknown) {
  const payload = requireProjectInput(context, request);
  const arena = routeArena(context, payload);
  const playerId = requiredString(payload.playerId, "player id is required");
  if (typeof payload.sequence !== "number") throw new Error("invalid action sequence");
  arena.action(playerId, payload.sequence, payload.payload);
  return { projectId: arena.projectId, roomId: arena.roomId, accepted: true };
}

function admittedPlayer(context: PluginContext, arena: ReturnType<typeof createArena>): string {
  const actor = context.auth?.caller;
  if (!actor || actor.kind !== "user" || !actor.authenticated || !actor.id.startsWith(context.project.id + ":") ||
      arena.getState() !== "active" || !arena.players.includes(actor.id)) throw new Error("arena membership required");
  return actor.id;
}

export function connect(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const arena = routeArena(context, payload);
  admittedPlayer(context, arena);
  return { admitted: true };
}

export function playerInput(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const arena = routeArena(context, payload);
  const playerId = admittedPlayer(context, arena);
  if (payload.playerId !== undefined && payload.playerId !== playerId) throw new Error("player identity mismatch");
  if (typeof payload.sequence !== "number") throw new Error("invalid action sequence");
  arena.action(playerId, payload.sequence, payload.payload);
  return { projectId: arena.projectId, roomId: arena.roomId, accepted: true };
}

export function snapshot(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const arena = routeArena(context, payload);
  const restored = payload._brainArena as { result?: { winnerIds: string[]; completedAt: string; draw?: true }; interruption?: { reason: string; interruptedAt: string } } | undefined;
  const summary = arenaSnapshot(arena);
  if (summary.state === "finished" && restored?.result) {
    const { winnerIds, completedAt, draw } = restored.result;
    const match = { resultId: `${arena.projectId}:${arena.roomId}-${Date.parse(completedAt)}`, projectId: arena.projectId, roomId: arena.roomId, winnerIds, completedAt, ...(draw === true ? { draw } : {}) };
    validateMatchResult(match);
    return { ...summary, result: match };
  }
  if (summary.state === "interrupted" && restored?.interruption) return { ...summary, interruption: restored.interruption };
  return summary;
}

export function interrupt(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const roomId = routeRoomId(payload);
  requireOperator(context, "arena.admin.manage", roomId);
  if (!Object.hasOwn(payload, "_brainArena")) throw new Error("host arena snapshot required");
  const arena = routeArena(context, payload);
  const reason = requiredString(payload.reason, "interruption reason required");
  const interruptedAt = requiredString(payload.interruptedAt, "host interruption time required");
  if (arena.getState() !== "active" || reason.length > 256 || !Number.isFinite(Date.parse(interruptedAt))) throw new Error("invalid arena interruption");
  context.plugins.observe.fire("interrupted", { roomId });
  return { ...arenaSnapshot(arena), state: "interrupted", interruption: { reason, interruptedAt } };
}

export function result(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const arena = routeArena(context, payload);
  const completedAt = requiredString(payload.completedAt, "completion time is required");
  const finished = arena.result(playerList(payload.winnerIds), completedAt);
  context.plugins.observe.fire("finished", { roomId: arena.roomId, winnerCount: finished.winnerIds.length });
  return finished;
}

function routeRoomId(payload: Record<string, unknown>): string {
  const roomId = requiredString(payload.roomId, "room id is required");
  if (roomId.length > 128) throw new Error("invalid arena room");
  return validateProjectId(roomId, "invalid arena room");
}

function routeArena(context: PluginContext, payload: Record<string, unknown>) {
  const roomId = routeRoomId(payload);
  if (Object.hasOwn(payload, "_brainArena")) {
    const stored = payload._brainArena as { state?: ArenaState; players?: unknown; sequences?: unknown } | null;
    if (!stored || !["active", "finished", "interrupted"].includes(stored.state ?? "") ||
        !stored.sequences || typeof stored.sequences !== "object" || Array.isArray(stored.sequences))
      throw new Error("invalid stored arena");
    const players = playerList(stored.players);
    if (players.length < 2 || new Set(players).size !== players.length) throw new Error("invalid stored players");
    const sequences = new Map<string, number>();
    for (const [player, sequence] of Object.entries(stored.sequences)) {
      if (!players.includes(player) || typeof sequence !== "number" || !Number.isSafeInteger(sequence) || sequence < 1)
        throw new Error("invalid stored sequence");
      sequences.set(player, sequence);
    }
    return createArena(context.project.id, roomId, { state: stored.state!, players, sequences });
  }
  const arena = arenas.get(context.project.id, roomId);
  if (!arena) throw new Error("arena not found");
  return arena;
}

function playerList(value: unknown): string[] {
  if (!Array.isArray(value) || value.length > 64 ||
      value.some((player: unknown) => typeof player !== "string" || !player.trim() || player.length > 128))
    throw new Error("invalid arena players");
  return value as string[];
}

function arenaSnapshot(arena: ReturnType<typeof createArena>) {
  return { projectId: arena.projectId, roomId: arena.roomId, state: arena.getState(), players: [...arena.players] };
}

/** Start only from the host-owned matched-room roster; active retries do not reset state. */
export function startMatchedArena(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const roomId = routeRoomId(payload);
  const caller = context.auth?.caller;
  if (context.execution.operation !== "arena.player.start" || !caller?.authenticated ||
      caller.kind !== "user" || !context.auth?.can("arena.player.start", roomId))
    throw new Error("player arena authorization required");
  const players = playerList(payload.players);
  if (!players.includes(caller.id) || players.length < 2 || new Set(players).size !== players.length ||
      players.some(player => !player.startsWith(context.project.id + ":") || player.length <= context.project.id.length + 1) ||
      !Object.hasOwn(payload, "_brainArena"))
    throw new Error("matched arena membership required");
  if (payload._brainArena === null) return { ...start(context, payload), created: true };
  const arena = routeArena(context, payload);
  if (arena.getState() !== "active" || arena.players.length !== players.length ||
      arena.players.some((player, index) => player !== players[index]))
    throw new Error("matched arena already ended or membership changed");
  return { ...arenaSnapshot(arena), created: false };
}

/** A reconnectable player projection, not the operator's raw snapshot. */
export function playerSnapshot(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const roomId = routeRoomId(payload);
  const caller = context.auth?.caller;
  if (context.execution.operation !== "arena.player.snapshot" || !caller?.authenticated ||
      caller.kind !== "user" || !caller.id.startsWith(context.project.id + ":") ||
      !context.auth?.can("arena.snapshot", roomId))
    throw new Error("player arena authorization required");
  const stored = payload._brainArena as { matchId?: unknown; sequences?: Record<string, number>; result?: { winnerIds: string[]; completedAt: string; draw?: true } } | undefined;
  if (!stored || stored.matchId !== roomId) throw new Error("host matched arena snapshot required");
  const arena = routeArena(context, payload);
  if (!arena.players.includes(caller.id)) throw new Error("arena membership required");
  const view = { ...arenaSnapshot(arena), lastSequence: stored.sequences?.[caller.id] ?? 0 };
  if (view.state === "finished") {
    const finished = stored.result;
    if (!finished || !Array.isArray(finished.winnerIds) ||
        (finished.winnerIds.length === 0 ? finished.draw !== true : finished.draw !== undefined) ||
        new Set(finished.winnerIds).size !== finished.winnerIds.length ||
        finished.winnerIds.some(winner => !arena.players.includes(winner)))
      throw new Error("invalid stored arena result");
    const result = { resultId: `${arena.projectId}:${roomId}-${Date.parse(finished.completedAt)}`,
      projectId: arena.projectId, roomId, winnerIds: [...finished.winnerIds], completedAt: finished.completedAt, ...(finished.draw === true ? { draw: finished.draw } : {}) };
    validateMatchResult(result);
    return { ...view, result };
  }
  return view;
}
