import { randomBytes, createHash, timingSafeEqual } from "node:crypto";
import { validateProjectId } from "../sdk-typescript/src/index.js";

export type AuthorizationCode = {
  projectId: string;
  clientId: string;
  redirectUri: string;
  userId: string;
  expiresAt: number;
  used: boolean;
};

export class AuthorizationCodeIssuer {
  constructor(private readonly codes: Map<string, AuthorizationCode>) {}
  issue(
    projectId: string,
    clientId: string,
    redirectUri: string,
    userId: string,
    now: number,
    ttlSeconds: number,
  ): string {
    validateProjectId(projectId);
    if (!clientId || !redirectUri || !userId || ttlSeconds <= 0)
      throw new Error("invalid authorization code");
    const code = randomBytes(24).toString("base64url");
    this.codes.set(code, {
      projectId,
      clientId,
      redirectUri,
      userId,
      expiresAt: now + ttlSeconds * 1000,
      used: false,
    });
    return code;
  }
}

export class AuthorizationCodeConsumer {
  constructor(private readonly codes: Map<string, AuthorizationCode>) {}
  consume(
    code: string,
    projectId: string,
    clientId: string,
    redirectUri: string,
    now: number,
  ): { userId: string } {
    const record = this.codes.get(code);
    if (
      !record ||
      record.used ||
      record.expiresAt <= now ||
      record.projectId !== projectId ||
      record.clientId !== clientId ||
      record.redirectUri !== redirectUri
    )
      throw new Error("authorization code unavailable");
    record.used = true;
    return { userId: record.userId };
  }
}

export function createPKCEChallenge(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}

export function verifyPKCE(verifier: string, challenge: string, method: string): boolean {
  if (method !== "S256") return false;
  const expected = Buffer.from(createPKCEChallenge(verifier));
  const received = Buffer.from(challenge);
  return expected.length === received.length && timingSafeEqual(expected, received);
}

export type OIDCConfig = {
  issuer: string;
  audience: string;
  clientId: string;
  redirectUri: string;
};
export type OIDCTokenClaims = {
  issuer: string;
  audience: string;
  expiresAt: number;
  nonce: string;
  signature: string;
};

export class OIDCConfigReader {
  constructor(private readonly configs: ReadonlyMap<string, OIDCConfig>) {}
  get(projectId: string): OIDCConfig {
    const config = this.configs.get(projectId);
    if (!config) throw new Error("OIDC configuration not found");
    return { ...config };
  }
}

export class OIDCConfigWriter {
  constructor(private readonly configs: Map<string, OIDCConfig>) {}
  set(projectId: string, config: OIDCConfig): void {
    validateProjectId(projectId);
    if (
      !config.audience ||
      !config.clientId ||
      !/^https:\/\//.test(config.issuer) ||
      !/^https:\/\//.test(config.redirectUri)
    )
      throw new Error("invalid OIDC configuration");
    this.configs.set(projectId, { ...config });
  }
}

function isLocalOrTestHost(rawUrl: string): boolean {
  try {
    const host = new URL(rawUrl).hostname.toLowerCase();
    return (
      host === "localhost" ||
      host === "127.0.0.1" ||
      host === "::1" ||
      host === "[::1]" ||
      host.endsWith(".local") ||
      host.endsWith(".test") ||
      host.endsWith(".example")
    );
  } catch {
    return true;
  }
}

export function validateProductionOIDCConfig(environment: string, config: OIDCConfig): void {
  const env = environment.trim().toLowerCase();
  if (
    !config.audience.trim() ||
    !config.clientId.trim() ||
    !/^https:\/\//.test(config.issuer) ||
    !/^https:\/\//.test(config.redirectUri)
  ) {
    throw new Error("invalid OIDC configuration");
  }
  if (
    (env === "production" || env === "prod") &&
    (isLocalOrTestHost(config.issuer) || isLocalOrTestHost(config.redirectUri))
  ) {
    throw new Error("local or test OIDC endpoints forbidden in production");
  }
}

export type OIDCState = { projectId: string; clientId: string; redirectUri: string };
export class OIDCStateIssuer {
  constructor(private readonly states: Map<string, OIDCState>) {}
  issue(projectId: string, clientId: string, redirectUri: string): string {
    validateProjectId(projectId);
    const state = randomBytes(24).toString("base64url");
    this.states.set(state, { projectId, clientId, redirectUri });
    return state;
  }
}

export class OIDCStateConsumer {
  constructor(private readonly states: Map<string, OIDCState>) {}
  consume(state: string, projectId: string, clientId: string, redirectUri: string): void {
    validateProjectId(projectId);
    const record = this.states.get(state);
    if (
      !record ||
      record.projectId !== projectId ||
      record.clientId !== clientId ||
      record.redirectUri !== redirectUri
    )
      throw new Error("callback state mismatch");
    this.states.delete(state);
  }
}

export function validateOIDCToken(
  claims: OIDCTokenClaims,
  config: OIDCConfig,
  expectedNonce: string,
  now: number,
  verifySignature: (signature: string) => boolean,
): void {
  if (
    claims.issuer !== config.issuer ||
    claims.audience !== config.audience ||
    claims.expiresAt <= now ||
    claims.nonce !== expectedNonce ||
    !verifySignature(claims.signature)
  )
    throw new Error("invalid OIDC token");
}
