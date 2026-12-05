import assert from "node:assert/strict";
import { test } from "node:test";
import { dispatchRequest } from "../../plugins/auth/service.js";
import { AccountSignup } from "../../plugins/auth/accounts.js";
import { GuestSessionIssuer } from "../../plugins/auth/sessions.js";
import { pluginRequest, type PluginContext, type InvocationActor } from "../../plugins/sdk-typescript/src/index.js";

const projectId = "durable-auth";
const operator: InvocationActor = { kind: "operator", id: "operator", authenticated: true, level: "authenticated" };
const anonymous: InvocationActor = { kind: "public", id: "", authenticated: false, level: "anonymous" };

function authContext(operation: string, capability = "", resource = "", actor = anonymous, events: string[] = []): PluginContext {
  return {
    project: { id: projectId, active: true },
    plugin: { id: "auth", version: "1" },
    execution: { operation },
    auth: { actor, caller: actor, permissions: capability ? [{ operation, capability, resource }] : [],
      can: (requested, key = "") => capability !== "" && requested === capability && key === resource },
    plugins: { observe: { fire(event) { events.push(event); } } },
  };
}

function durable(operation: string, payload: Record<string, unknown>, stored: unknown) {
  return pluginRequest("auth", projectId, "auth", "1", operation, { ...payload, _brainAuth: stored });
}

test("durable authentication restores only the host-provided account and session snapshot", async () => {
  const signupContext = authContext("auth.signup");
  const created = await dispatchRequest("signup", durable("auth.signup", { username: "alice", password: "fixture-password" }, {}), signupContext) as { result: { username: string; userId: string }; passwordHash: string };
  assert.deepEqual(created.result, { username: "alice", userId: projectId + ":alice" });
  assert.match(created.passwordHash, /^\$argon2/);
  assert.notEqual(created.passwordHash, "fixture-password");
  const account = { ...created.result, passwordHash: created.passwordHash };
  const signinContext = authContext("auth.signin");
  await assert.rejects(async () => dispatchRequest("signin", durable("auth.signin", { username: "alice", password: "wrong" }, { account }), signinContext), /invalid credentials/);
  await assert.rejects(async () => dispatchRequest("signin", durable("auth.signin", { username: "alice", password: "fixture-password" }, { account: { ...account, userId: "foreign:alice" } }), signinContext), /invalid account state/);
  const signed = await dispatchRequest("signin", durable("auth.signin", { username: "alice", password: "fixture-password" }, { account }), signinContext) as { result: { token: string }; expiresAt: number };
  assert.ok(signed.result.token);
  assert.ok(signed.expiresAt > Date.now());
  const session = { projectId, username: "alice", expiresAt: signed.expiresAt };
  const token = signed.result.token;
  assert.deepEqual(await dispatchRequest("identity", durable("auth.identity", { token }, { account, session }), authContext("auth.identity")), { userId: projectId + ":alice" });
  assert.deepEqual(await dispatchRequest("session", durable("auth.session", { token }, { session }), authContext("auth.session")), { username: "alice" });
  await assert.rejects(async () => dispatchRequest("session", durable("auth.session", { token }, { session: { ...session, projectId: "other" } }), authContext("auth.session")), /invalid session state/);
  await assert.rejects(async () => dispatchRequest("session", durable("auth.session", {}, { session }), authContext("auth.session")), /invalid session state/);
  await assert.rejects(async () => dispatchRequest("session", durable("auth.session", { token }, { session: { ...session, expiresAt: 0 } }), authContext("auth.session")), /invalid session/);
  const guest = await dispatchRequest("guest", durable("auth.guest", {}, {}), authContext("auth.guest")) as { result: { userId: string; guest: boolean }; expiresAt: number };
  assert.ok(guest.result.userId.startsWith(projectId + ":guest-"));
  assert.equal(guest.result.guest, true);
  assert.ok(guest.expiresAt > Date.now());
});

