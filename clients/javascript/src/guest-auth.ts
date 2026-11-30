import { projectHTTPURL } from "./client.js";

export type GuestSession = { token: string; username: string; userId: string; guest: true };
type SavedGuest = GuestSession & { refreshToken: string; expiresAt: number; refreshExpiresAt: number };

/** Application-owned protected credential storage, scoped by API origin and immutable project ID. */
export interface GuestCredentialStorage {
  read(scope: string): Promise<string | null>;
  /** Atomically replace the complete credential record; never expose it to logs. */
  write(scope: string, credential: string): Promise<void>;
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
      if (validToken(saved)) {
        const identity = await this.post("resume", { token: saved });
        return this.parseIdentity(identity, saved);
      }
      const record = this.parseSaved(JSON.parse(saved));
      const now = Date.now();
      if (record.expiresAt > now + 30_000 || (record.expiresAt > now && record.refreshExpiresAt <= now)) {
        const identity = this.parseIdentity(await this.post("resume", { token: record.token }), record.token);
        if (identity.userId !== record.userId) throw new Error("guest identity changed");
        return identity;
      }
      if (record.refreshExpiresAt <= now) throw new Error("guest recovery expired");
      const value = await this.post("refresh", { refreshToken: record.refreshToken });
      if (value.refreshExpiresAt !== record.refreshExpiresAt || value.userId !== record.userId ||
          value.refreshToken !== undefined || value.token === record.token)
        throw new Error("invalid guest renewal");
      const renewed = this.parseSaved({ ...value, refreshToken: record.refreshToken });
      if (renewed.expiresAt <= now) throw new Error("expired guest renewal");
      await this.storage.write(this.scope, JSON.stringify(renewed));
      return this.parseIdentity(renewed, renewed.token);
    }
    const value = await this.post("guest", {});
    if (value.guest !== true || !validToken(value.token))
      throw new Error("invalid guest response");
    const session = this.parseIdentity(value, value.token);
    if (value.username !== session.username) throw new Error("invalid guest username");
    // Support access-only servers and legacy stored tokens without discarding a supplied recovery secret.
    if (value.refreshToken === undefined && value.expiresAt === undefined && value.refreshExpiresAt === undefined) {
      await this.storage.write(this.scope, session.token);
    } else {
      const record = this.parseSaved(value);
      if (record.expiresAt <= Date.now() || record.refreshExpiresAt <= record.expiresAt)
        throw new Error("invalid guest credential expiry");
      await this.storage.write(this.scope, JSON.stringify(record));
    }
    return session;
  }

  private parseSaved(raw: unknown): SavedGuest {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("invalid saved guest credential");
    const value = raw as Record<string, unknown>;
    if (!validToken(value.token) || !validToken(value.refreshToken) || value.token === value.refreshToken ||
        value.guest !== true || typeof value.expiresAt !== "number" || !Number.isSafeInteger(value.expiresAt) ||
        value.expiresAt <= 0 || typeof value.refreshExpiresAt !== "number" ||
        !Number.isSafeInteger(value.refreshExpiresAt) || value.refreshExpiresAt <= 0)
      throw new Error("invalid saved guest credential");
    const session = this.parseIdentity(value, value.token);
    if (value.username !== session.username) throw new Error("invalid guest username");
    return { ...session, refreshToken: value.refreshToken, expiresAt: value.expiresAt, refreshExpiresAt: value.refreshExpiresAt };
  }

  private parseIdentity(value: Record<string, unknown>, token: string): GuestSession {
    const prefix = this.projectId + ":";
    if (typeof value.userId !== "string" || !value.userId.startsWith(prefix))
      throw new Error("invalid guest project identity");
    const username = value.userId.slice(prefix.length);
    if (!/^guest-[a-f0-9]{16}$/.test(username)) throw new Error("invalid guest identity");
    return { token, username, userId: value.userId, guest: true };
  }

  private async post(action: "guest" | "resume" | "refresh", payload: object): Promise<Record<string, unknown>> {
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
