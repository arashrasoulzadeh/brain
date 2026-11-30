import assert from "node:assert/strict";
import { test } from "node:test";
import { GuestAuthClient, type GuestCredentialStorage } from "../../clients/javascript/src/index.js";

const token = "a".repeat(64);
const username = "guest-0123456789abcdef";
const userId = "dev:" + username;

test("first launch persists one credential and restart recovers the same guest", async () => {
  const values = new Map<string, string>();
  const storage: GuestCredentialStorage = {
    async read(scope) { return values.get(scope) ?? null; },
    async write(scope, value) { values.set(scope, value); },
  };
  const calls: string[] = [];
  const request: typeof fetch = async (input, init) => {
    const url = String(input);
    calls.push(url);
    assert.equal(init?.method, "POST");
    assert.equal(init?.redirect, "error");
    assert.equal(init?.cache, "no-store");
    if (url.endsWith("/guest")) {
      assert.deepEqual(JSON.parse(String(init?.body)), {});
      return Response.json({ token, username, userId, guest: true });
    }
    assert.deepEqual(JSON.parse(String(init?.body)), { token });
    return Response.json({ userId });
  };
  const client = new GuestAuthClient("https://brain.example", "dev", storage, request);
  const [first, concurrent] = await Promise.all([client.restoreOrCreate(), client.restoreOrCreate()]);
  assert.deepEqual(first, { token, username, userId, guest: true });
  assert.deepEqual(concurrent, first);
  assert.deepEqual(calls, ["https://brain.example/dev/auth/guest"]);
  const restarted = new GuestAuthClient("https://brain.example", "dev", storage, request);
  assert.deepEqual(await restarted.restoreOrCreate(), first);
  assert.deepEqual(calls, ["https://brain.example/dev/auth/guest", "https://brain.example/dev/auth/resume"]);
  assert.equal(values.get("https://brain.example/dev/auth"), token);
  assert.equal(values.has("https://brain.example/other/auth"), false);
});

test("recovery fails closed without replacing a saved identity", async () => {
  const storage: GuestCredentialStorage = {
    async read() { return token; },
    async write() { assert.fail("must not replace saved credentials"); },
  };
  const responses: (() => Promise<Response>)[] = [
    async () => new Response(null, { status: 403 }),
    async () => new Response(null, { status: 503 }),
    async () => { throw new TypeError("offline"); },
    async () => Response.json({ userId: "other:" + username }),
    async () => Response.json({ userId: "dev:registered" }),
  ];
  for (const response of responses) {
    const client = new GuestAuthClient("https://brain.example", "dev", storage, async input => {
      assert.ok(String(input).endsWith("/resume"));
      return response();
    });
    await assert.rejects(client.restoreOrCreate());
  }
  assert.throws(() => new GuestAuthClient("http://brain.example", "dev", storage));
});

test("invalid first-launch response and storage failure never return a usable session", async () => {
  let writes = 0;
  const storage: GuestCredentialStorage = {
    async read() { return null; },
    async write() { writes++; throw new Error("storage unavailable"); },
  };
  const invalid = new GuestAuthClient("https://brain.example", "dev", storage,
    async () => Response.json({ token, username, userId: "other:" + username, guest: true }));
  await assert.rejects(invalid.restoreOrCreate());
  assert.equal(writes, 0);
  const valid = new GuestAuthClient("https://brain.example", "dev", storage,
    async () => Response.json({ token, username, userId, guest: true }));
  await assert.rejects(valid.restoreOrCreate(), /storage unavailable/);
  assert.equal(writes, 1);
});