test("guest refresh requires an unexpired host-owned recovery record", async () => {
  const guest = await dispatchRequest("guest", durable("auth.guest", {}, {}), authContext("auth.guest")) as {
    result: { token: string; username: string; userId: string; refreshToken: string }; expiresAt: number; refreshExpiresAt: number;
  };
  assert.match(guest.result.refreshToken, /^[a-f0-9]{64}$/);
  assert.notEqual(guest.result.refreshToken, guest.result.token);
  assert.ok(guest.refreshExpiresAt > guest.expiresAt);
  const refresh = { projectId, username: guest.result.username, expiresAt: guest.refreshExpiresAt };
  const input = { refreshToken: guest.result.refreshToken };
  const events: string[] = [];
  const renewed = await dispatchRequest("refreshGuest", durable("auth.refresh", input, { refresh }), authContext("auth.refresh", "", "", anonymous, events)) as {
    result: { token: string; userId: string }; expiresAt: number;
  };
  assert.equal(renewed.result.userId, guest.result.userId);
  assert.notEqual(renewed.result.token, guest.result.token);
  assert.deepEqual(events, ["session.established"]);
  for (const invalid of [undefined, {...refresh, projectId: "foreign"}, {...refresh, username: "registered"}, {...refresh, expiresAt: 0}]) {
    await assert.rejects(async () => dispatchRequest("refreshGuest", durable("auth.refresh", input, { refresh: invalid }), authContext("auth.refresh")), /invalid guest recovery/);
  }
  await assert.rejects(async () => dispatchRequest("refreshGuest", durable("auth.refresh", input, { refresh })), /host project context required/);
  assert.throws(() => dispatchRequest("refreshGuest", pluginRequest("auth", projectId, "auth", "1", "auth.refresh", input)), /not exported/);
});

test("durable auth rejects missing context, corrupt snapshots and unadmitted admin operations", async () => {
  await assert.rejects(async () => dispatchRequest("guest", durable("auth.guest", {}, {})), /host project context required/);
  for (const snapshot of [null, 1, []]) {
    await assert.rejects(async () => dispatchRequest("guest", durable("auth.guest", {}, snapshot), authContext("auth.guest")), /invalid stored authentication state/);
  }
  await assert.rejects(async () => dispatchRequest("guest", durable("auth.guest", { projectId: "foreign" }, {}), authContext("auth.guest")), /project context mismatch/);
  const page = { rows: [{ username: "alice", userId: projectId + ":alice", guest: false, activeSessions: 1 }], next: "" };
  const readContext = authContext("auth.admin.accounts", "auth.admin.read", "", operator);
  const read = durable("auth.admin.accounts", {}, { page });
  await assert.rejects(async () => dispatchRequest("listAccounts", read, authContext("auth.admin.accounts")), /operator authorization/);
  assert.deepEqual(await dispatchRequest("listAccounts", read, readContext), page);
  for (const invalid of [undefined, { rows: {}, next: "" }, { rows: [], next: 1 }]) {
    await assert.rejects(async () => dispatchRequest("listAccounts", durable("auth.admin.accounts", {}, { page: invalid }), readContext), /invalid account page/);
  }
  const events: string[] = [];
  const manage = authContext("auth.admin.sessions.revoke", "auth.admin.manage", "alice", operator, events);
  await assert.rejects(async () => dispatchRequest("revokeSessions", durable("auth.admin.sessions.revoke", {}, {}), manage), /invalid username/);
  await assert.rejects(async () => dispatchRequest("revokeSessions", durable("auth.admin.sessions.revoke", { username: "bob" }, {}), manage), /operator authorization/);
  assert.deepEqual(await dispatchRequest("revokeSessions", durable("auth.admin.sessions.revoke", { username: "alice" }, {}), manage), { username: "alice", revoked: 0 });
  assert.deepEqual(events, ["sessions.revoked"]);
});

