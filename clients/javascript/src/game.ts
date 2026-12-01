import { projectHTTPURL } from "./client.js";

export type GameSnapshot = {
  projectId: string;
  roomId: string;
  pluginVersion: string;
  players: readonly [string, string];
  revision: number;
  game: {
    board: readonly ("X" | "O" | null)[];
    turn: string;
    status: "active" | "finished";
    winnerId: string | null;
    draw: boolean;
  };
  history: { fromRevision: number; moves: readonly { revision: number; playerId: string; cell: number }[] };
};

export type GameSession = () => string | Promise<string>;
export type GameClientOptions = {
  fetch?: typeof fetch;
  socket?: (url: string, protocols: string[]) => WebSocket;
  retryBaseMs?: number;
};

class GameHTTPError extends Error {
  constructor(readonly status: number) {
    super("game request failed: HTTP " + status);
  }
}

/** Browser transport for the declared matched-room routes. No operator credentials. */
export class GameClient {
  private readonly request: typeof fetch;
  private readonly socket: (url: string, protocols: string[]) => WebSocket;
  private readonly retryBaseMs: number;
  private readonly route: string;
  private readonly ticketURL: string;

  constructor(
    private readonly origin: string,
    private readonly projectId: string,
    private readonly roomId: string,
    private readonly session: GameSession,
    options: GameClientOptions = {},
  ) {
    if (!/^[A-Za-z0-9][A-Za-z0-9_-]*$/.test(roomId) || roomId.length > 128)
      throw new Error("invalid game room");
    this.route = "/games/tic-tac-toe/" + roomId;
    this.ticketURL = projectHTTPURL(origin, projectId, "/ws");
    const base = new URL(this.ticketURL);
    if (base.protocol !== "https:" && !["localhost", "127.0.0.1", "[::1]"].includes(base.hostname))
      throw new Error("game credentials require HTTPS or loopback HTTP");
    this.request = options.fetch ?? globalThis.fetch.bind(globalThis);
    this.socket = options.socket ?? ((url, protocols) => new WebSocket(url, protocols));
    this.retryBaseMs = options.retryBaseMs ?? 250;
    if (!Number.isInteger(this.retryBaseMs) || this.retryBaseMs < 1 || this.retryBaseMs > 1000)
      throw new Error("invalid game retry delay");
  }

  start(signal?: AbortSignal): Promise<GameSnapshot> {
    return this.invoke("start", {}, signal);
  }

  snapshot(signal?: AbortSignal): Promise<GameSnapshot> {
    return this.invoke("snapshot", {}, signal);
  }

  move(cell: number, expectedRevision: number, signal?: AbortSignal): Promise<GameSnapshot> {
    if (!Number.isInteger(cell) || cell < 0 || cell > 8 || !Number.isSafeInteger(expectedRevision) || expectedRevision < 0 || expectedRevision > 9)
      throw new Error("invalid game move");
    // Never automatically replay a mutation with an unknown outcome.
    return this.invoke("move", { cell, expectedRevision }, signal);
  }

  /** Run until cancelled, denied or the bounded reconnect budget is exhausted. */
  async watch(onSnapshot: (snapshot: GameSnapshot) => void, signal: AbortSignal): Promise<void> {
    let latest = -1;
    let version: string | undefined;
    let failures = 0;
    while (!signal.aborted) {
      const token = await this.sessionToken();
      if (signal.aborted) return;
      let ticket: string;
      try {
        const response = await this.post(this.ticketURL, { path: this.route + "/watch" }, token, signal);
        const value = response as { ticket?: unknown; protocol?: unknown };
        if (!value || typeof value.ticket !== "string" || !/^[A-Za-z0-9_-]{43}$/.test(value.ticket) || value.protocol !== "brain.v1")
          throw new Error("invalid game socket ticket");
        ticket = value.ticket;
      } catch (error) {
        if (signal.aborted) return;
        if (!(error instanceof TypeError) && !(error instanceof GameHTTPError && (error.status === 429 || (error.status >= 500 && error.status <= 599)))) throw error;
        if (++failures > 5) throw new Error("game watch reconnect exhausted");
        await delay(this.retryBaseMs * 2 ** (failures - 1), signal);
        continue;
      }
      const url = new URL(this.ticketURL);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      const progress = await this.receive(url.toString(), ticket, signal, (value) => {
        if (version !== undefined && value.pluginVersion !== version) throw new Error("game plugin version changed");
        version = value.pluginVersion;
        if (value.revision < latest) throw new Error("game snapshot revision regressed");
        if (value.revision > latest) {
          latest = value.revision;
          onSnapshot(value);
        }
      });
      if (signal.aborted) return;
      failures = progress ? 0 : failures + 1;
      if (failures > 5) throw new Error("game watch reconnect exhausted");
      await delay(this.retryBaseMs * 2 ** Math.max(0, failures - 1), signal);
    }
  }

