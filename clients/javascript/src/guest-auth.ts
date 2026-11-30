import { projectHTTPURL } from "./client.js";

export type GuestSession = { token: string; username: string; userId: string; guest: true };

/** Application-owned protected credential storage, scoped by API origin and immutable project ID. */
export interface GuestCredentialStorage {
  read(scope: string): Promise<string | null>;
  write(scope: string, token: string): Promise<void>;
}

export class GuestAuthClient {
  private readonly scope: string;
  private pending?: Promise<GuestSession>;

  constructor(
    origin: string,
    private readonly projectId: string,
    private readonly storage: GuestCredentialStorage,
    private readonly request: typeof fetch = globalThis.fetch.bind(globalThis),
  ) {
    this.scope = projectHTTPURL(origin, projectId, "/auth");
    const url = new URL(this.scope);
    if (url.protocol !== "https:" && !["localhost", "127.0.0.1", "[::1]"].includes(url.hostname))
      throw new Error("guest credentials require HTTPS or loopback HTTP");
  }

  /** Coalesce concurrent calls on this instance; never replace a saved token on failure. */
  restoreOrCreate(): Promise<GuestSession> {
    if (!this.pending) {
      this.pending = this.load().finally(() => { this.pending = undefined; });
    }
    return this.pending;
  }

  private async load(): Promise<GuestSession> {
    const saved = await this.storage.read(this.scope);
    if (saved !== null) {
      if (!validToken(saved)) throw new Error("invalid saved guest credential");
      const identity = await this.post("resume", { token: saved });
      return this.parseIdentity(identity, saved);
    }
    const value = await this.post("guest", {});
    if (value.guest !== true || !validToken(value.token))
      throw new Error("invalid guest response");
    const session = this.parseIdentity(value, value.token);
    if (value.username !== session.username) throw new Error("invalid guest username");
    await this.storage.write(this.scope, session.token);
    return session;
  }

  private parseIdentity(value: Record<string, unknown>, token: string): GuestSession {
    const prefix = this.projectId + ":";
    if (typeof value.userId !== "string" || !value.userId.startsWith(prefix))
      throw new Error("invalid guest project identity");
    const username = value.userId.slice(prefix.length);
    if (!/^guest-[a-f0-9]{16}$/.test(username)) throw new Error("invalid guest identity");
    return { token, username, userId: value.userId, guest: true };
  }

  private async post(action: "guest" | "resume", payload: object): Promise<Record<string, unknown>> {
    const response = await this.request(this.scope + "/" + action, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
      redirect: "error",
      credentials: "omit",
      cache: "no-store",
    });
    if (!response.ok) throw new Error("guest authentication failed: HTTP " + response.status);
    const value: unknown = await response.json();
    if (!value || typeof value !== "object" || Array.isArray(value))
      throw new Error("invalid guest response");
    return value as Record<string, unknown>;
  }
}

function validToken(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}
