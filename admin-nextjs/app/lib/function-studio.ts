export const functionMethods = ["GET", "POST", "PUT", "PATCH"] as const;
export type FunctionMethod = typeof functionMethods[number];
export type FunctionTemplate = "echo" | "health" | "transform" | "databaseRead" | "authenticated";

export const MAX_FUNCTION_SOURCE_BYTES = 256 * 1024;

export type FunctionTemplateDescriptor = {
  id: FunctionTemplate;
  label: string;
  description: string;
  defaultMethod: FunctionMethod;
  sampleInput: string;
};

export const functionTemplateCatalog: readonly FunctionTemplateDescriptor[] = [
  {
    id: "echo",
    label: "Echo JSON",
    description: "Returns the JSON input alongside project metadata.",
    defaultMethod: "POST",
    sampleInput: '{\n  "message": "hello"\n}',
  },
  {
    id: "health",
    label: "Health check",
    description: "Lightweight GET status endpoint.",
    defaultMethod: "GET",
    sampleInput: "{}",
  },
  {
    id: "transform",
    label: "Array transform",
    description: "Normalizes and transforms an array payload.",
    defaultMethod: "POST",
    sampleInput: '[\n  { "id": 1, "name": "alpha" }\n]',
  },
  {
    id: "databaseRead",
    label: "Database read",
    description: "Queries a published project table through context.plugins.call.",
    defaultMethod: "POST",
    sampleInput: '{\n  "table": "items",\n  "limit": 10\n}',
  },
  {
    id: "authenticated",
    label: "Authenticated caller",
    description: "Inspects context.auth caller identity and project context.",
    defaultMethod: "POST",
    sampleInput: '{\n  "action": "profile"\n}',
  },
];

export type StudioSnippet = {
  id: string;
  title: string;
  description: string;
  code: string;
};

export const studioSnippets: readonly StudioSnippet[] = [
  {
    id: "db-list",
    title: "Query database records",
    description: "Read rows from a published table (requires database.published.read:<table>).",
    code: "  const page = await context.plugins.call('database.records.list', {\n    table: 'items',\n    limit: 20,\n  });\n",
  },
  {
    id: "db-tx",
    title: "Staged database write transaction",
    description: "Stage an atomic database write intent committed after handler success.",
    code: "  const receipt = await context.plugins.call('database.records.transaction', {\n    idempotency_key: context.execution.invocationId,\n    operations: [\n      { kind: 'insert', table: 'items', fields: { name: 'example' } },\n    ],\n  });\n",
  },
  {
    id: "auth-guard",
    title: "Require authenticated caller",
    description: "Check verified caller identity injected by the Brain host.",
    code: "  if (!context.auth.caller?.authenticated) {\n    return { error: 'authentication_required' };\n  }\n",
  },
  {
    id: "pure-helper",
    title: "Invoke pure SDK helper",
    description: "Call a deterministic pure helper provided in the sandbox.",
    code: "  const normalized = context.helpers.call('trim', String(input?.name ?? ''));\n",
  },
];

export function functionTemplate(template: FunctionTemplate, method: FunctionMethod = "POST"): string {
  const handlers: Record<FunctionTemplate, string> = {
    echo: "  return { input };",
    health: "  return { status: 'ok' };",
    transform: "  return { items: Array.isArray(input) ? input : [] };",
    databaseRead:
      "  const table = typeof input?.table === 'string' ? input.table : 'items';\n" +
      "  const limit = typeof input?.limit === 'number' ? input.limit : 10;\n" +
      "  const records = await context.plugins.call('database.records.list', { table, limit });\n" +
      "  return { project: context.project.id, table, records };",
    authenticated:
      "  if (!context.auth.caller?.authenticated) {\n" +
      "    return { authenticated: false, project: context.project.id };\n" +
      "  }\n" +
      "  return { authenticated: true, caller: context.auth.caller.id, project: context.project.id, input };",
  };
  const signature = template === "databaseRead" || template === "authenticated" ? "handler(input, context)" : "handler(input)";
  return "export const config = { method: '" + method + "' };\n\nexport default async function " + signature + " {\n" + handlers[template] + "\n}\n";
}

export function functionNameError(name: string): string {
  return /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(name.trim()) ? "" : "Use 1–64 letters, digits, underscores or hyphens, starting with a letter.";
}

export function functionVersion(value: string): number | undefined {
  const version = Number(value);
  return Number.isSafeInteger(version) && version > 0 ? version : undefined;
}

export function functionPermissions(value: string): string[] {
  return [...new Set(value.split(",").map(permission => permission.trim()).filter(Boolean))];
}

