import { requireOperator, requireProjectInput, requiredString, type PluginContext } from "../sdk-typescript/src/index.js";

type Score = { userId: string; score: number };
type RankedScore = Score & { rank: number };
type League = { projectId: string; leagueId: string; name: string; scores: Score[] };

const maxPlayers = 1000;

export function createLeague(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const leagueId = leagueIdentifier(payload.leagueId);
  requireOperator(context, "leaderboards.create", leagueId);
  if (payload._brainLeague !== null) throw new Error("league already exists or storage unavailable");
  const name = leagueName(payload.name);
  const state: League = { projectId: context.project.id, leagueId, name, scores: [] };
  return { state, result: { leagueId, name, totalPlayers: 0 } };
}

export function setScore(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const leagueId = leagueIdentifier(payload.leagueId);
  const userId = requirePlayer(context, "leaderboards.score", leagueId);
  if (Object.hasOwn(payload, "userId") || Object.hasOwn(payload, "playerId")) {
    throw new Error("score owner is determined by the session");
  }
  const league = storedLeague(context, payload, leagueId);
  const score = validatedScore(payload.score);
  const scores = league.scores.filter(entry => entry.userId !== userId);
  if (scores.length >= maxPlayers) throw new Error("league capacity reached");
  const state = { ...league, scores: [...scores, { userId, score }] };
  return { state, result: { leagueId, userId, score } };
}

export function readLeaderboard(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const leagueId = leagueIdentifier(payload.leagueId);
  const userId = requirePlayer(context, "leaderboards.read", leagueId);
  return { result: standings(storedLeague(context, payload, leagueId), userId) };
}

export function inspectLeague(context: PluginContext, input: unknown) {
  const payload = requireProjectInput(context, input);
  const leagueId = leagueIdentifier(payload.leagueId);
  requireOperator(context, "leaderboards.inspect", leagueId);
  return { result: standings(storedLeague(context, payload, leagueId)) };
}

function standings(league: League, userId?: string) {
  const ordered: RankedScore[] = [...league.scores]
    .sort((a, b) => b.score - a.score || (Number(a.userId > b.userId) - Number(a.userId < b.userId)))
    .map((entry, index) => ({ ...entry, rank: index + 1 }));
  return {
    leagueId: league.leagueId,
    name: league.name,
    totalPlayers: ordered.length,
    top10: ordered.slice(0, 10),
    current: ordered.find(entry => entry.userId === userId) ?? null,
  };
}

function leagueIdentifier(value: unknown): string {
  if (typeof value !== "string" || !/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(value)) {
    throw new Error("invalid league id");
  }
  return value;
}

function leagueName(value: unknown): string {
  const name = requiredString(value, "league name required");
  if (name.length > 80) throw new Error("invalid league name");
  return name;
}

function validatedScore(value: unknown): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) {
    throw new Error("score must be a nonnegative safe integer");
  }
  return value;
}

function projectPlayer(project: string, userId: unknown): userId is string {
  return typeof userId === "string" && userId.startsWith(project + ":") &&
    /^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$/.test(userId.slice(project.length + 1));
}

function requirePlayer(context: PluginContext, capability: string, leagueId: string): string {
  const auth = context.auth;
  if (!auth || !auth.caller.authenticated || auth.caller.kind !== "user" ||
      !projectPlayer(context.project.id, auth.caller.id) ||
      !auth.can(capability, leagueId)) {
    throw new Error("player authorization required");
  }
  return auth.caller.id;
}

function storedLeague(context: PluginContext, payload: Record<string, unknown>, leagueId: string): League {
  const value = payload._brainLeague as Partial<League> | null | undefined;
  if (!value || value.projectId !== context.project.id || value.leagueId !== leagueId ||
      typeof value.name !== "string" || leagueName(value.name) !== value.name ||
      !Array.isArray(value.scores) || value.scores.length > maxPlayers) {
    throw new Error("league unavailable");
  }
  const seen = new Set<string>();
  const scores: Score[] = [];
  for (const entry of value.scores) {
    if (!entry || !projectPlayer(context.project.id, entry.userId) || seen.has(entry.userId)) {
      throw new Error("invalid league snapshot");
    }
    seen.add(entry.userId);
    scores.push({ userId: entry.userId, score: validatedScore(entry.score) });
  }
  return { projectId: context.project.id, leagueId, name: value.name, scores };
}
