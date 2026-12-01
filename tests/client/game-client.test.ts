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

test("game client rejects every malformed snapshot field without delivering it", async () => {
  const valid = snapshot(1);
  const game = valid.game;
  const history = valid.history;
  const move = history.moves[0];
  const malformed: unknown[] = [
    null, { ...valid, projectId: "other" }, { ...valid, roomId: "other" },
    { ...valid, pluginVersion: 1 }, { ...valid, pluginVersion: "" },
    { ...valid, players: null }, { ...valid, players: ["dev:alice"] },
    { ...valid, players: ["dev:alice", "dev:alice"] },
    { ...valid, players: ["dev:alice", 1] }, { ...valid, players: ["dev:alice", "other:bob"] },
    ...["1", 1.5, -1, 10].map(revision => ({ ...valid, revision })),
    { ...valid, game: null }, { ...valid, game: { ...game, board: null } },
    { ...valid, game: { ...game, board: [] } },
    { ...valid, game: { ...game, board: ["Z", ...Array(8).fill(null)] } },
    { ...valid, game: { ...game, turn: "dev:other" } },
    { ...valid, game: { ...game, status: "pending" } },
    { ...valid, game: { ...game, draw: 0 } },
    { ...valid, game: { ...game, winnerId: "dev:other" } },
    { ...valid, history: null },
    ...[0.5, -1, 2].map(fromRevision => ({ ...valid, history: { ...history, fromRevision } })),
    { ...valid, history: { ...history, moves: null } },
    { ...valid, history: { ...history, moves: [] } },
    ...[null, { ...move, revision: 1 }, { ...move, playerId: "dev:other" },
      { ...move, cell: 0.5 }, { ...move, cell: -1 }, { ...move, cell: 9 }]
      .map(entry => ({ ...valid, history: { ...history, moves: [entry] } })),
  ];
  for (const raw of malformed) {
    const client = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
      fetch: async () => new Response(JSON.stringify(raw)),
    });
    await rejects(client.snapshot(), /invalid game snapshot/);
  }
  const truncated = { ...valid, history: { fromRevision: 1, moves: [] } };
  const finished = { ...valid, game: { ...game, status: "finished", winnerId: "dev:alice" } };
  for (const raw of [truncated, finished]) {
    const client = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
      fetch: async () => new Response(JSON.stringify(raw)),
    });
    deepEqual(await client.snapshot(), raw);
  }
});

test("game client validates constructor, move and session boundaries", async () => {
  for (const delay of [0, 0.5, 1001, NaN]) {
    throws(() => new GameClient("https://brain.example", "dev", "match-1", () => "token", { retryBaseMs: delay }), /retry delay/);
  }
  throws(() => new GameClient("https://brain.example", "dev", "a".repeat(129), () => "token"), /invalid game room/);
  const f = fixture();
  for (const [cell, revision] of [[0.5, 0], [-1, 0], [9, 0], [0, 0.5], [0, -1], [0, 10]]) {
    throws(() => f.client.move(cell, revision), /invalid game move/);
  }
  for (const token of ["", "a".repeat(1025), "two words", 123]) {
    const client = new GameClient("https://brain.example", "dev", "match-1", () => token as string, {
      fetch: async () => { throw new Error("unexpected HTTP dispatch"); },
    });
    await rejects(client.start(), /session required/);
  }
});

test("game watch rejects malformed tickets and limits retryable HTTP statuses", async () => {
  const signal = new AbortController().signal;
  for (const ticket of [null, {}, { ticket: 1 }, { ticket: "short" }, { ticket: "a".repeat(43), protocol: "other" }]) {
    let calls = 0;
    const client = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
      fetch: async () => { calls++; return new Response(JSON.stringify(ticket)); },
      retryBaseMs: 1,
    });
    await rejects(client.watch(() => {}, signal), /invalid game socket ticket/);
    equal(calls, 1);
  }
  for (const status of [429, 500, 599]) {
    const f = fixture();
    f.setStatus(status);
    await rejects(f.client.watch(() => {}, signal), /reconnect exhausted/);
    equal(f.calls.length, 6);
    equal(f.sockets.length, 0);
  }
  for (const status of [428, 430, 499]) {
    const f = fixture();
    f.setStatus(status);
    await rejects(f.client.watch(() => {}, signal), new RegExp("HTTP " + status));
    equal(f.calls.length, 1);
  }
  let failures = 0;
  const client = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
    fetch: async () => { failures++; throw new TypeError("network disconnected"); },
    retryBaseMs: 1,
  });
  await rejects(client.watch(() => {}, signal), /reconnect exhausted/);
  equal(failures, 6);
});

