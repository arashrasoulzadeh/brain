import assert from "node:assert/strict";
import { test } from "node:test";
import { create, accept, cancel, inspect, InviteCreator, InviteAccepter, InviteCodeAccepter } from "../../plugins/invites/index.js";
import type { Invite } from "../../plugins/invites/index.js";
import { invokeDirectHttps } from "../../plugins/functions/invocation.js";
import type { PluginContext } from "../../plugins/sdk-typescript/src/index.js";

test("invitation allocation rejects invalid durable input and uses host-supplied identity and clock", () => {
  const events: string[] = [];
  const actor = { kind: "operator" as const, id: "operator", authenticated: true, level: "authenticated" as const };
  const ctx: PluginContext = {
    project: { id: "alpha", active: true }, plugin: { id: "invites", version: "1" },
    execution: { operation: "invites.create" },
    auth: { actor, caller: actor, permissions: [], can: (capability, resource) => capability === "invites.inspect" && resource === "room" },
    plugins: { observe: { fire(event) { events.push(event); } } },
  };
  const input = { roomId: "room", target: "alice" };
  const now = Date.now();
  const allocation = { idPart: "fixture-id", codePart: "fixture-code", now };
  for (const patch of [{ idPart: "" }, { codePart: "" }, { now: 0.5 }]) {
    assert.throws(() => create(ctx, { ...input, _brainInvites: { ...allocation, ...patch } }), /invalid stored invitation allocation/);
  }
  for (const ttlSeconds of ["60", 0.5, 0, 86401]) {
    assert.throws(() => create(ctx, { ...input, ttlSeconds }), /invalid invite ttl/);
  }
  assert.throws(() => create(ctx, { ...input, roomId: "x".repeat(129) }), /invalid room id/);
  assert.deepEqual(events, []);
  const invite = create(ctx, { ...input, _brainInvites: allocation });
  assert.deepEqual(invite, { id: "alpha:invite-fixture-id", code: "INVITE-alpha-fixture-code", projectId: "alpha",
    roomId: "room", targetPlayerId: "alice", expiresAt: now + 60000, used: false });
  for (const snapshot of [null, {}, { records: {} }]) {
    assert.throws(() => inspect(ctx, { roomId: "room", _brainInvites: snapshot }), /invalid stored invitations/);
  }
  const expired = { ...invite, id: "expired", expiresAt: now - 1 };
  const used = { ...invite, id: "used", used: true };
  const foreign = { ...invite, id: "foreign", projectId: "beta" };
  const otherRoom = { ...invite, id: "other-room", roomId: "other" };
  const records = [invite, expired, used, foreign, otherRoom];
  const snapshot = { records };
  const view = inspect(ctx, { roomId: "room", _brainInvites: snapshot });
  assert.deepEqual(view.map(item => [item.id, item.status]), [[invite.id, "pending"], ["expired", "expired"], ["used", "accepted"]]);
  assert.ok(view.every(item => !Object.hasOwn(item, "code")));
  const request = { roomId: "room", playerId: "alice", _brainInvites: snapshot };
  for (const patch of [{}, { inviteId: invite.id, code: invite.code }, { inviteId: "x".repeat(257) }, { code: "x".repeat(257) },
    { inviteId: "foreign" }, { inviteId: "other-room" }, { inviteId: "missing" }, { inviteId: "expired" }, { inviteId: "used" }]) {
    assert.throws(() => accept(ctx, { ...request, ...patch }), /invite unavailable/);
  }
  for (const inviteId of ["missing", "foreign", "other-room", "expired", "used"]) {
    assert.throws(() => cancel(ctx, { roomId: "room", inviteId, _brainInvites: snapshot }), /invite unavailable/);
  }
  assert.deepEqual(cancel(ctx, { roomId: "room", inviteId: invite.id, _brainInvites: snapshot }), { id: invite.id, cancelled: true });
  assert.deepEqual(accept(ctx, { ...request, code: invite.code }), { ...invite, used: true, code: "" });
  assert.deepEqual(events, ["created", "cancelled", "accepted"]);
});

test("invitation primitive rejects malformed time and identity without consuming valid codes", () => {
  const records = new Map<string, Invite>();
  let seq = 0;
  const creator = new InviteCreator(records, () => ++seq);
  const accepter = new InviteAccepter(records);
  for (const [room, player, ttl, now] of [["", "alice", 1, 0], ["room", "", 1, 0], ["room", "alice", 0, 0],
    ["room", "alice", Infinity, 0], ["room", "alice", 1, NaN]] as const) {
    assert.throws(() => creator.create("alpha", room, player, ttl, now), /invalid invite/);
  }
  const valid = creator.create("alpha", "room", "alice", 1, 0);
  for (const [id, player, now] of [["", "alice", 1], [valid.id, "", 1], [valid.id, "alice", NaN],
    [valid.id, "bob", 1], ["missing", "alice", 1]] as const) {
    assert.throws(() => accepter.accept(id, "alpha", player, now), /invite unavailable/);
  }
  const code = new InviteCodeAccepter(records);
  assert.throws(() => code.acceptCode("missing", "alpha", "alice", 1), /invite unavailable/);
  assert.equal(code.acceptCode(valid.code, "alpha", "alice", 1).used, true);
});

test("HTTPS function invocation rejects local IPv6 targets before invoking the transport", async () => {
  let calls = 0;
  const fetcher = async (url: string, init?: RequestInit) => {
    calls++;
    assert.equal(url, "https://[2001:db8::1]/invoke");
    assert.equal(init?.redirect, "error");
    assert.equal(init?.method, "POST");
    return Response.json({ success: true, diagnostics: [] });
  };
  for (const host of ["::1", "::ffff:127.0.0.1", "fc00::1", "fd00::1", "fe80::1", "fe90::1", "fea0::1", "feb0::1"]) {
    await assert.rejects(invokeDirectHttps("https://[" + host + "]/invoke", {}, fetcher), /target denied/);
  }
  for (const endpoint of ["http://example.test", "https://user@example.test", "https://:password@example.test"]) {
    await assert.rejects(invokeDirectHttps(endpoint, {}, fetcher), /HTTPS endpoint required/);
  }
  assert.equal(calls, 0);
  assert.deepEqual(await invokeDirectHttps("https://[2001:db8::1]/invoke", {}, fetcher), { success: true, diagnostics: [] });
  assert.equal(calls, 1);
});
