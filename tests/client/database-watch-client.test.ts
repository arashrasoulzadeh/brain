import { DatabaseClient } from "../../clients/javascript/src/database.js";
const ticket = "a".repeat(32), before = "b".repeat(32), after = "c".repeat(32);
const calls: { operation: string; project: string; payload: unknown }[] = [];
const db = new DatabaseClient("dev", async <T>(operation: string, project: string, payload: unknown) => {
  calls.push({ operation, project, payload });
  if (operation.endsWith(".open")) return { table: "notes", ticket, revision: before, expires_at: 123456 } as T;
  if (operation.endsWith(".poll")) return { table: "notes", revision: after, changed: true, expires_at: 123456 } as T;
  if (operation.endsWith(".close")) return { table: "notes", closed: true } as T;
  return { table: "notes", rows: [] } as T;
});
async function verify() {
  const user = db.userTable("notes");
  const watch = await user.openWatch();
  await user.execute();
  const update = await user.pollWatch(watch.ticket, watch.revision);
  const retry = await user.pollWatch(watch.ticket, watch.revision);
  if (!update.changed || retry.revision !== after) throw new Error("lost invalidation");
  await user.execute();
  await user.pollWatch(watch.ticket, update.revision);
  await user.closeWatch(watch.ticket);
  if ("openWatch" in db.publicTable("notes") || "openWatch" in db.table("notes")) throw new Error("unsupported watch exposed");
  const expected = [
    ["watch.open", { table: "notes" }], ["list", { table: "notes" }],
    ["watch.poll", { table: "notes", ticket, after: before }], ["watch.poll", { table: "notes", ticket, after: before }],
    ["list", { table: "notes" }], ["watch.poll", { table: "notes", ticket, after }], ["watch.close", { table: "notes", ticket }],
  ].map(([operation, payload]) => ({ operation: `database.published.user.${operation}`, project: "dev", payload }));
  if (JSON.stringify(calls) !== JSON.stringify(expected)) throw new Error("watch scope or acknowledgement changed");
}
void verify();
