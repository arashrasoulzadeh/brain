import { adminHeaders } from "./admin-api";
import { AdminActionError } from "./admin-sdk";

export function projectRouterDispatchURL(project: string): string {
  if (!/^[a-zA-Z0-9][a-zA-Z0-9_-]*$/.test(project) || project === "_system") {
    throw new Error("invalid project router URL");
  }
  return `/${encodeURIComponent(project)}/router/dispatch`;
}

export async function dispatchProjectRouter<T = unknown>(
  token: string,
  project: string,
  operation: string,
  input: Record<string, unknown> = {},
  options: { confirmed?: boolean; signal?: AbortSignal; quiet?: boolean } = {},
): Promise<T> {
  const response = await fetch(projectRouterDispatchURL(project), {
    method: "POST",
    headers: adminHeaders(token, {
      "content-type": "application/json",
      ...(options.quiet ? { "x-brain-quiet": "1" } : {}),
    }),
    signal: options.signal,
    body: JSON.stringify({
      operation,
      input,
      confirmed: Boolean(options.confirmed),
    }),
  });
  if (!response.ok) {
    const raw = await response.text();
    let message = raw;
    try {
      const decoded = JSON.parse(raw) as { message?: string; error?: string };
      if (typeof decoded.message === "string" && decoded.message) message = decoded.message;
      else if (typeof decoded.error === "string" && decoded.error) message = decoded.error;
    } catch {
      // plain text fallback
    }
    throw new AdminActionError(response.status, message || response.statusText);
  }
  const text = await response.text();
  if (!text) return undefined as T;
  return JSON.parse(text) as T;
}
