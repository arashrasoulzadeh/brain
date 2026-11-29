import { createResourceRequest, createOperationRoutes, requiredString, requireProjectInput, validateProjectId, type PluginContext } from "../sdk-typescript/src/index.js";

export const matchmakingRequest = createResourceRequest<"matchmaking.queue" | "matchmaking.cancel" | "matchmaking.status" | "matchmaking.assign" | "matchmaking.player.queue" | "matchmaking.player.status" | "matchmaking.player.cancel">("matchmaking", "id");

type Ticket = { id: string; status: "queued" | "cancelled" | "assigned" };
export class MatchmakingRouteStore {
  private readonly tickets = new Map<string, Ticket>();
  execute(operation: "queue" | "cancel" | "status" | "assign", id: string): Ticket {
    const existing = this.tickets.get(id);
    if (operation === "queue") {
      const ticket = { id, status: "queued" as const };
      this.tickets.set(id, ticket);
      return ticket;
    }
    if (!existing) throw new Error("ticket not found");
    if (operation === "cancel") existing.status = "cancelled";
    if (operation === "assign") existing.status = "assigned";
    return existing;
  }
}
export const matchmakingRouteStore = new MatchmakingRouteStore();

type TicketOperation = "queue" | "cancel" | "status" | "assign";
type TicketInput = { id?: unknown; ticket?: unknown };

const routes = createOperationRoutes(["queue", "cancel", "status", "assign"], executeTicketRoute);
export const { queue, cancel, status, assign } = routes.handlers;
export const dispatchRoute = routes.dispatch;

function executeTicketRoute(operation: TicketOperation, input: unknown, context?: PluginContext): unknown {
  const value = (input ?? {}) as TicketInput;
  const id = requiredString(value.id, "ticket id is required");
  const result = operation !== "queue" && value.ticket && typeof value.ticket === "object"
    ? value.ticket : matchmakingRouteStore.execute(operation, id);
  const event = operation === "queue" ? "queued" : operation === "cancel" ? "cancelled" : operation === "assign" ? "assigned" : null;
  if (event) context?.plugins.observe.fire(event, { status: event });
  return result;
}

/** Player operations use only the host-planned ticket, never the fixture map. */
export function playerQueue(context: PluginContext, input: unknown) {
  return playerTicket(context, input, "queue");
}

export function playerStatus(context: PluginContext, input: unknown) {
  return playerTicket(context, input, "status");
}

export function playerCancel(context: PluginContext, input: unknown) {
  return playerTicket(context, input, "cancel");
}

function playerTicket(context: PluginContext, input: unknown, action: "queue" | "status" | "cancel") {
  const payload = requireProjectInput(context, input);
  const id = requiredString(payload.id, "ticket id is required");
  validateProjectId(id, "invalid ticket id");
  const operation = `matchmaking.player.${action}`;
  const caller = context.auth?.caller;
  if (id.length > 128 || payload.id !== id || context.execution.operation !== operation ||
      !caller || caller.kind !== "user" || !caller.authenticated ||
      !caller.id.startsWith(context.project.id + ":") || !context.auth?.can(operation, id))
    throw new Error("player authorization required");
  const ticket = payload.ticket as { id?: unknown; playerId?: unknown; scope?: unknown; status?: unknown; expiresAt?: unknown } | undefined;
  if (!ticket || ticket.id !== id || ticket.playerId !== caller.id ||
      typeof ticket.scope !== "string" || ticket.scope.length > 128 ||
      typeof ticket.expiresAt !== "number" || !Number.isSafeInteger(ticket.expiresAt) || ticket.expiresAt <= 0 ||
      (ticket.status !== "queued" && ticket.status !== "assigned" && ticket.status !== "cancelled" && ticket.status !== "expired") ||
      (action === "queue" && ticket.status !== "queued") ||
      (action === "cancel" && ticket.status !== "cancelled"))
    throw new Error("host owned ticket required");
  validateProjectId(ticket.scope, "invalid ticket scope");
  if (action !== "status") {
    const event = action === "queue" ? "queued" : "cancelled";
    context.plugins.observe.fire(event, { status: event });
  }
  return { id, scope: ticket.scope, status: ticket.status, expiresAt: ticket.expiresAt };
}
