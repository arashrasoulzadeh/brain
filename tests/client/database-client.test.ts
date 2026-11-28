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
}
void verify();
