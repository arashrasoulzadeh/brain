# Relational Database

Opt-in native PostgreSQL storage for managed project tables. See the [manifest](../../plugins/database/plugin.yaml) and [database rollout guide](../database-redesign.md).

## Developer

The release candidate accepts operator-authenticated structured commands. Separate public and user read routes are present but denied by default; keep `publishedReads` disabled until integration gates pass. Each record command uses a table resource. Native records have UUID IDs, timestamps and a string-encoded bigint version. Updates and deletes require the current version. Every mutation requires an idempotency key scoped to actor, operation and table. Bigint and decimal inputs are strings; integer inputs are JSON numbers. No raw SQL or client-supplied project identity is accepted. Record lists support bounded nested AND/OR filters, typed comparison/membership/range/text predicates and composite keyset pagination. The operator-only manifest includes bounded aggregates and homogeneous bulk writes. Refer to the rollout guide for wire formats, explicit limits and remaining verification gates. Public/authenticated/owner policies use native SELECT RLS plus reviewed projection, filter and sort allowlists at the host query boundary. They do not authorize client writes.

## Administrator

Provision the project namespace and managed tables with the trusted migration connection before enabling the plugin. PostgreSQL 16+ role membership checks run on transaction admission and commit. Guided table creation supports composite and unique indexes, unique constraints and same-project foreign keys. The manifest-driven Relational Database page (`/{project}/ui/relational-database`) is a separate Plugin workspaces entry from legacy Database (`/{project}/ui/database`). Its native table inventory applies the operator's `database.tables.describe` policy and `database.schema.read` resource grants before search and pagination. Select a table to populate the existing record and schema actions. Schema inspection presents columns, indexes, constraints and relationships, schema version and fingerprint. Record commands and change history retain the existing bounded response contract. Table creation and migrations still use the offline, separately authorized schema CLI; no migration credentials or DDL endpoint are exposed to the admin page. Keep the legacy Tables plugin enabled until snapshot data is migrated and verified. Do not treat this candidate as a replacement for existing storage until PostgreSQL integration and release gates pass.

Published reads require a reviewed `read_exposure` migration, an exact table installation grant, the existing Access Management actor rule and (for authenticated reads) a live project session. Public policy and authenticated policy are intentionally separate. The owner value must be the full project-scoped auth user ID. Revoke the publication before incompatible schema changes. Production rollout remains blocked on PostgreSQL and full broker verification.

Owner publications may opt into separately reviewed insert/update/delete permissions via the migration's `writes` metadata. The user routes require the separate default-denied `publishedWrites` config, exact table grant, live session and matching actor rule. Clients may not set ownership, record identity on insert or managed metadata; versions and idempotency keys are mandatory for update/delete. Keep this gate disabled pending real PostgreSQL and full broker integration verification. Foreign-key and non-primary unique-key tables are not supported for owner writes yet.

The default-denied `observationDelivery` configuration permits the existing observation scheduler to relay only leased, fingerprint-verified change notifications to authorized table-scoped observers. It requires the exact database.changes.read installation table grant and the host Access Management rule for database.changes.list. No row contents, IDs or ownership values are included. Keep delivery disabled: receipt cleanup, application-user subscriptions and complete integration checks are pending. See the [database rollout guide](../database-redesign.md).

## Example payloads

Use unique JSON member names within each object, including nested record values and transaction child commands. The native command decoder rejects duplicate names (including escaped spellings of the same name) before command canonicalization and retry-key hashing. It also rejects malformed UTF-8 bytes rather than replacing them during decoding. Valid Unicode record values remain supported. Typed filter, sorting, metric, bulk-row and transaction-child objects also reject multiple case-insensitive spellings of a single member; arbitrary JSON column keys remain case-sensitive.

For the operator route `POST /{project}/database/records/list`, use an operator session and a structured request body:

```json
{"table":"items","columns":["id","name","amount"],"filters":[{"column":"amount","operator":"gte","value":"10.00"}],"order_by":[{"column":"amount","direction":"desc"}],"limit":25}
```

For `POST /{project}/database/records/insert`, use a distinct idempotency key for each new logical mutation and reuse the same key and payload on retry:

```json
{"table":"items","fields":{"name":"Sample","amount":"12.50"},"idempotency_key":"example-insert-1"}
```

The example assumes an operator-authorized managed table with the named columns. Published user routes require an end-user session and a separately reviewed publication; never use an operator session in a client.

## Limitations

This is a release candidate. Keep `publishedReads`, `publishedWrites`, `functionWrites`, `observationDelivery`, `publishedSubscriptions` and native outbox delivery disabled until their respective integration gates pass. Authenticated watches currently support session-bound invalidation polling, not automatic WebSocket delivery. Server credentials, relationship-aware owner writes, destructive migrations, end-to-end function triggers, full client parity and production recovery remain open. Preserve original SQLite snapshots and the control-plane store; do not retire Tables until migration integrity and rollback have been verified.
