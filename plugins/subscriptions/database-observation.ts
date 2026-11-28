import { requireProjectInput, validateIdentifier, type Observation, type PluginContext } from "../sdk-typescript/src/index.js";

type TableInvalidation = Readonly<{ table: string }>;

// The host observation queue owns durable retention; no worker-memory stream
// or client session is created by this control-plane consumer.
export function observeDatabaseTableChanged(context: PluginContext, input: unknown): Readonly<{ recorded: true }> {
  requireProjectInput(context, input);
  const event = input as Observation<TableInvalidation>;
  const table = event.payload?.table;
  const auth = context.auth;
  if (event.pluginId !== "database" || event.projectId !== context.project.id || event.event !== "tableChanged" ||
      typeof event.id !== "string" || !/^[0-9a-f]{64}$/.test(event.id) || typeof event.version !== "string" || typeof table !== "string" || table.length > 63 ||
      table.startsWith("_brain_") || Object.keys(event.payload).length !== 1 ||
      context.execution.operation !== "@observe/database/tableChanged" ||
      !auth || auth.actor.kind !== "host" || auth.caller.kind !== "plugin" ||
      auth.caller.id !== "database@" + event.version ||
      !auth.can("observe.database.tableChanged", "database.tableChanged:" + table)) {
    throw new Error("database observation denied");
  }
  validateIdentifier(table);
  return { recorded: true };
}
