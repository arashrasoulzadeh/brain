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
  requireOperator(context, permission.capability, table);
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
  if (payload.order_by !== undefined &&
      (!Array.isArray(payload.order_by) || payload.order_by.length < 1 ||
       payload.order_by.length > 4 || payload.descending === true)) {
    throw new Error("invalid database ordering");
  }
  return { approved: true, operation: permission.operation, table };
}
