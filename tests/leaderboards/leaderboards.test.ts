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
