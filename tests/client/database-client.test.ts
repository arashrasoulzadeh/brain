import { JavaScriptClient } from "../../clients/javascript/src/client.js";
const calls: { operation: string; projectId: string; payload: unknown }[] = [];
const client = new JavaScriptClient("dev", async <Response>(operation: string, projectId: string, payload: unknown) => {
  calls.push({ operation, projectId, payload });
  return { table: "users", rows: [], next_cursor: "opaque" } as Response;
});
async function verify() {
  const users = client.database.table("users");
  const base = users.select("id", "score").where("active", "eq", true).orderBy("score", "desc").limit(25);
  await base.execute();
  await base.after("opaque").execute();
  await users.insert({ score: "12345678901234567890.123" }, "retry-1");
  const expected = { table: "users", columns: ["id", "score"], filters: [{ column: "active", operator: "eq", value: true }], order_by: [{ column: "score", direction: "desc" }], limit: 25 };
  if (JSON.stringify(calls[0]) !== JSON.stringify({ operation: "database.records.list", projectId: "dev", payload: expected })) throw new Error("query shape");
  if (JSON.stringify(calls[1].payload) !== JSON.stringify({ ...expected, after: "opaque" })) throw new Error("cursor shape");
  if (JSON.stringify(calls[2].payload) !== JSON.stringify({ table: "users", fields: { score: "12345678901234567890.123" }, idempotency_key: "retry-1" })) throw new Error("mutation precision");
  if (calls.some(call => call.projectId !== "dev")) throw new Error("project scope");
  let rejected = false;
  try { client.database.table("_brain_idempotency"); } catch { rejected = true; }
  if (!rejected) throw new Error("internal table admitted");
  calls.length = 0;
  const fields = { score: "12345678901234567890.123" };
  const id = "record";
  const version = "9007199254740993";
  const rows = [{ id, version, fields }];
  await users.get(id, ["id"]);
  await users.update(id, version, fields, "update");
  await users.upsert(id, version, fields, "upsert");
  await users.delete(id, version, "delete");
  await users.bulkInsert([{ fields }], "bulk-insert");
  await users.bulkUpdate(rows, "bulk-update");
  await users.bulkDelete([{ id, version }], "bulk-delete");
  await client.database.transaction([{ operation: "records.update", payload: { table: "users", id, version, fields } }], "transaction");
  const mutationCalls = [
    { operation: "get", payload: { table: "users", id, columns: ["id"] } },
    { operation: "update", payload: { table: "users", id, version, fields, idempotency_key: "update" } },
    { operation: "upsert", payload: { table: "users", id, version, fields, idempotency_key: "upsert" } },
    { operation: "delete", payload: { table: "users", id, version, idempotency_key: "delete" } },
    { operation: "bulk_insert", payload: { table: "users", rows: [{ fields }], idempotency_key: "bulk-insert" } },
    { operation: "bulk_update", payload: { table: "users", rows, idempotency_key: "bulk-update" } },
    { operation: "bulk_delete", payload: { table: "users", rows: [{ id, version }], idempotency_key: "bulk-delete" } },
    { operation: "transaction", payload: { operations: [{ operation: "records.update", payload: { table: "users", id, version, fields } }], idempotency_key: "transaction" } },
  ].map(({ operation, payload }) => ({ operation: `database.records.${operation}`, projectId: "dev", payload }));
  if (JSON.stringify(calls) !== JSON.stringify(mutationCalls)) throw new Error("operator mutation contract changed");
  for (const invalid of ["", "1users", "users/path", "a".repeat(64), "_brain_private"]) {
    for (const create of [() => client.database.table(invalid), () => client.database.publicTable(invalid), () => client.database.userTable(invalid)]) {
      let denied = false;
      try { create(); } catch { denied = true; }
      if (!denied) throw new Error("invalid table admitted");
    }
  }
  for (const create of [() => client.database.publicTable("users\n"), () => client.database.userTable("users\n")]) {
    let denied = false;
    try { create(); } catch { denied = true; }
    if (!denied) throw new Error("trailing newline admitted");
  }
  if (calls.length !== mutationCalls.length) throw new Error("invalid name reached transport");
}
void verify();
