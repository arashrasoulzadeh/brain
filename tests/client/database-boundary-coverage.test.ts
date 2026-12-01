import assert from "node:assert/strict";
import { test } from "node:test";
import { DatabaseClient } from "../../clients/javascript/src/database.js";
import type { DatabaseTransactionOperation } from "../../clients/javascript/src/database.js";

test("database SDK preserves operator wire shapes and immutable query branches", async () => {
  const calls: { operation: string; project: string; payload: unknown }[] = [];
  const db = new DatabaseClient("coverage", async <T>(operation: string, project: string, payload: unknown) => {
    calls.push({ operation, project, payload });
    return { table: "items", rows: [], results: [] } as T;
  });
  const table = db.table("items");
  const fields = { score: "9007199254740993.125", enabled: true };
  const id = "row-id", version = "9007199254740994", key = "retry-key";
  const first = table.where("enabled", "eq", true).orderBy("score", "desc");
  await first.filter({ column: "score", operator: "gt", value: "0" }).orderBy("id").execute();
  await first.execute();
  await table.get(id, ["score"]);
  await table.update(id, version, fields, key);
  await table.upsert(id, "0", fields, key);
  await table.delete(id, version, key);
  await table.bulkInsert([{ fields }], key);
  await table.bulkUpdate([{ id, version, fields }], key);
  await table.bulkDelete([{ id, version }], key);
  const operations: DatabaseTransactionOperation[] = [
    { operation: "records.insert", payload: { table: "items", fields } },
    { operation: "records.list", payload: { table: "items" } },
  ];
  assert.deepEqual(await db.transaction(operations, key), { table: "items", rows: [], results: [] });
  const base = { table: "items", filters: [{ column: "enabled", operator: "eq", value: true }], order_by: [{ column: "score", direction: "desc" }] };
  assert.deepEqual(calls, [
    { operation: "database.records.list", project: "coverage", payload: { ...base,
      filters: [...base.filters, { column: "score", operator: "gt", value: "0" }],
      order_by: [...base.order_by, { column: "id", direction: "asc" }] } },
    { operation: "database.records.list", project: "coverage", payload: base },
    ...[
      ["get", { id, columns: ["score"] }],
      ["update", { id, version, fields, idempotency_key: key }],
      ["upsert", { id, version: "0", fields, idempotency_key: key }],
      ["delete", { id, version, idempotency_key: key }],
      ["bulk_insert", { rows: [{ fields }], idempotency_key: key }],
      ["bulk_update", { rows: [{ id, version, fields }], idempotency_key: key }],
      ["bulk_delete", { rows: [{ id, version }], idempotency_key: key }],
    ].map(([operation, payload]) => ({ operation: "database.records." + operation, project: "coverage", payload: { table: "items", ...(payload as object) } })),
    { operation: "database.records.transaction", project: "coverage", payload: { operations, idempotency_key: key } },
  ]);
});

test("database SDK validates identifiers before dispatch for every audience", async () => {
  const calls: string[] = [];
  const db = new DatabaseClient("coverage", async <T>(operation: string) => {
    calls.push(operation);
    return {} as T;
  });
  for (const create of [db.table.bind(db), db.publicTable.bind(db), db.userTable.bind(db)]) {
    for (const invalid of ["", "9items", "a-b", "a.b", "items\n", "items\r", "items\u0000", "é", "a".repeat(64), "_brain_idempotency"]) {
      assert.throws(() => create(invalid), /invalid database table/);
    }
    for (const valid of ["_", "A_1", "a".repeat(63)]) assert.ok(create(valid));
  }
  assert.deepEqual(calls, []);
  await db.publicTable("items").get("id");
  assert.deepEqual(calls, ["database.published.public.get"]);
});
