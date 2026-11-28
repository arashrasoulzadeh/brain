import type { ClientTransport } from "./client.js";

// bigint, decimal, UUID, date and timestamp values use the server's string wire format.
export type DatabaseValue = null | boolean | number | string | readonly DatabaseValue[] | { readonly [key: string]: DatabaseValue };
export type DatabaseFields = Readonly<Record<string, DatabaseValue>>;
export type DatabaseRecord = Readonly<Record<string, DatabaseValue>>;
export type DatabaseFilter =
  | Readonly<{ column: string; operator: "eq" | "ne" | "lt" | "lte" | "gt" | "gte" | "contains" | "starts_with" | "ends_with"; value: DatabaseValue }>
  | Readonly<{ column: string; operator: "in" | "not_in" | "between"; value: readonly DatabaseValue[] }>
  | Readonly<{ column: string; operator: "is_null" | "is_not_null"; value?: null }>
  | Readonly<{ and: readonly DatabaseFilter[] }>
  | Readonly<{ or: readonly DatabaseFilter[] }>;
export type DatabaseSort = Readonly<{ column: string; direction: "asc" | "desc" }>;
export type DatabasePage = { table: string; rows: DatabaseRecord[]; next_cursor?: string };
export type DatabaseWatchOpen = Readonly<{ table: string; ticket: string; revision: string; expires_at: number }>;
export type DatabaseWatchPoll = Readonly<{ table: string; revision: string; changed: boolean; expires_at: number }>;
export type DatabaseWatchClose = Readonly<{ table: string; closed: true }>;
export type DatabaseMutation = { table: string; record: DatabaseRecord };
export type DatabaseTransactionOperation = Readonly<{
  operation: "records.get" | "records.list" | "records.insert" | "records.update" | "records.delete" | "records.upsert" | "records.bulk_insert" | "records.bulk_update" | "records.bulk_delete";
  payload: Readonly<Record<string, unknown>>;
}>;

type QueryOptions = Readonly<{ columns?: readonly string[]; filters?: readonly DatabaseFilter[]; order_by?: readonly DatabaseSort[]; limit?: number; after?: string }>;

export class DatabaseQuery {
  constructor(private readonly invoke: ClientTransport, private readonly project: string, private readonly name: string, private readonly options: QueryOptions = {}, private readonly listOperation = "database.records.list") {}

  select(...columns: string[]): DatabaseQuery { return this.with({ columns }); }
  where(column: string, operator: "eq" | "ne" | "lt" | "lte" | "gt" | "gte" | "contains" | "starts_with" | "ends_with", value: DatabaseValue): DatabaseQuery {
    return this.filter({ column, operator, value });
  }
  filter(predicate: DatabaseFilter): DatabaseQuery { return this.with({ filters: [...(this.options.filters ?? []), predicate] }); }
  orderBy(column: string, direction: "asc" | "desc" = "asc"): DatabaseQuery { return this.with({ order_by: [...(this.options.order_by ?? []), { column, direction }] }); }
  limit(limit: number): DatabaseQuery { return this.with({ limit }); }
  after(after: string): DatabaseQuery { return this.with({ after }); }
  execute(): Promise<DatabasePage> { return this.invoke(this.listOperation, this.project, { table: this.name, ...this.options }); }
  private with(patch: QueryOptions): DatabaseQuery { return new DatabaseQuery(this.invoke, this.project, this.name, { ...this.options, ...patch }, this.listOperation); }
}

