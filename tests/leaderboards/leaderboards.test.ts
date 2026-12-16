import assert from "node:assert/strict";
import { test } from "node:test";
import { createLeague, inspectLeague, readLeaderboard, setScore } from "../../plugins/leaderboards/index.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

function context(project: string, operation: string, kind: "operator" | "user", id: string): PluginContext {
  const caller = { kind, id, authenticated: true, level: "authenticated" as const };
  return {
    project: { id: project, active: true },
    plugin: { id: "leaderboards", version: "0.1.0" },
    execution: { operation },
    auth: { actor: caller, caller, permissions: [], can: (capability, resource) => capability === operation && resource === "gold" },
    plugins: { observe: { fire() {} } },
  };
}

test("project leagues store absolute scores and return the top ten plus the caller's rank", () => {
  const admin = context("alpha", "leaderboards.create", "operator", "root");
  let state = createLeague(admin, { leagueId: "gold", name: "Gold", _brainLeague: null }).state;
  const submit = (id: string, score: number) => {
    const response = setScore(context("alpha", "leaderboards.score", "user", "alpha:" + id), { leagueId: "gold", score, _brainLeague: state });
    state = response.state;
    return response.result;
  };
  for (let i = 0; i < 12; i++) submit("player" + i, 100 - i);
  const read = () => readLeaderboard(context("alpha", "leaderboards.read", "user", "alpha:player11"), { leagueId: "gold", _brainLeague: state }).result;
  assert.equal(read().top10.length, 10);
  assert.equal(read().current?.rank, 12);
  assert.equal(read().current?.score, 89);
  assert.equal(submit("player11", 100).score, 100);
  assert.equal(read().current?.rank, 2);
  submit("player11", 0);
  assert.equal(read().current?.rank, 12);
  assert.equal(read().totalPlayers, 12);
  assert.equal(readLeaderboard(context("alpha", "leaderboards.read", "user", "alpha:new"), { leagueId: "gold", _brainLeague: state }).result.current, null);
  assert.equal(inspectLeague(context("alpha", "leaderboards.inspect", "operator", "root"), { leagueId: "gold", _brainLeague: state }).result.totalPlayers, 12);
});

test("reject invalid scores, impersonation, missing or foreign leagues and non-operator creation", () => {
  const admin = context("alpha", "leaderboards.create", "operator", "root");
  const input = { leagueId: "gold", name: "Gold", _brainLeague: null };
  const state = createLeague(admin, input).state;
  const user = context("alpha", "leaderboards.score", "user", "alpha:alice");
  assert.throws(() => createLeague(user, input));
  assert.throws(() => createLeague(admin, { ...input, _brainLeague: state }));
  assert.throws(() => setScore(user, { leagueId: "gold", score: 1, _brainLeague: null }));
  assert.throws(() => setScore(user, { leagueId: "gold", score: 1, userId: "alpha:bob", _brainLeague: state }));
  assert.throws(() => setScore(user, { leagueId: "gold", score: 1, projectId: "beta", _brainLeague: state }));
  assert.throws(() => setScore(context("beta", "leaderboards.score", "user", "beta:alice"), { leagueId: "gold", score: 1, _brainLeague: state }));
  assert.throws(() => setScore(context("alpha", "leaderboards.score", "operator", "root"), { leagueId: "gold", score: 1, _brainLeague: state }));
  for (const score of [-1, 0.1, Infinity, NaN, Number.MAX_SAFE_INTEGER + 1, "123", null]) {
    assert.throws(() => setScore(user, { leagueId: "gold", score, _brainLeague: state }));
  }
});

test("league identifiers, names, sessions and snapshots are validated at every worker boundary", () => {
  const admin = context("alpha", "leaderboards.create", "operator", "root");
  const user = context("alpha", "leaderboards.score", "user", "alpha:alice");
  const input = { leagueId: "gold", name: "Gold", _brainLeague: null };
  const state = createLeague(admin, input).state;
  const submit = (snapshot: unknown, ctx: PluginContext = user) =>
    setScore(ctx, { leagueId: "gold", score: 12, _brainLeague: snapshot });
  for (const leagueId of [null, 12, "", "bad/id", "a".repeat(65)]) {
    assert.throws(() => createLeague(admin, { ...input, leagueId }), /invalid league id/);
  }
  assert.throws(() => createLeague(admin, { ...input, name: "a".repeat(81) }), /invalid league name/);
  assert.throws(() => createLeague(admin, { ...input, name: " " }), /league name required/);
  assert.throws(() => submit(state, { ...user, auth: undefined }), /player authorization/);
  const auth = user.auth!;
  assert.throws(() => submit(state, { ...user, auth: { ...auth, caller: { ...auth.caller, authenticated: false } } }), /player authorization/);
  for (const id of ["beta:alice", "alpha:", "alpha:bad/name"]) {
    assert.throws(() => submit(state, context("alpha", "leaderboards.score", "user", id)), /player authorization/);
  }
  assert.throws(() => submit(state, context("alpha", "leaderboards.read", "user", "alpha:alice")), /player authorization/);
  assert.throws(() => setScore(user, { leagueId: "gold", playerId: "alpha:bob", score: 12, _brainLeague: state }), /score owner/);
  for (const snapshot of [
    undefined,
    { ...state, leagueId: "silver" },
    { ...state, name: 12 },
    { ...state, name: " Gold " },
    { ...state, scores: {} },
    { ...state, scores: Array.from({ length: 1001 }, (_, i) => ({ userId: "alpha:p" + i, score: 0 })) },
  ]) {
    assert.throws(() => submit(snapshot), /league unavailable/);
  }
  for (const scores of [
    [null],
    [{ userId: 1, score: 0 }],
    [{ userId: "beta:alice", score: 0 }],
    [{ userId: "alpha:bad/name", score: 0 }],
    [{ userId: "alpha:alice", score: 0 }, { userId: "alpha:alice", score: 1 }],
  ]) {
    assert.throws(() => submit({ ...state, scores }), /invalid league snapshot/);
  }
  assert.throws(() => submit({ ...state, scores: [{ userId: "alpha:alice", score: -1 }] }), /score must be/);
});

test("full leagues allow updates but reject new players, and ties use stable lexical order", () => {
  const admin = context("alpha", "leaderboards.create", "operator", "root");
  const state = createLeague(admin, { leagueId: "gold", name: "Gold", _brainLeague: null }).state;
  const full = { ...state, scores: Array.from({ length: 1000 }, (_, i) => ({ userId: "alpha:p" + i, score: 10 })) };
  const score = (id: string, snapshot: unknown) =>
    setScore(context("alpha", "leaderboards.score", "user", id), { leagueId: "gold", score: Number.MAX_SAFE_INTEGER, _brainLeague: snapshot });
  assert.throws(() => score("alpha:new", full), /league capacity reached/);
  const updated = score("alpha:p999", full).state;
  assert.equal(updated.scores.length, 1000);
  const result = readLeaderboard(context("alpha", "leaderboards.read", "user", "alpha:p999"), { leagueId: "gold", _brainLeague: updated }).result;
  assert.equal(result.current?.rank, 1);
  assert.equal(result.current?.score, Number.MAX_SAFE_INTEGER);
  assert.deepEqual(result.top10.slice(1, 4).map(entry => entry.userId), ["alpha:p0", "alpha:p1", "alpha:p10"]);
});
