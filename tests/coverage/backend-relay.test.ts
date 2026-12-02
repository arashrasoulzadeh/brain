import assert from "node:assert/strict";
import { test } from "node:test";
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { once } from "node:events";
import { setTimeout as delay } from "node:timers/promises";
import { request } from "node:http";

test("CI backend relay rejects a missing or invalid container identity", () => {
  for (const args of [[], ["short"], ["abcdef123456;echo"]]) {
    const result = spawnSync(process.execPath, ["scripts/admin-ci-backend-relay.mjs", ...args], { encoding: "utf8", timeout: 5000 });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /expected an isolated CI container ID/);
  }
});

test("CI backend relay bounds requests, correlates responses and drains pending requests on shutdown", async () => {
  const cwd = mkdtempSync(join(tmpdir(), "brain-relay-test-"));
  const preload = join(cwd, "preload.mjs");
  const childPath = join(cwd, "child.mjs");
  writeFileSync(childPath, [
    'import { createInterface } from "node:readline";',
    'for await (const line of createInterface({input:process.stdin})) {',
    '  const value = JSON.parse(line);',
    '  if (value.path === "/hold") { process.stderr.write("holding\\n"); continue; }',
    '  process.stdout.write("not-json\\n");',
    '  process.stdout.write(JSON.stringify({id:-1})+"\\n");',
    '  process.stdout.write(JSON.stringify({id:value.id,status:201,headers:{"content-type":"application/json"},body:Buffer.from(JSON.stringify({path:value.path,method:value.method,size:Buffer.from(value.body,"base64").length})).toString("base64")})+"\\n");',
    '}',
  ].join("\n"));
  writeFileSync(preload, [
    'import { createRequire, syncBuiltinESMExports } from "node:module";',
    'import assert from "node:assert/strict";',
    'const require = createRequire(import.meta.url);',
    'const cp = require("node:child_process");',
    'const http = require("node:http");',
    'const realSpawn = cp.spawn;',
    'cp.spawn = (command,args,options) => {',
    '  assert.equal(command,"docker");',
    '  assert.deepEqual(args.slice(0,6),["exec","-i","abcdef123456","node","--input-type=module","-e"]);',
    '  return realSpawn(process.execPath,[process.env.RELAY_FIXTURE_CHILD],options);',
    '};',
    'const listen = http.Server.prototype.listen;',
    'http.Server.prototype.listen = function(port,host,callback) {',
    '  assert.equal(port,18082); assert.equal(host,"127.0.0.1");',
    '  return listen.call(this,0,host,()=>{process.stdout.write("PORT "+this.address().port+"\\n"); callback();});',
    '};',
    'syncBuiltinESMExports();',
  ].join("\n"));
  const relay = spawn(process.execPath, ["--import", preload, resolve("scripts/admin-ci-backend-relay.mjs"), "abcdef123456"], {
    stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, RELAY_FIXTURE_CHILD: childPath },
  });
  let stdout = "", stderr = "";
  relay.stdout.on("data", chunk => { stdout += String(chunk); });
  relay.stderr.on("data", chunk => { stderr += String(chunk); });
  const exited = once(relay, "exit");
  try {
    for (let i = 0; i < 100 && !/PORT \d+/.test(stdout) && relay.exitCode === null; i++) await delay(25);
    const port = Number(stdout.match(/PORT (\d+)/)?.[1]);
    assert.ok(port > 0, stderr);
    const origin = "http://127.0.0.1:" + port;
    const valid = await fetch(origin + "/alpha/ws", { method: "POST", body: "é" });
    assert.equal(valid.status, 201);
    assert.deepEqual(await valid.json(), { path: "/alpha/ws", method: "POST", size: 2 });
    const invalid = await new Promise<number | undefined>((resolve, reject) => {
      const req = request({ host: "127.0.0.1", port, path: "//other", method: "GET" }, res => { res.resume(); resolve(res.statusCode); });
      req.on("error", reject);
      req.end();
    });
    assert.equal(invalid, 400);
    const data = Buffer.alloc(1024 * 1024 + 1);
    const tooBig = await fetch(origin + "/alpha/admin/actions", { method: "POST", body: data });
    assert.equal(tooBig.status, 413);
    const binary = await fetch(origin + "/alpha/admin/files/blob?key=sample", { method: "POST", body: data });
    assert.equal(binary.status, 201);
    assert.equal((await binary.json()).size, data.length);
    const pending = fetch(origin + "/hold", { signal: AbortSignal.timeout(5000) });
    for (let i = 0; i < 100 && !stderr.includes("holding"); i++) await delay(25);
    assert.match(stderr, /holding/, "backend did not receive pending request");
    relay.kill("SIGTERM");
    const stopped = await pending;
    assert.equal(stopped.status, 502);
    assert.match(await stopped.text(), /isolated backend stopped/);
    await exited;
  } finally {
    if (relay.exitCode === null && relay.signalCode === null) relay.kill("SIGKILL");
    await exited;
    rmSync(cwd, { recursive: true, force: true });
  }
});