test("durable account management uses the exact operator scope and redacted session summary", async () => {
  const summary = { username: "alice", activeSessions: 2, earliestExpiry: 100, latestExpiry: 200 };
  const inspect = durable("auth.admin.sessions.inspect", { username: "alice" }, { sessions: summary });
  const read = authContext("auth.admin.sessions.inspect", "auth.admin.read", "alice", operator);
  assert.deepEqual(await dispatchRequest("inspectSessions", inspect, read), summary);
  await assert.rejects(async () => dispatchRequest("inspectSessions", inspect, authContext("auth.admin.sessions.inspect", "auth.admin.read", "bob", operator)), /operator authorization/);
  const events: string[] = [];
  const manage = authContext("auth.admin.accounts.suspend", "auth.admin.manage", "alice", operator, events);
  assert.deepEqual(await dispatchRequest("suspendAccount", durable("auth.admin.accounts.suspend", { username: "alice" }, {}), manage), { username: "alice", suspended: true });
  assert.deepEqual(events, ["account.status.changed"]);
  await assert.rejects(async () => dispatchRequest("suspendAccount", durable("auth.admin.accounts.suspend", { username: "bob" }, {}), manage), /operator authorization/);
});

test("durable authentication validates recovery record types and operation binding", async () => {
  const refresh = { projectId, username: "guest-0123456789abcdef", expiresAt: Date.now() + 60000 };
  const input = { refreshToken: "a".repeat(64) };
  for (const patch of [{ username: 1 }, { username: "" }, { expiresAt: 0.5 }, { expiresAt: Infinity }]) {
    await assert.rejects(async () => dispatchRequest("refreshGuest", durable("auth.refresh", input, { refresh: { ...refresh, ...patch } }), authContext("auth.refresh")), /invalid guest recovery/);
  }
  for (const refreshToken of [undefined, 1, "", "z".repeat(64)]) {
    await assert.rejects(async () => dispatchRequest("refreshGuest", durable("auth.refresh", { refreshToken }, { refresh }), authContext("auth.refresh")), /invalid guest recovery/);
  }
  await assert.rejects(async () => dispatchRequest("refreshGuest", durable("auth.refresh", input, { refresh }), authContext("auth.guest")), /invalid guest recovery/);
});

test("durable operator session summaries reject inconsistent counts and guest account changes", async () => {
  const read = authContext("auth.admin.sessions.inspect", "auth.admin.read", "alice", operator);
  const summary = { username: "alice", activeSessions: 2 };
  for (const sessions of [undefined, { ...summary, username: "bob" }, { ...summary, activeSessions: 0.5 }, { ...summary, activeSessions: -1 }]) {
    await assert.rejects(async () => dispatchRequest("inspectSessions", durable("auth.admin.sessions.inspect", { username: "alice" }, { sessions }), read), /invalid session summary/);
  }
  const events: string[] = [];
  const manage = authContext("auth.admin.accounts.reactivate", "auth.admin.manage", "alice", operator, events);
  assert.deepEqual(await dispatchRequest("reactivateAccount", durable("auth.admin.accounts.reactivate", { username: "alice" }, {}), manage), { username: "alice", suspended: false });
  const guest = "guest-0123456789abcdef";
  const guestContext = authContext("auth.admin.accounts.suspend", "auth.admin.manage", guest, operator, events);
  await assert.rejects(async () => dispatchRequest("suspendAccount", durable("auth.admin.accounts.suspend", { username: guest }, {}), guestContext), /registered account required/);
  assert.deepEqual(events, ["account.status.changed"]);
});

test("durable authentication rejects a successful operation without its required stored effect", async (t) => {
  // Inject a faulty service result, not a bypass of the durable dispatcher.
  // A nominal success must not issue an account or session receipt without
  // the matching state created by the service.
  t.mock.method(AccountSignup.prototype, "signup", async () => ({ username: "alice", userId: projectId + ":alice" }));
  await assert.rejects(async () => dispatchRequest("signup", durable("auth.signup", { username: "alice", password: "fixture-password" }, {}), authContext("auth.signup")), /account state missing/);
  const result = { username: "guest-0123456789abcdef", userId: projectId + ":guest-0123456789abcdef", guest: true };
  const issue = t.mock.method(GuestSessionIssuer.prototype, "guest", () => result as unknown as ReturnType<GuestSessionIssuer["guest"]>);
  await assert.rejects(async () => dispatchRequest("guest", durable("auth.guest", {}, {}), authContext("auth.guest")), /session state missing/);
  issue.mock.mockImplementation(() => ({ ...result, token: "a".repeat(64) }));
  await assert.rejects(async () => dispatchRequest("guest", durable("auth.guest", {}, {}), authContext("auth.guest")), /session state missing/);
});
