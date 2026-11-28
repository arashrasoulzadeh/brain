import { DatabaseClient } from "../../clients/javascript/src/database.js";
const calls: { operation: string; project: string; payload: unknown }[] = [];
const db = new DatabaseClient("dev", async <T>(operation: string, project: string, payload: unknown) => {
  calls.push({ operation, project, payload });
  return {} as T;
});
async function verify() {
  const publicTable = db.publicTable("notes");
  const userTable = db.userTable("notes");
  const query = publicTable.select("id").filter({or: [{column:"title", operator:"eq", value:"a"}]}).orderBy("id").limit(10);
  await query.after("cursor").execute();
  await userTable.get("id", ["id"]);
  await userTable.insert({title:"new"}, "insert-key");
  await userTable.update("id", "9007199254740993", {title:"updated"}, "update-key");
  await userTable.delete("id", "9007199254740994", "delete-key");
  if ("insert" in publicTable || "upsert" in userTable) throw new Error("unsupported mutation exposed");
  const expected = ["database.published.public.list", "database.published.user.get", "database.published.user.insert", "database.published.user.update", "database.published.user.delete"];
  if (calls.some((c, i) => c.operation !== expected[i] || c.project !== "dev") || calls.length !== expected.length) throw new Error("scope mismatch");
  if (JSON.stringify(calls[3].payload) !== JSON.stringify({table:"notes", id:"id", version:"9007199254740993", fields:{title:"updated"}, idempotency_key:"update-key"})) throw new Error("precision mismatch");
}
void verify();
