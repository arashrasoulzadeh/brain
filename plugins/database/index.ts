import {
  requireProjectInput,
  requireOperator,
  validateIdentifier,
  type PluginContext,
} from "../sdk-typescript/src/index.js";

type Approval = Readonly<{ approved: true; operation: string; table: string }>;

// The worker authorizes and validates a structured intent. The trusted host
// revalidates the original payload, resolves catalog metadata, executes SQL
// under the project runtime role, and replaces this approval with the result.
export function prepare(context: PluginContext, input: unknown): Approval {
  return prepareIntent(context, input, "operator");
}

export function preparePublishedRead(context: PluginContext, input: unknown): Approval {
  return prepareIntent(context, input, "publishedRead");
}

export function preparePublishedWrite(context: PluginContext, input: unknown): Approval {
  return prepareIntent(context, input, "ownerWrite");
}

function prepareIntent(context: PluginContext, input: unknown, mode: "operator" | "publishedRead" | "ownerWrite"): Approval {
  const payload = requireProjectInput(context, input);
  const permissions = context.auth?.permissions;
  if (!permissions || permissions.length !== 1 || context.plugin.id !== "database") {
    throw new Error("database permission required");
  }
  const permission = permissions[0];
  if (permission.operation !== context.execution.operation) {
    throw new Error("database operation mismatch");
  }
  const table = payload.table === undefined ? "" : payload.table;
  if (typeof table !== "string" || table.length > 63 || (table && table.startsWith("_brain_"))) {
    throw new Error("invalid table");
  }
  if (table) validateIdentifier(table);
  if (permission.resource !== table) throw new Error("database resource mismatch");
  if (mode !== "operator") {
    const auth = context.auth;
    const authenticated = auth?.caller.kind === "user" && auth.caller.authenticated;
    const anonymousRead = mode === "publishedRead" && auth?.caller.kind === "public";
    if (!table || !auth || auth.actor.kind !== auth.caller.kind || auth.actor.id !== auth.caller.id ||
        (!authenticated && !anonymousRead) ||
        !auth.can(permission.capability, table)) {
      throw new Error("published database authorization required");
    }
  } else {
    requireOperator(context, permission.capability, table);
  }
  if (payload.limit !== undefined &&
      (typeof payload.limit !== "number" || !Number.isSafeInteger(payload.limit) || payload.limit < 1 || payload.limit > 100)) {
    throw new Error("invalid database page size");
  }
  if (payload.fields !== undefined && (!payload.fields || typeof payload.fields !== "object" || Array.isArray(payload.fields))) {
    throw new Error("invalid record fields");
  }
  if (payload.filters !== undefined && (!Array.isArray(payload.filters) || payload.filters.length > 32)) {
    throw new Error("invalid filters");
  }
  if (payload.columns !== undefined && (!Array.isArray(payload.columns) || payload.columns.length > 128 ||
      payload.columns.some(column => typeof column !== "string" || column.length > 63 || !validateIdentifier(column)))) {
    throw new Error("invalid projection");
  }
  if (payload.include !== undefined) {
    validateIncludeList(payload.include);
  }
  if (payload.order_by !== undefined &&
      (!Array.isArray(payload.order_by) || payload.order_by.length < 1 ||
       payload.order_by.length > 4 || payload.descending === true)) {
    throw new Error("invalid database ordering");
  }
  if (permission.operation === "database.records.aggregate") {
    if (!Array.isArray(payload.metrics) || payload.metrics.length < 1 || payload.metrics.length > 8) {
      throw new Error("invalid database metrics");
    }
    if (payload.max_rows !== undefined &&
        (typeof payload.max_rows !== "number" || !Number.isSafeInteger(payload.max_rows) ||
         payload.max_rows < 1 || payload.max_rows > 1000000)) {
      throw new Error("invalid database aggregate limit");
    }
  }
  if (permission.operation === "database.records.bulk_insert" ||
      permission.operation === "database.records.bulk_update" ||
      permission.operation === "database.records.bulk_delete") {
    if (!Array.isArray(payload.rows) || payload.rows.length < 1 || payload.rows.length > 100) {
      throw new Error("invalid database bulk size");
    }
  }
  if (permission.operation === "database.records.transaction" &&
      (!Array.isArray(payload.operations) || payload.operations.length < 1 || payload.operations.length > 16)) {
    throw new Error("invalid database transaction size");
  }
  return { approved: true, operation: permission.operation, table };
}

function validateIncludeList(value: unknown): void {
  if (!Array.isArray(value) || value.length < 1 || value.length > 4) {
    throw new Error("invalid relationship include");
  }
  for (const item of value) {
    if (!item || typeof item !== "object" || Array.isArray(item)) {
      throw new Error("invalid relationship include");
    }
    const entry = item as Record<string, unknown>;
    if (typeof entry.name !== "string" || entry.name.length > 63 || entry.name.startsWith("_brain_") || !validateIdentifier(entry.name)) {
      throw new Error("invalid relationship include");
    }
    if (entry.limit !== undefined && (typeof entry.limit !== "number" || !Number.isSafeInteger(entry.limit) || entry.limit < 1 || entry.limit > 25)) {
      throw new Error("invalid relationship include");
    }
    if (entry.columns !== undefined && (!Array.isArray(entry.columns) || entry.columns.length > 64 ||
        entry.columns.some(column => typeof column !== "string" || column.length > 63 || !validateIdentifier(column)))) {
      throw new Error("invalid relationship include");
    }
  }
}