export function functionInput(value: string): unknown {
  try { return JSON.parse(value) as unknown; }
  catch { throw new Error("Input must be valid JSON."); }
}

export function sourceByteLength(source: string): number {
  return new TextEncoder().encode(source).length;
}

export function extractFunctionMethod(source: string): FunctionMethod | null {
  const match = /export\s+const\s+config\s*=\s*\{[\s\S]*?\bmethod\s*:\s*["'](GET|POST|PUT|PATCH)["']/.exec(source);
  return match ? (match[1] as FunctionMethod) : null;
}

export type SourcePreflightCheck = {
  id: string;
  label: string;
  ok: boolean;
  detail: string;
};

export function preflightSourceChecks(source: string): SourcePreflightCheck[] {
  const bytes = sourceByteLength(source);
  const method = extractFunctionMethod(source);
  const hasExport = /(?:^|\n)\s*export\s+default\b/.test(source);
  const unsafeMatch = /\b(import|require|process|child_process|fs|net|fetch|Deno)\b/.exec(source);
  return [
    {
      id: "non-empty",
      label: "Source size",
      ok: source.trim().length > 0 && bytes <= MAX_FUNCTION_SOURCE_BYTES,
      detail: source.trim().length === 0 ? "Source is empty" : bytes > MAX_FUNCTION_SOURCE_BYTES ? `Exceeds ${MAX_FUNCTION_SOURCE_BYTES.toLocaleString()} bytes` : `${bytes.toLocaleString()} bytes`,
    },
    {
      id: "export-default",
      label: "Default export",
      ok: hasExport,
      detail: hasExport ? "export default found" : "Missing export default handler",
    },
    {
      id: "method-config",
      label: "HTTP method config",
      ok: method !== null,
      detail: method ? `method: '${method}'` : "Export config with GET, POST, PUT, or PATCH",
    },
    {
      id: "sandbox-safe",
      label: "Sandbox boundary",
      ok: unsafeMatch === null,
      detail: unsafeMatch ? `Disallowed token: ${unsafeMatch[1]}` : "No disallowed host/network tokens",
    },
  ];
}

export type SourceDiffLine = {
  kind: "same" | "add" | "remove";
  line: string;
  beforeLine?: number;
  afterLine?: number;
};

export function diffSourceLines(before: string, after: string): SourceDiffLine[] {
  if (before === after) {
    return before.split("\n").map((line, idx) => ({ kind: "same", line, beforeLine: idx + 1, afterLine: idx + 1 }));
  }
  const a = before.split("\n");
  const b = after.split("\n");
  // Bound DP table for very large files so Studio stays responsive.
  if (a.length * b.length > 250_000) {
    const out: SourceDiffLine[] = [];
    a.forEach((line, idx) => out.push({ kind: "remove", line, beforeLine: idx + 1 }));
    b.forEach((line, idx) => out.push({ kind: "add", line, afterLine: idx + 1 }));
    return out;
  }
  const m = a.length;
  const n = b.length;
  const dp: number[][] = Array.from({ length: m + 1 }, () => new Array<number>(n + 1).fill(0));
  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }
  const out: SourceDiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (a[i] === b[j]) {
      out.push({ kind: "same", line: a[i], beforeLine: i + 1, afterLine: j + 1 });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push({ kind: "remove", line: a[i], beforeLine: i + 1 });
      i++;
    } else {
      out.push({ kind: "add", line: b[j], afterLine: j + 1 });
      j++;
    }
  }
  while (i < m) {
    out.push({ kind: "remove", line: a[i], beforeLine: i + 1 });
    i++;
  }
  while (j < n) {
    out.push({ kind: "add", line: b[j], afterLine: j + 1 });
    j++;
  }
  return out;
}

export function curlCommandForFunction(route: string, method: string, sampleInput = "{}"): string {
  const normalizedMethod = (method || "POST").toUpperCase();
  if (normalizedMethod === "GET") {
    return `curl -fsS "${route}"`;
  }
  const escaped = sampleInput.replace(/'/g, "'\\''");
  return `curl -fsS -X ${normalizedMethod} "${route}" \\\n  -H 'Content-Type: application/json' \\\n  --data '${escaped}'`;
}

export function publishedDatabasePermissions(saved: readonly string[], pinned: string | undefined) {
  const valid = (value: string) => /^database\.published\.(read|insert|update|delete):[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(value) && !value.split(":")[1].startsWith("_brain_");
  const current = new Set(saved.filter(valid));
  const publication = new Set((pinned ?? "").split("\n").filter(valid));
  return [...new Set([...publication, ...current])].sort().map(permission => ({
    permission,
    status: !publication.has(permission) ? "republish" as const : current.has(permission) ? "pinned" as const : "revoked" as const,
  }));
}