  private async sessionToken(): Promise<string> {
    const token = await this.session();
    if (typeof token !== "string" || !token || token.length > 1024 || /\s/.test(token))
      throw new Error("game user session required");
    return token;
  }

  private async post(url: string, body: object, token: string, signal?: AbortSignal): Promise<unknown> {
    const response = await this.request(url, {
      method: "POST",
      headers: { Authorization: "Bearer " + token, "Content-Type": "application/json" },
      body: JSON.stringify(body),
      redirect: "error",
      credentials: "omit",
      cache: "no-store",
      signal,
    });
    if (!response.ok) throw new GameHTTPError(response.status);
    return response.json();
  }

  private async invoke(action: "start" | "move" | "snapshot", body: object, signal?: AbortSignal): Promise<GameSnapshot> {
    const token = await this.sessionToken();
    const url = projectHTTPURL(this.origin, this.projectId, this.route + "/" + action);
    return this.parseSnapshot(await this.post(url, body, token, signal));
  }

  private parseSnapshot(raw: unknown): GameSnapshot {
    const view = raw as Partial<GameSnapshot> | null;
    if (!view || view.projectId !== this.projectId || view.roomId !== this.roomId ||
        typeof view.pluginVersion !== "string" || !view.pluginVersion ||
        !Array.isArray(view.players) || view.players.length !== 2 || view.players[0] === view.players[1] ||
        view.players.some(player => typeof player !== "string" || !player.startsWith(this.projectId + ":")) ||
        typeof view.revision !== "number" || !Number.isSafeInteger(view.revision) || view.revision < 0 || view.revision > 9 ||
        !view.game || !Array.isArray(view.game.board) || view.game.board.length !== 9 ||
        view.game.board.some(cell => cell !== null && cell !== "X" && cell !== "O") ||
        !view.players.includes(view.game.turn) || !["active", "finished"].includes(view.game.status) ||
        typeof view.game.draw !== "boolean" || (view.game.winnerId !== null && !view.players.includes(view.game.winnerId)) ||
        !view.history || !Number.isInteger(view.history.fromRevision) || view.history.fromRevision < 0 ||
        view.history.fromRevision > view.revision || !Array.isArray(view.history.moves) ||
        view.history.moves.length !== view.revision - view.history.fromRevision ||
        view.history.moves.some((move, index) => !move || move.revision !== view.history!.fromRevision + index ||
          !view.players!.includes(move.playerId) || !Number.isInteger(move.cell) || move.cell < 0 || move.cell > 8))
      throw new Error("invalid game snapshot");
    return view as GameSnapshot;
  }

  private receive(url: string, ticket: string, signal: AbortSignal, accept: (snapshot: GameSnapshot) => void): Promise<boolean> {
    if (signal.aborted) return Promise.resolve(false);
    return new Promise((resolve, reject) => {
      const socket = this.socket(url, ["brain.v1", "ticket." + ticket]);
      let received = false;
      let settled = false;
      const finish = (error?: Error) => {
        if (settled) return;
        settled = true;
        clearTimeout(timeout);
        signal.removeEventListener("abort", abort);
        socket.onopen = socket.onmessage = socket.onclose = socket.onerror = null;
        socket.close();
        if (error) reject(error);
        else resolve(received);
      };
      const abort = () => finish();
      const timeout = setTimeout(() => finish(), 15000);
      signal.addEventListener("abort", abort, { once: true });
      socket.onopen = () => {
        if (socket.protocol !== "brain.v1") finish(new Error("invalid game socket protocol"));
      };
      socket.onmessage = event => {
        try {
          if (typeof event.data !== "string" || new TextEncoder().encode(event.data).byteLength > 65536) throw new Error("invalid game socket frame");
          accept(this.parseSnapshot(JSON.parse(event.data)));
          received = true;
          clearTimeout(timeout);
        } catch (error) {
          finish(error instanceof Error ? error : new Error("game snapshot rejected"));
        }
      };
      // Browsers report a connection error followed by close; use the close
      // code rather than retrying a server policy denial as a network error.
      socket.onerror = () => {};
      socket.onclose = event => {
        if ([1000, 1001, 1006, 1011, 1012, 1013].includes(event.code)) finish();
        else finish(new Error("game watch closed: " + event.code));
      };
      if (signal.aborted) finish();
    });
  }
}

// Both watch call sites check cancellation immediately before entering this
// synchronous setup; no user callback or await intervenes.
function delay(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise(resolve => {
    const finish = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal.addEventListener("abort", finish, { once: true });
  });
}
