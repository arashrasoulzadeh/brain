import { deepEqual, equal, rejects, throws } from "node:assert/strict";
import { test } from "node:test";
import { GameClient, type GameSnapshot } from "../../clients/javascript/src/index.js";

function snapshot(revision: number): GameSnapshot {
  const players = ["dev:alice", "dev:bob"] as const;
  const board: ("X" | "O" | null)[] = Array(9).fill(null);
  const moves = Array.from({ length: revision }, (_, i) => {
    board[i] = i % 2 === 0 ? "X" : "O";
    return { revision: i, playerId: players[i % 2], cell: i };
  });
  return { projectId: "dev", roomId: "match-1", pluginVersion: "0.1.0", players, revision,
    game: { board, turn: players[revision % 2], status: "active", winnerId: null, draw: false },
    history: { fromRevision: 0, moves } };
}

function fixture() {
  const calls: { url: string; body: unknown; auth: string | null }[] = [];
  const sockets: { url: string; protocols: string[] }[] = [];
  let token = "first-session";
  let status = 200;
  let frames: (socket: WebSocket, index: number) => void = () => {};
  const request: typeof fetch = async (input, init) => {
    const url = String(input);
    calls.push({ url, body: JSON.parse(String(init?.body)), auth: new Headers(init?.headers).get("Authorization") });
    if (status !== 200) return new Response("denied", { status });
    const data = url.endsWith("/ws") ? { ticket: String(calls.length).padEnd(43, "a"), protocol: "brain.v1" } : snapshot(url.endsWith("/move") ? 1 : 0);
    return new Response(JSON.stringify(data));
  };
  const client = new GameClient("https://brain.example", "dev", "match-1", () => token, {
    fetch: request, retryBaseMs: 1,
    socket: (url, protocols) => {
      sockets.push({ url, protocols });
      const socket = { protocol: "brain.v1", onopen: null, onmessage: null, onclose: null, onerror: null, close() {} } as unknown as WebSocket;
      const index = sockets.length;
      queueMicrotask(() => {
        socket.onopen?.call(socket, new Event("open"));
        frames(socket, index);
      });
      return socket;
    },
  });
  return { client, calls, sockets, setToken(value: string) { token = value; }, setStatus(value: number) { status = value; },
    setFrames(value: typeof frames) { frames = value; } };
}

function emit(socket: WebSocket, value: unknown) {
  socket.onmessage?.call(socket, { data: JSON.stringify(value) } as MessageEvent);
}

function close(socket: WebSocket, code: number) {
  socket.onclose?.call(socket, { code } as CloseEvent);
}

test("game client binds HTTP routes and does not retry failed moves", async () => {
  const f = fixture();
  equal((await f.client.start()).revision, 0);
  equal((await f.client.move(0, 0)).revision, 1);
  equal((await f.client.snapshot()).revision, 0);
  deepEqual(f.calls.map(c => c.body), [{}, { cell: 0, expectedRevision: 0 }, {}]);
  deepEqual(f.calls.map(c => c.url), ["start", "move", "snapshot"].map(action => "https://brain.example/dev/games/tic-tac-toe/match-1/" + action));
  f.setStatus(409);
  await rejects(f.client.move(1, 1), /HTTP 409/);
  equal(f.calls.length, 4);
  throws(() => f.client.move(9, 0), /invalid game move/);
  throws(() => new GameClient("https://brain.example", "dev", "../room", () => "token"), /invalid game room/);
  throws(() => new GameClient("http://brain.example", "dev", "match-1", () => "token"), /require HTTPS/);
  new GameClient("http://127.0.0.1:18082", "dev", "match-1", () => "token");
});

test("game watch reconnects with fresh tickets and credentials, suppresses duplicate revisions", async () => {
  const f = fixture();
  const controller = new AbortController();
  const revisions: number[] = [];
  f.setFrames((socket, index) => {
    if (index === 1) {
      emit(socket, snapshot(0));
      emit(socket, snapshot(1));
      f.setToken("renewed-session");
      close(socket, 1006);
    } else {
      emit(socket, snapshot(1));
      emit(socket, snapshot(2));
    }
  });
  await f.client.watch(value => {
    revisions.push(value.revision);
    if (value.revision === 2) controller.abort();
  }, controller.signal);
  deepEqual(revisions, [0, 1, 2]);
  deepEqual(f.calls.map(c => c.auth), ["Bearer first-session", "Bearer renewed-session"]);
  deepEqual(f.calls.map(c => c.body), Array(2).fill({ path: "/games/tic-tac-toe/match-1/watch" }));
  equal(f.sockets.length, 2);
  equal(f.sockets[0].url, "wss://brain.example/dev/ws");
  equal(f.sockets[0].protocols[0], "brain.v1");
  equal(f.sockets[0].protocols[1] === f.sockets[1].protocols[1], false);
});

test("game watch stops on authorization denial, bad snapshot or revision rollback", async () => {
  const signal = new AbortController().signal;
  const denied = fixture();
  denied.setStatus(403);
  await rejects(denied.client.watch(() => {}, signal), /HTTP 403/);
  equal(denied.calls.length, 1);
  equal(denied.sockets.length, 0);
  const revoked = fixture();
  revoked.setFrames(socket => close(socket, 1008));
  await rejects(revoked.client.watch(() => {}, signal), /closed: 1008/);
  equal(revoked.calls.length, 1);
  const invalid = fixture();
  invalid.setFrames(socket => emit(socket, { ...snapshot(0), projectId: "other" }));
  await rejects(invalid.client.watch(() => {}, signal), /invalid game snapshot/);
  const stale = fixture();
  stale.setFrames(socket => {
    emit(socket, snapshot(1));
    emit(socket, snapshot(0));
  });
  await rejects(stale.client.watch(() => {}, signal), /revision regressed/);
  const exhausted = fixture();
  exhausted.setFrames(socket => close(socket, 1006));
  await rejects(exhausted.client.watch(() => {}, signal), /reconnect exhausted/);
  equal(exhausted.sockets.length, 6);
});