export class DatabaseTable extends DatabaseQuery {
  constructor(private readonly transport: ClientTransport, private readonly projectId: string, private readonly tableName: string) {
    super(transport, projectId, tableName);
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(tableName) || tableName.startsWith("_brain_")) throw new Error("invalid database table");
  }
  get(id: string, columns?: readonly string[]): Promise<DatabaseMutation> { return this.send("get", { id, columns }); }
  insert(fields: DatabaseFields, idempotency_key: string): Promise<DatabaseMutation> { return this.send("insert", { fields, idempotency_key }); }
  update(id: string, version: string, fields: DatabaseFields, idempotency_key: string): Promise<DatabaseMutation> { return this.send("update", { id, version, fields, idempotency_key }); }
  upsert(id: string, version: string, fields: DatabaseFields, idempotency_key: string): Promise<DatabaseMutation> { return this.send("upsert", { id, version, fields, idempotency_key }); }
  delete(id: string, version: string, idempotency_key: string): Promise<DatabaseMutation> { return this.send("delete", { id, version, idempotency_key }); }
  bulkInsert(rows: readonly { fields: DatabaseFields }[], idempotency_key: string): Promise<DatabasePage> { return this.send("bulk_insert", { rows, idempotency_key }); }
  bulkUpdate(rows: readonly { id: string; version: string; fields: DatabaseFields }[], idempotency_key: string): Promise<DatabasePage> { return this.send("bulk_update", { rows, idempotency_key }); }
  bulkDelete(rows: readonly { id: string; version: string }[], idempotency_key: string): Promise<DatabasePage> { return this.send("bulk_delete", { rows, idempotency_key }); }
  private send<Response>(operation: string, payload: object): Promise<Response> { return this.transport(`database.records.${operation}`, this.projectId, { table: this.tableName, ...payload }); }
}

// Published routes are explicit and never fall back to operator operations.
export class PublishedDatabaseTable extends DatabaseQuery {
  constructor(private readonly request: ClientTransport, private readonly scope: string, private readonly table: string, private readonly audience: "public" | "user") {
    super(request, scope, table, {}, `database.published.${audience}.list`);
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(table) || /[^A-Za-z0-9_]/.test(table) || table.startsWith("_brain_")) throw new Error("invalid database table");
  }
  get(id: string, columns?: readonly string[]): Promise<DatabaseMutation> {
    return this.request(`database.published.${this.audience}.get`, this.scope, { table: this.table, id, columns });
  }
}

export class UserDatabaseTable extends PublishedDatabaseTable {
  constructor(private readonly userRequest: ClientTransport, private readonly userProject: string, private readonly userTable: string) {
    super(userRequest, userProject, userTable, "user");
  }
  insert(fields: DatabaseFields, idempotency_key: string): Promise<DatabaseMutation> { return this.write("insert", { fields, idempotency_key }); }
  update(id: string, version: string, fields: DatabaseFields, idempotency_key: string): Promise<DatabaseMutation> { return this.write("update", { id, version, fields, idempotency_key }); }
  delete(id: string, version: string, idempotency_key: string): Promise<DatabaseMutation> { return this.write("delete", { id, version, idempotency_key }); }
  // Open before fetching the initial snapshot. Poll with the last revision
  // whose refresh completed; the caller explicitly acknowledges it.
  openWatch(): Promise<DatabaseWatchOpen> { return this.watch("open", {}); }
  pollWatch(ticket: string, after: string): Promise<DatabaseWatchPoll> { return this.watch("poll", { ticket, after }); }
  closeWatch(ticket: string): Promise<DatabaseWatchClose> { return this.watch("close", { ticket }); }
  private watch<Response>(operation: "open" | "poll" | "close", payload: object): Promise<Response> {
    return this.userRequest(`database.published.user.watch.${operation}`, this.userProject, { table: this.userTable, ...payload });
  }
  private write(operation: "insert" | "update" | "delete", payload: object): Promise<DatabaseMutation> {
    return this.userRequest(`database.published.user.${operation}`, this.userProject, { table: this.userTable, ...payload });
  }
}

// The injected transport must use the credential appropriate to each operation.
// Never put operator credentials in an application client.
export class DatabaseClient {
  constructor(private readonly projectId: string, private readonly transport: ClientTransport) {}
  table(name: string): DatabaseTable { return new DatabaseTable(this.transport, this.projectId, name); }
  publicTable(name: string): PublishedDatabaseTable { return new PublishedDatabaseTable(this.transport, this.projectId, name, "public"); }
  userTable(name: string): UserDatabaseTable { return new UserDatabaseTable(this.transport, this.projectId, name); }
  transaction(operations: readonly DatabaseTransactionOperation[], idempotency_key: string): Promise<{ results: (DatabasePage | DatabaseMutation)[] }> {
    return this.transport("database.records.transaction", this.projectId, { operations, idempotency_key });
  }
}