test("game watch validates socket protocol, frame bytes and downstream errors", async () => {
  for (const data of [new Uint8Array(1), "x".repeat(65537), JSON.stringify({ ...snapshot(0), padding: "é".repeat(33000) })]) {
    const f = fixture();
    f.setFrames(socket => socket.onmessage?.call(socket, { data } as MessageEvent));
    await rejects(f.client.watch(() => {}, new AbortController().signal), /invalid game socket frame/);
    equal(f.sockets.length, 1);
  }
  const changed = fixture();
  changed.setFrames(socket => {
    emit(socket, snapshot(0));
    emit(socket, { ...snapshot(1), pluginVersion: "other" });
  });
  await rejects(changed.client.watch(() => {}, new AbortController().signal), /plugin version changed/);
  const rejected = fixture();
  rejected.setFrames(socket => emit(socket, snapshot(0)));
  await rejects(rejected.client.watch(() => { throw "fixture"; }, new AbortController().signal), /snapshot rejected/);
  const protocol = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
    fetch: async () => new Response(JSON.stringify({ ticket: "a".repeat(43), protocol: "brain.v1" })),
    socket: () => {
      const socket = { protocol: "other", close() {}, onopen: null } as unknown as WebSocket;
      queueMicrotask(() => socket.onopen?.call(socket, new Event("open")));
      return socket;
    },
  });
  await rejects(protocol.watch(() => {}, new AbortController().signal), /invalid game socket protocol/);
});

test("game watch observes cancellation before and during admission", async () => {
  const controller = new AbortController();
  controller.abort();
  const f = fixture();
  await f.client.watch(() => {}, controller.signal);
  equal(f.calls.length, 0);
  const duringToken = new AbortController();
  const client = new GameClient("https://brain.example", "dev", "match-1", () => {
    duringToken.abort();
    return "session";
  }, { fetch: async () => { throw new Error("unexpected HTTP dispatch"); } });
  await client.watch(() => {}, duringToken.signal);
  const duringFetch = new AbortController();
  const waiting = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
    fetch: async () => { duringFetch.abort(); throw new Error("cancelled"); },
  });
  await waiting.watch(() => {}, duringFetch.signal);
});

test("game watch uses the default WebSocket transport over loopback and respects close policy after an error", async () => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, "WebSocket");
  const calls: { url: string; protocols: string[] }[] = [];
  let closed = 0;
  class FixtureSocket {
    protocol = "brain.v1";
    onopen: ((event: Event) => void) | null = null;
    onmessage: ((event: MessageEvent) => void) | null = null;
    onerror: ((event: Event) => void) | null = null;
    onclose: ((event: CloseEvent) => void) | null = null;
    constructor(url: string, protocols: string[]) {
      calls.push({ url, protocols });
      queueMicrotask(() => {
        this.onopen?.(new Event("open"));
        this.onerror?.(new Event("error"));
        this.onclose?.({ code: 1008 } as CloseEvent);
      });
    }
    close() { closed++; }
  }
  Object.defineProperty(globalThis, "WebSocket", { configurable: true, writable: true, value: FixtureSocket });
  try {
    const client = new GameClient("http://127.0.0.1:18082", "dev", "match-1", () => "session", {
      fetch: async () => Response.json({ ticket: "a".repeat(43), protocol: "brain.v1" }),
    });
    await rejects(client.watch(() => {}, new AbortController().signal), /closed: 1008/);
    deepEqual(calls, [{ url: "ws://127.0.0.1:18082/dev/ws", protocols: ["brain.v1", "ticket." + "a".repeat(43)] }]);
    equal(closed, 1);
  } finally {
    if (descriptor) Object.defineProperty(globalThis, "WebSocket", descriptor);
    else Reflect.deleteProperty(globalThis, "WebSocket");
  }
});

test("game watch releases resources if cancelled while receiving a ticket or creating a socket", async () => {
  const duringTicket = new AbortController();
  const client = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
    fetch: async () => {
      duringTicket.abort();
      return Response.json({ ticket: "a".repeat(43), protocol: "brain.v1" });
    },
    socket: () => { throw new Error("cancelled admission opened a socket"); },
  });
  await client.watch(() => { throw new Error("unexpected snapshot"); }, duringTicket.signal);
  const duringSocket = new AbortController();
  let closed = 0;
  const opening = new GameClient("https://brain.example", "dev", "match-1", () => "session", {
    fetch: async () => Response.json({ ticket: "a".repeat(43), protocol: "brain.v1" }),
    socket: () => {
      duringSocket.abort();
      return { close() { closed++; } } as unknown as WebSocket;
    },
  });
  await opening.watch(() => { throw new Error("unexpected snapshot"); }, duringSocket.signal);
  equal(closed, 1);
});

test("game watch settles only once on reentrant cancellation and stops during backoff", async () => {
  const reentrant = new AbortController();
  const f = fixture();
  f.setFrames(socket => emit(socket, snapshot(0)));
  await f.client.watch(() => {
    reentrant.abort();
    throw new Error("callback failure after cancellation");
  }, reentrant.signal);
  equal(f.sockets.length, 1);
  const backoff = new AbortController();
  const retrying = fixture();
  retrying.setFrames(socket => {
    close(socket, 1006);
    queueMicrotask(() => backoff.abort());
  });
  await retrying.client.watch(() => {}, backoff.signal);
  equal(retrying.calls.length, 1);
  equal(retrying.sockets.length, 1);
});
