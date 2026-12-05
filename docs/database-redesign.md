# Relational database release candidate

This branch introduces a separate, opt-in `database@0.1.0` plugin. It does not replace the legacy `tables` plugin or the platform's SQLite registry. The existing `RUNTIME_DSN` / `MIGRATION_DSN` rejection remains in place because platform storage is not yet PostgreSQL-backed.

## Deployment

Use a separate PostgreSQL 16 or newer database for application tables. Create a restricted host login with LOGIN, NOINHERIT, NOSUPERUSER, NOCREATEDB, NOCREATEROLE, NOREPLICATION, NOBYPASSRLS. Do not grant the host login schema-owner or migration permissions. Configure `BRAIN_DATABASE_DSN` in the host only (TLS verification required for remote production connections). Leave it unset to keep relational commands unavailable. The plugin fails closed rather than using SQLite or worker memory. The pool is limited to 16 connections and each transaction has a five-second deadline.

Use a separately administered migration connection for the offline CLI; never set migration credentials in a worker or browser. `PROJECTS_FILE` must identify the existing host project store.

```sh
export BRAIN_DATABASE_RUNTIME_ROLE=brain_database_runtime
# Set BRAIN_DATABASE_MIGRATION_DSN using the deployment secret manager.
brain database-provision PROJECT_ID
brain database-schema-plan PROJECT_ID items.json
brain database-create-table PROJECT_ID items.json
```

Example definition:

```json
{"name":"items","columns":[{"name":"name","type":"string","nullable":false},{"name":"amount","type":"decimal","nullable":false}]}
```

Provisioning creates project-specific schema and restricted owner/runtime/writer roles. Names are derived from fixed-width hashes so long and mixed-case project IDs cannot collide through PostgreSQL identifier truncation. The writer role is reserved; it has no direct table grants. The host login may only be a member of isolated API roles, with SET enabled and INHERIT and ADMIN disabled. It must not have database/schema CREATE privileges or direct usage of project schemas. Provisioning checks these privileges and denies unexpected API role members. Each application transaction checks the original login, effective API role, owner role, role memberships and project schema privileges both before executing the command and before committing. These checks fail closed on detected drift; database administrators remain trusted and concurrent privileged DDL must be coordinated with application maintenance. The extra catalog checks have not yet been benchmarked. The schema CLI creates UUID primary keys, record versions, timestamps, RLS and transactional capture triggers. It does not expose arbitrary SQL or destructive schema changes. The migration role must be authorized to create roles, create schemas and set the project owner role.

Guided table creation also accepts `indexes`, `unique_constraints`, and `foreign_keys`. Each object has a validated name and one to eight distinct managed columns. Indexes optionally set `unique: true`; foreign keys specify `reference_table` and `reference_columns` of equal arity. Targets must be managed tables in the same project schema (or the table being created). Foreign keys use NO ACTION for updates/deletes; cascades are not exposed. The plan is bounded to 32 schema objects and executes in the existing migration transaction with a project advisory lock. PostgreSQL validates uniqueness and type compatibility. Example for an existing managed `customers` table:

```json
{"name":"orders","columns":[{"name":"customer_id","type":"uuid"},{"name":"code","type":"string"}],"indexes":[{"name":"orders_customer_code_idx","columns":["customer_id","code"]}],"unique_constraints":[{"name":"orders_code_key","columns":["code"]}],"foreign_keys":[{"name":"orders_customer_fk","columns":["customer_id"],"reference_table":"customers","reference_columns":["id"]}]}
```

These additions cover creation only. Altering existing tables, check/default/generated expressions, versioned migration history, and drift fingerprints remain release blockers.

Install and enable the new plugin only after provisioning. Grant its capabilities and appropriate exact-resource access rules through existing operator controls. The new page is the manifest-driven Relational Database screen; the old Database alias remains bound to Tables.

## Native commands

All routes are operator-only. They use the normal project-first HTTP contract, with `/database` as the plugin mount. See the manifest for authoritative routes and capabilities. The worker approves a structured input; the trusted host independently decodes it and performs bounded parameterized operations only after admission and commit checks. No plugin receives database credentials, SQL connection handles, or arbitrary SQL access.

- Tables: list and describe managed tables.
- Records: get, list, insert, update, delete. List supports equality, inequality, comparison (`lt`, `lte`, `gt`, `gte`), null checks, membership (`in`, `not_in`), inclusive `between` and literal case-sensitive text matching (`contains`, `starts_with`, `ends_with`), projected readable fields, primary-key ordering and bounded keyset pagination. Predicates are combined with AND. Membership accepts arrays of 1–100 non-null values; `between` accepts exactly two non-null bounds in lower-to-upper order. Every operand uses the column's wire type (including decimal and bigint strings). Text matching is restricted to string columns and does not interpret wildcard characters. The root filter array is an implicit AND. A group is an object containing exactly one non-empty `and` or `or` array of predicates or nested groups, for example `{"or":[{"column":"name","operator":"eq","value":"Alice"},{"column":"name","operator":"eq","value":"Bob"}]}`. A maximum of 32 nodes (leaves and groups combined) and five levels (root predicates at level one) are accepted. Every branch is independently validated against the filter allowlist before SQL execution. Supply `order_by` as an array of one to four distinct readable sortable columns and `asc`/`desc` directions, for example `[{"column":"amount","direction":"desc"},{"column":"name","direction":"asc"}]`. Explicit order terms use NULLS LAST in both directions. If the primary key is absent, `id ASC` is appended as a deterministic tie-breaker. Pass `next_cursor` unchanged in `after` together with the same table, filter tree and order; it is a bounded versioned cursor containing readable sort values, not an authorization credential. Sort columns omitted from the requested projection are not returned in row objects. The legacy `descending` and UUID cursor remain supported when `order_by` is absent. Do not mix explicit ordering with `descending: true`. Concurrent writes can still move records between pages; this is keyset pagination, not a multi-request database snapshot. Mutations require an idempotency key and update/delete require a string-encoded positive version.
- Upsert: `POST /records/upsert` requires a separately granted `database.records.upsert` capability (explicitly authorizes both insert and conditional update), a UUID `id`, string `version`, insert-ready `fields` writable on both paths, and an `idempotency_key`. Version `0` creates only if absent; a positive version updates an existing matching version or inserts a missing record. Stale existing versions return conflict. Use ordinary versioned update instead when recreation after deletion must be forbidden.
- Bulk mutations: `POST /records/bulk-insert`, `/records/bulk-update` and `/records/bulk-delete` accept a single `table`, 1–100 `rows` and one `idempotency_key`. Inserts use `{"fields":{...}}` (UUIDs are generated when absent). Updates use `{"id":"...","version":"...","fields":{...}}`; deletes use `{"id":"...","version":"..."}`. Duplicate IDs and nested resource/operation overrides are rejected. Each batch uses the matching existing insert/update/delete capability and executes atomically in one project transaction. Inserts and deletes use one native statement; updates group identical field sets into native `UPDATE FROM VALUES` statements. Returned IDs and versions follow input order. Any stale, missing, denied or failed row rolls back the complete batch. Cross-table and mixed-operation transactions are not yet exposed.
- Aggregates: `POST /records/aggregate` uses the existing record-read capability and accepts `table`, optional `filters`, one to eight `metrics` (`count`, `sum`, `avg`, `min`, `max`) and `max_rows` (default 10,000; maximum 1,000,000). `count` without a column counts matching rows; `count` with a readable column counts non-null values. `sum` and `avg` require numeric columns; `min` and `max` support numeric, date, timestamp and string columns. Counts, bigint and decimal results are lossless strings. Aggregates apply the same authorization and filter checks as reads. If the matching set exceeds the row bound, the response contains `limit_exceeded: true` and no partial metrics. Statement and transaction deadlines still apply. Group-by is not supported.
- Changes: list durable insert/update/delete metadata for a table. This is inspection/history, not a reliable consumer checkpoint; PostgreSQL sequences are not commit-order cursors.
- Bigint and decimal use lossless strings; UUID uses a string; binary uses base64. JSON values and result sets are bounded.

## Versioned guided migrations

Provisioning now creates an owner-controlled schema registry and migration ledger. Newly created managed tables are registered atomically. Existing installations must stop traffic, re-run provisioning, review each existing managed table independently (including grants, RLS and trigger code), and explicitly register its reviewed fingerprint before enabling access. Unregistered or changed tables fail closed. Fingerprints cover table ownership/ACLs, columns/defaults, local constraints, indexes, policies, non-internal triggers and their immediate function definitions, and inheritance. They are cluster-local, so restore requires a reviewed recovery procedure; they do not prove safety of arbitrary transitive SQL dependencies, incoming foreign keys, or the protected journal itself. External privileged DDL must be coordinated with maintenance.

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-review PROJECT_ID items
# For pre-existing unregistered tables only, after independent catalog review:
brain database-migration-register PROJECT_ID items REVIEWED_FINGERPRINT
brain database-migration-preview PROJECT_ID migration.json
brain database-migration-dry-run PROJECT_ID migration.json
brain database-migration-apply PROJECT_ID migration.json
```

A migration definition contains `id`, a sequential per-table integer `version` (starting at 1), `table`, `expected_fingerprint` from review, and 1–32 `steps`. Supported steps are `add_column` with a nullable native column, `rename_column` with `name` and `new_name`, `add_index` with an index definition, and `add_unique` with a unique constraint definition. Managed identity/version fields cannot be changed. Preview emits SQL; dry-run executes then rolls back; apply writes the DDL, fingerprint and immutable migration definition/history in one transaction. Retry with an identical migration ID and definition returns the prior result after verifying the current registry fingerprint. Changed retries or stale versions fail. Application transactions hold a shared project advisory lock; guided migrations take the exclusive lock. This initial engine does not yet support destructive operations, data transforms, advanced SQL, online/recent-authenticated migration UI, or automatic revalidation of dependent tables and restore recovery.

## Durable outbox delivery primitives

The existing journal now tracks pending, leased, delivered and dead events. Previously captured history is marked historical rather than retroactively triggering functions. A protected trigger reserves one of 10,000 outstanding event slots per project in the mutation transaction; full queues reject the originating write with SQLSTATE 53400. Terminal delivery releases the slot atomically. This initial exact counter serializes reservations on a per-project row; its contention must be measured before production.

Trusted host callers with the exact database-delivery principal can claim up to 100 due events with short leases using row locks and SKIP LOCKED. Claims never use sequence watermarks; expired leases are reclaimable, stale tokens cannot finish work, retries back off exponentially, and exhausted events become dead letters. A bounded cleanup primitive removes only acknowledged events after a 7–365 day retention period. History inspection exposes delivery state, attempts and a bounded failure category. No plugin gets queue SQL access. These are storage primitives, not an installed delivery worker: consumer idempotency, scoped subscription invalidation, old/new ownership routing, direct-writer authorization, function job integration, operational monitoring and automatic retention scheduling still require integration. Delivery activation defaults to off, so application writes continue recording historical changes without reserving queue capacity. Only the isolated PostgreSQL integration test activates delivery directly. The eventual authorized host dispatcher must explicitly activate each project after subscriptions/functions integration and operational gates pass; no public activation route is provided.

## Bounded legacy snapshot import

Take and verify an independent SQLite backup. Stop every legacy writer before invoking this offline command; it cannot atomically lock both database engines. Create a separate managed target table with non-null `legacy_index` (bigint), `legacy_payload` (string), and `legacy_sha256` (string) fields. Add native columns matching the source fields and desired types. Original IDs and the exact original row JSON remain in `legacy_payload`; native record IDs are deterministic UUIDs scoped to the source project, table and row index.

```sh
BRAIN_DATABASE_IMPORT_OFFLINE=1 brain database-import-snapshot PROJECT_ID SOURCE_TABLE TARGET_TABLE
```

The importer uses a single PostgreSQL transaction, locks the target, rejects changed/conflicting records and unrelated target rows, verifies the final row count, and rechecks the source snapshot digest before commit. Rerunning an unchanged snapshot is safe while the imported target has not been edited. It leaves SQLite unchanged. Limits: 1,000 rows, 4 MiB source snapshot, 64 KiB per original row, 30-second transaction. Larger tables require a future resumable import. Do not cut over until integration and backup/restore gates pass.

## Resumable legacy imports

The offline resumable path inventories source tables with a name cursor and reads the exact SQLite JSON bytes in bounded chunks (maximum 512 MiB, 1,000,000 rows, 64 KiB per row). Source SQLite is opened read-only. Stop all legacy writers, take verified backups, and create an empty registered PostgreSQL target with the same non-null legacy metadata columns described above. A mapping file explicitly maps source keys to native target columns; identity mode is either `position` (same deterministic positional UUIDs as the original importer) or `field` with an original string/number `identity_field` (duplicate source identities conflict, numeric lexemes remain distinct).

```json
{"identity_mode":"field","identity_field":"id","fields":[{"source":"displayName","target":"name"},{"source":"price","target":"amount"}]}
```

```sh
brain database-import-inventory PROJECT_ID
BRAIN_DATABASE_IMPORT_OFFLINE=1 brain database-import-resumable PROJECT_ID SOURCE_TABLE TARGET_TABLE mapping.json
```

Batches contain at most 100 records and 1 MiB of raw row JSON. Each PostgreSQL batch commits its next-index checkpoint with inserted records and verifies raw payloads, per-row SHA-256, native mapped values and record versions. Resume requires the same source digest, mapping digest and registered target fingerprint; already committed rows are checked instead of overwritten. Incomplete targets deny normal API access. The final pass verifies the full target against the frozen source, rehashes the latest source outside the bounded PostgreSQL transaction, retains that SQLite read snapshot through final target row-count verification and then marks the target verified. Import batches acquire an exclusive table lock. The reserved offline import identity is denied at the normal relational API broker; the older snapshot importer cannot write to a resumable target. An interrupted or malformed import leaves its checkpoint and source intact. No automatic source deletion, destructive reset or cross-engine atomic cutover is performed. Keep all source/target writers stopped through final verification and the independently rehearsed cutover; large snapshots need measured source-query and transaction throughput before production.

## Verification

Ordinary local tests do not require Docker or PostgreSQL:

```sh
go test ./tests/database
npm run lint:ts
npm run typecheck
npm run test:ts
```

For real PostgreSQL integration, set `BRAIN_TEST_POSTGRES_DSN` to an isolated disposable test database whose test administrator may create/drop roles and schemas. Never point it at production:

```sh
go test -count=1 -v ./tests/database -run TestPostgresNativeRecords
```

The dedicated database CI workflow runs the real PostgreSQL test. Release gates remain unchecked until successful tests, cross-surface security review and migration rehearsal.

## Remaining release blockers

The implementation is a release candidate, not an automatic migration. Existing SQLite snapshots are untouched. Remaining work includes verifying the bounded import, implementing resumable large-table migration and rehearsing rollback; published user/server exposure and ownership policies; advanced guided schema migrations, indexes and relationships; verified schema/grant fingerprint drift detection; outbox leasing, retention, delivery to subscriptions/functions and old/new ownership scopes; a dedicated spreadsheet-like admin workspace; generated client SDK integration and compatibility; capacity measurement and production PostgreSQL deployment/restore rehearsal. Until these are verified, do not disable Tables or claim the database redesign complete.


### Atomic mixed transactions (operator only)

`POST /records/transaction` accepts a single idempotency key and 1–16 ordered `operations` entries of the form `{"operation":"records.insert","payload":{"table":"items","fields":{...}}}`. At most 100 mutations and 200 requested read rows are admitted; at least one mutation is required. Child get/list, insert/update/delete/upsert and homogeneous bulk operations may span tables in the same project. Children cannot supply project identity, nested transactions or their own retry keys. The response is an ordered `results` array; all effects and the parent retry receipt commit together or roll back together. The broker checks every child's exact operation and table before dispatch, before SQL execution and at commit, including replay. Upsert requires its own grant plus ordinary insert and update grants. No arbitrary SQL, cross-project transaction or new authorization system is introduced.


### Function bridge and concurrency

The reviewed get/list/aggregate operator routes opt into the existing function read bridge. Operator draft functions can request those operations only with the originating function's capability and the actual operator's table permission. The native storage planner enforces a read-only PostgreSQL transaction and rejects mutations, observations and delegated identity. Public function calls, transactional function writes and change/scheduled triggers remain unavailable. Native database commands bypass the legacy snapshot serialization stripe; PostgreSQL row locks, optimistic versions, durable retry receipts, schema locks and admission/commit authorization remain authoritative. Throughput and contention require real PostgreSQL measurements.


### JavaScript/TypeScript client (operator transport)

The existing `JavaScriptClient` exposes `client.database.table("users").select("id","name","score").where("active","eq",true).orderBy("score","desc").limit(25).execute()`. Queries return new builders; use `.after(page.next_cursor)` to continue a cursor. The table exposes get/insert/update/delete/upsert and bulk methods. The database client exposes `transaction(operations, retryKey)`. Supply versions and exact bigint/decimal values as strings and keep retry keys stable across retries. The injected transport must use an authenticated operator session and the authoritative operation routing; application-user/public access is not enabled. Flutter/Android parity, typed subscription and standardized transport errors remain pending.


### Versioned read-exposure preparation (not an HTTP publication)

The offline guided migration format accepts a mutually exclusive `read_exposure` object instead of DDL `steps`. Modes are `private` (default), `public`, `authenticated` and `owner`. Non-private modes require an explicit `read_columns` list containing `id`; optional `filter_columns` and `sort_columns` must be readable, suitable native columns. Owner mode requires a non-null text `owner_column` storing the authenticated project-scoped user ID (for example `alpha:alice`). Only SELECT policies are generated; the owner field is not implicitly readable. Publication metadata, policy definitions, and the migration ledger are committed atomically. The policy comment binds the column allowlists to the reviewed publication. Unexpected policies, mismatched metadata, schema drift and invalid column changes fail closed. Keep schema changes within the offline migration lock. The new host read primitive requires a trusted principal and broker callbacks at admission and commit, and does not permit mutations, aggregates or history. The manifest now declares separate public and authenticated POST get/list routes under `/database/published/public/` and `/database/published/user/`. They are denied by default; enabling `publishedReads` requires an explicit installation grant for each table, an installed Access Management provider and its matching actor/operation/table rule. User calls recheck the auth installation and durable session/account at admission and commit; local auth mutations share their existing storage stripe with the read. The token digest stays host-private. Cross-process revocation atomicity is not claimed. **Keep the gate disabled until PostgreSQL and full broker integration tests pass.** No application writes, server credentials or realtime publication are provided by this feature.


### Gated owner writes

The versioned `read_exposure` object accepts optional `writes` only with `mode: "owner"` and a published `_brain_version` column. Example:

```json
{"mode":"owner","owner_column":"owner","read_columns":["id","_brain_version","name"],"filter_columns":["name"],"writes":{"allow_insert":true,"insert_columns":["name"],"update_columns":["name"],"allow_delete":true}}
```

The migration creates separate INSERT, UPDATE and DELETE RLS policies only for enabled effects. Updates enforce both old-row and new-row ownership. The host rejects caller-supplied IDs on insert, ownership, managed metadata and non-allowlisted fields. PostgreSQL generates insert IDs; the host supplies the owner from the verified project session. Every update/delete requires a string record version, and every write requires a retry key. Receipts contain only the ID and version; retry identity includes the reviewed schema/exposure fingerprint. Insert/update retries must still see the current row through RLS. Deletion receipts can replay without re-deleting. All broker, session and lifecycle checks run before admission and at commit.

The separate `publishedWrites` installation config defaults to denied. POST `/database/published/user/insert`, `/update`, `/delete` require a live project session, exact table grant and explicit actor rule for their distinct capability. Existing installations must provision the new manifest capabilities before enabling the upgraded installation. No anonymous mutations, arbitrary delegated writes, bulk, upsert or mixed user transactions are exposed. A separately gated scheduled function may stage one owner mutation through the published bridge described below. To avoid hidden-key inference or cascading cross-owner mutations, owner writes reject tables with non-primary unique indexes, foreign keys (incoming or outgoing), exclusion constraints, inheritance or extra user triggers. Relationship-aware writes and SQL-role-level column restrictions remain open; operators must review defaults/checks and transitive dependencies. Keep both publication gates disabled until real PostgreSQL and full broker CI pass.


### Reviewed scoped capture

After offline reprovisioning, each registered table may adopt scoped capture with a separate migration step `{"kind":"enable_scoped_capture"}`. Preview/dry-run/apply use the current table fingerprint and next migration version. This switches the existing AFTER trigger to a versioned capture function without silently changing fingerprints of other tables. Every scoped event stores its capture-time schema revision/fingerprint and old/new audience hints (private/public/authenticated/owner). Owner hints come only from the registered owner column and valid project-scoped IDs; invalid owner values are private. INSERT has only a new scope, DELETE only an old scope, UPDATE both. The journal stores no record payloads or hidden column values beyond the bounded host-private owner routing hint. A legacy event has no trusted scope and must never be treated as an application notification. The operator history projection does not expose the new scope columns.

Scope hints are not authorization credentials. Application delivery must check the current registered publication, actor/session and broker, and must send invalidations rather than record contents on ownership transfer. Scoped capture currently serializes a row to JSON internally to extract the owner field; its cost needs measurement. Keep outbox delivery dormant until the existing subscriptions/functions consumers are safely integrated. Direct-writer grants are still reserved.

The trusted `PrepareInvalidation` primitive re-reads the exact leased event by sequence/token, checks candidate old/new audience, verifies the current schema/publication revision and rechecks the supplied current broker/session authorization at admission and commit. It returns only the table name, not record identity, owner or sequence. It holds a row lock while checking, but does not itself send transport messages. The actual consumer must recheck the recipient at send time and deduplicate internally using the project/event sequence; a stale publication or unknown legacy scope is denied. Tests cover ownership transfer to both eligible audiences, unrelated actors, stale lease, rollback, private fallback and publication revocation.


### Typed schema defaults and checks

Table columns accept a JSON `default` matching the existing wire type (including decimal/bigint strings). Defaults are typed constants, not SQL expressions; validated data is hex encoded when building DDL, since PostgreSQL does not bind parameters inside these clauses. Named `checks` accept a managed column, comparison operator (`eq/ne/lt/lte/gt/gte`) and typed non-null value. PostgreSQL enforces checks; nullable columns still follow normal SQL CHECK null semantics. JSON/binary comparisons and arbitrary expressions are not exposed.

Guided migrations accept `set_default`, `drop_default`, `set_not_null`, `drop_not_null`, `add_check`, and required new columns with typed non-null defaults. Existing rows must satisfy new constraints; a failure rolls back the full migration, including fingerprint/history changes. These operations remain offline under the existing migration role and versioned lock. Raw SQL, destructive table/column removal and arbitrary type conversions remain unsupported until backup/recovery and dependency review gates pass. PostgreSQL execution and deployment verification are still pending.


### Operator schema inspection

The existing `database.tables.describe` action now includes schema version (decimal string), registered fingerprint, bounded native index and constraint metadata, and per-column default/generated/identity indicators. Foreign-key references identify same-project targets only; expressions and raw default values are deliberately excluded. The new operator-only `database.tables.history` action uses the existing schema-read capability and table resource grant. It returns paginated version, migration ID, before/after fingerprints and applied timestamp, without the stored definition or migration login. Reprovision the project offline to install the history-column grants and operator-only history RLS policy. No DDL credential is used by these read actions. Real PostgreSQL verification remains pending.


### Staged scheduled-function transactions

A scheduled operator draft may use the existing Neuron host-call bridge to call `database.records.transaction` once with the ordinary bounded transaction payload. The call returns only `{"staged":true}`; it does not commit or make staged rows visible to subsequent read calls. A rejected or repeated stage poisons the intent. The host commits only after successful sandbox completion, valid JSON result, current caller authorization and a matching durable saved source. It holds the local saved-draft permission lock through commit. The existing broker must authorize the source Functions route, target transaction, each child operation and exact child table installation grant, and the saved function must declare each required capability. The original actor and project remain unchanged; retry keys are namespaced by function name. The operator response includes a separate `database_transaction` receipt after commit.

The independent `functionWrites` installation config defaults to denied. No public/user function, legacy unscheduled runner, observer-triggered function, arbitrary SQL or direct credentials are admitted by this bridge. Durable multi-host function permission coordination and complete function invocation idempotency remain pending; a retry with a stable key deduplicates the database batch but not arbitrary other function effects or output. Keep this gate disabled until full broker, scheduler and PostgreSQL integration tests pass.


### Host delivery batch contract

`DrainChangeBatch` connects the existing PostgreSQL claim/finish interface to a trusted host consumer. It requires the delivery principal, bounded lease and batch sizes, and a live authorization callback. The stable internal event ID hashes immutable project/event identity rather than the lease token, so retries share an identity. A consumer must independently recheck scope and current authorization, and durably deduplicate before acknowledging. Unknown outcomes retry; stale or revoked leases cannot be acknowledged. No sequence watermark is advanced. This contract does not yet register a production consumer or enable polling. Atomic durable observation-queue handoff, subscription recipient authorization, trigger loop prevention, and real PostgreSQL integration remain required.


### Durable observation queue handoff

The existing host observation queue now supports `PublishDurableHostObservation` for a trusted host event with a stable 64-character hexadecimal identity. The selected delivery plan and deduplication receipt are saved in one SQLite control-plane transaction; queue capacity or partial enqueue failure rolls back the receipt. Replay of the same identity and envelope is acknowledged even after the queue entries have finished; changed content conflicts. Source and observer versions, project lifecycle and grants are rechecked before enqueue and at observer admission/commit. This is a durable enqueue acknowledgment, not exactly-once observer execution. Receipts are bounded (10,000 per project, 100,000 globally) and not automatically expired until an upstream PostgreSQL acknowledgment-aware reclamation protocol exists. This keeps delayed upstream retries from silently redelivering events. No PostgreSQL change event has been wired to this generic helper yet, and no new production consumer or polling loop is enabled.


Host event and observer manifests can now both declare a matching string `resource_field`. Such events require the durable host handoff and Access Management; ordinary worker or best-effort host publication cannot deliver them. The broker derives the resource as `publisher.event:value` from the validated event envelope, requires an exact installation resource grant, applies the existing actor allow/deny rules, and projects that exact permission into the worker context. The same check runs again at observer execution and commit. Unscoped observers cannot receive scoped events. This contract does not by itself authorize an application user or establish a subscription session.


### Leased database control-plane observations

The existing observation scheduler now has a default-denied `observationDelivery` database installation gate. With the gate enabled, the active project and database version, Access Management, exact `database.changes.read` table grant, and a host allow rule for `database.changes.list` must all remain valid. The worker claims a bounded batch from PostgreSQL, holds the actual leased row and project schema lock while durably enqueueing a stable event identity, and acknowledges only after that transaction succeeds. Unknown outcomes retry the same event. Legacy unscoped events and stale schema captures are dead-lettered rather than published. No row contents, record identifiers, owners, or application audience scopes are exported.

The subscriptions plugin now declares a resource-scoped `database.tableChanged` host observer. It requires its own exact `database.tableChanged:<table>` installation grant and Access Management rule for the originating database plugin. The TypeScript observer validates the host envelope and the shared observation queue retains up to 1,000 database invalidations per project; no worker-memory stream is authoritative. This is a privileged control-plane consumer, not an application-facing realtime subscription. Realtime client sessions and per-user authorization still need integration. Upstream-confirmed handoff-receipt reclamation, multi-host coordination, operational metrics and full integration verification are pending. Keep the installation gate and PostgreSQL outbox budget disabled until those gates pass. Existing subscriptions installations require reviewed approval of the new observer capability before enabling the updated manifest.


### Terminal acknowledgment reclamation

Database handoff receipts now retain the upstream sequence as host-only metadata alongside their stable event digest. A bounded cleanup pass checks the exact PostgreSQL event under its row lock; only a matching delivered or dead event with a terminal timestamp permits deleting the handoff receipt. A missing or reused sequence or nonterminal event is retained and revisited later, without blocking other receipts. The existing observer queue and retained subscription receipts are not deleted by this cleanup. Receipt metadata upgrades preserve earlier identities, and queued durable observations recheck source and recipient authorization immediately before persisting a success receipt. Reclaim before purging PostgreSQL history; missing source rows are not treated as proof of acknowledgment. Consistent cross-store backup/restore and multi-host delivery are still required before activation.


### Authenticated watch foundation

The database watch storage contract uses short-lived opaque ticket digests, exact project/version/table/principal/session/publication binding, bounded allocation (16 per session, 256 per project, 4,096 total) and non-consuming revision polling. Native publication verification requires the authenticated/owner read policy and reviewed scoped-capture trigger, and holds the project migration/table lock through host work. Owner transfers match both old and new audience scopes. The lease handoff now revalidates captured scopes against the actual row and current read exposure, not only the stable event identity. No user watch route is enabled by this foundation alone.


### Authenticated watch routes

The user-only `database.published.user.watch.open/poll/close` routes use the existing published read capability and live session checks, plus independent route policies and the default-denied `publishedSubscriptions` gate. They also require `publishedReads`, `observationDelivery`, native outbox activation, a reviewed owner/authenticated publication and scoped capture. Reprovision offline for the limited outbox-enabled metadata grant. Opening returns an opaque ticket, revision and expiry (two minutes). Fetch the initial snapshot through the normal published list route after opening; poll with the last acknowledged revision and refresh through that route on change. Only acknowledge the revision after a successful refresh. Reopen and refresh on expiry/reconnect or error. This is coalesced invalidation polling, not a row stream, guaranteed event replay or WebSocket transport.

The existing PostgreSQL lease relay now selects currently authorized watch recipients from the actual old/new scope, and atomically rotates their opaque revisions with its durable handoff receipt and internal observation queue entries. Each recipient is checked against the current published list and watch poll policies, exact resource grant, session and publication identity. The relay takes the existing auth serialization stripe before registry locks. Unrelated or private changes do not rotate a watch. When the watch feature is enabled, a verified event with no eligible current recipients may be acknowledged without queueing; new watches always fetch a fresh snapshot. Expiry bounds state and provides periodic resync after delivery failure, but bounded coalescing intentionally does not promise every individual event. Keep all gates disabled pending end-to-end PostgreSQL/broker tests and operational load validation.


### Watch SDK contracts

JavaScript/TypeScript, Kotlin and Flutter user table clients expose `openWatch()`, `pollWatch(ticket, after)` and `closeWatch(ticket)`. These operations always use authenticated user routes; no operator or public client watch is exposed. Responses include the table name. The HTTP handler marks watch responses non-cacheable. Tickets and revisions are opaque and should not be logged. Open a watch, fetch the initial authorized list, and poll at a conservative interval. If changed, refresh the query before advancing the acknowledged revision. Retry a lost poll with the original revision; open a new watch and refresh on expiry/reconnect. This SDK layer exposes explicit polling methods, not a background listener, WebSocket, or automatic reconnect scheduler.

Additional native fixture regressions cover disabled delivery, missing scoped capture, forged owner scope in a leased event and publication revocation. Local SQLite SQL-contract checks cover session capacity, exact ticket binding, expiry, transaction rollback, repeated reads, persistence and close. These SQL checks do not replace execution of the Go registry/storage integration suite.


### Published function bridge

The scheduled function host now maps explicitly pinned `database.published.<capability>:<table>` grants onto existing published get/list and authenticated owner insert/update/delete routes. Original caller, live user session, table exposure and installation policy are retained. The independent write gates remain default-denied; one staged mutation commits only after valid function output. See [Functions runtime](functions-runtime.md#published-function-database-access) for exact setup, limitations and the operator draft distinction.

## Host-only server credential storage foundation

Offline project reprovisioning installs the internal credential table with forced RLS restricted to the exact host storage principal. The host generates a 128-bit identifier and a 256-bit bearer secret; only the SHA-256 digest is persisted. Scopes are immutable explicit database/table/operation and read/write column allowlists, with a mandatory lifetime of 1 second to 90 days evaluated against PostgreSQL time. Rotation uses a generation compare-and-swap and immediately invalidates the previous bearer; revocation disables the logical credential. There is no grace period or public credential route. The host broker now compiles supported single-record operations, checks the complete column footprint, independently checks current host grants and access rules, and holds the PostgreSQL credential row lock and shared SQLite policy fence through execution and commit. Credential lifecycle auditing and receipt isolation are installed during provisioning. Reviewed private server-only publication and existing production gates remain mandatory for effects. Online management UI, fully distributed permission authority and production release verification remain incomplete.


### Offline revoked credential receipt maintenance

After stopping application traffic, verifying backups and reprovisioning existing project schemas, an operator with the separate migration connection may reclaim aged receipts in bounded batches:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-reclaim-credential-receipts PROJECT_ID 100 --confirm
```

Use the existing explicit `PROJECTS_FILE` and secret-managed `BRAIN_DATABASE_MIGRATION_DSN`. The command requires an active project, a limit of 1–1,000, and explicit confirmation. It prints the project ID and number of reclaimed receipts, never bearer secrets or receipt payloads. Only receipts at least 30 days old belonging to permanently revoked server credentials are eligible. Active or merely expired credentials retain all generations' receipts; revoked credential tombstones remain. The operation takes the exclusive project maintenance lock. Repeat a bounded batch only as needed. This is not a background runtime task or a public endpoint.


### Offline credential audit review

After provisioning the credential audit table and stopping application traffic, use the separate migration connection to review one credential's lifecycle history:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-credential-audit PROJECT_ID CREDENTIAL_ID 0 50
```

Supply the returned decimal-string `next` cursor for subsequent pages when `more` is true. Each page contains at most 100 events, ordered by sequence, with the credential identifier, generation, lifecycle action and UTC timestamp only. No bearer, digest, scope or receipt payload is returned. Existing credentials have audit history from installation of the audit trigger onward; older events are not reconstructed. The audit is a privileged offline review operation, not a plugin or browser endpoint.


### Offline credential inventory

With application traffic stopped and the project reprovisioned, list credential identifiers, generations, expiration timestamps and current active/expired/revoked state:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-credential-inventory PROJECT_ID "" 50
```

Use the returned `next` identifier for subsequent pages when `more` is true. The fixed projection excludes scope, bearer and digest. This uses the separate migration owner, not a worker, user or public route. The owner inventory SELECT policy does not grant any additional runtime role permissions. Changes between separate page requests are not a single snapshot.


### Offline emergency credential revocation

Stop application traffic, verify backups and review the credential inventory before confirming the exact current generation:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-credential-revoke PROJECT_ID CREDENTIAL_ID GENERATION --confirm
```

This command uses the existing separate migration connection and an active project. It rejects a stale generation without affecting a rotated replacement. Repeating a successful revocation of the same generation is idempotent. Revocation is permanent, serialized against platform transactions by the project maintenance lock, and recorded by the credential audit trigger. It does not require the bearer or change runtime grants. Reprovision the project before using the command. This is offline emergency administration, not the recent-authenticated online management UI.


### Offline credential issuance and rotation

With application traffic stopped, backups verified and the active project reprovisioned, use the existing host-only credential store with the secret-managed **runtime** connection `BRAIN_DATABASE_DSN` (not the migration DSN). A scope file is a JSON array of explicit grants, for example:

```json
[{"database":"database","table":"items","operation":"read","read_columns":["id","name"]}]
```

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
# Choose a trusted private directory outside the checkout.
brain database-migration-credential-issue PROJECT_ID scope.json 3600 /private/new-bearer --confirm
brain database-migration-credential-rotate PROJECT_ID CREDENTIAL_ID GENERATION 3600 /private/rotated-bearer --confirm
```

TTL is 1–7,776,000 seconds. The command writes the one-time bearer only after commit to a new mode-0600 file; it refuses existing files, including final-component symlinks. Standard output contains only the project, credential ID and generation. Move the bearer into the authorized secret manager and protect/delete the local copy. Never put the output in a source tree, shared directory or logs. Rotation has no overlap and requires the current generation. Failed commands may leave an empty output file; inspect inventory before repeating a change. If the process crashes or file delivery fails after commit, review inventory and revoke the affected generation before issuing a replacement. No browser or worker receives credentials, and issuance does not enable any application publication or access policy. This is a trusted offline host operator workflow, not an online recent-authenticated UI.


Credential provisioning installs an independent lifecycle transition trigger for runtime and migration-owner writes. It enforces immutable identity/scope, initial generation 1, bounded lifetimes, atomic one-generation secret replacement and irreversible revocation. Malformed direct runtime writes roll back before the audit trigger runs. The schema owner retains DDL authority, and privileged superuser diagnostics are outside the runtime security boundary. Existing schemas need reprovisioning.


### Trusted local host credential execution

From the trusted Brain installation directory, a host operator or host service can execute the six supported structured record commands using a private bearer file and a bounded JSON request file. Use the same durable `PROJECTS_FILE` and secret-managed restricted `BRAIN_DATABASE_DSN` as the application host. Do not mount these secrets or files inside a worker or browser environment.

```sh
export BRAIN_DATABASE_HOST_COMMAND=1
brain database-credential-execute PROJECT_ID records.list /private/bearer request.json
```

The bearer file must be a regular, non-symlink file without group/other permissions, in a trusted directory. A request may be at most 256 KiB and must not contain project identity. The project is selected independently by the host. Supported operations are `records.get`, `records.list`, `records.aggregate`, `records.insert`, `records.update`, and `records.delete`. The current installed database route, readiness, table resource grant, explicit host access rule, feature gate, durable credential scope and reviewed server-only row policy are independently checked. The broker executes the fixed SQL compiler; no plugin worker is started and there is no public HTTP endpoint. Output is authorized application data and must be protected accordingly. A write must supply an idempotency key; retry uncertain delivery only with the original request/key and generation. This adapter shares the existing SQLite policy authority and is not a remote credential service or a replacement for distributed PostgreSQL-backed policy.


Ordinary PostgreSQL record commands now also reserve the shared SQLite policy writer during their SQL transaction. They compare the local and durable project installation/readiness snapshots and recheck current admission after acquiring the reservation, preventing a second host sharing the same SQLite file from superseding a grant, publication gate or session during the database commit. This conservative bridge serializes SQLite writers while native record operations commit. It does not cover cross-store watch mutations, independent SQLite files, or provide a fully distributed PostgreSQL permission authority.

### Shared policy reservation for watch commands

Authenticated watch open, poll and close reuse the shared SQLite policy writer reservation inside native publication validation. Watch allocation, polling and cancellation use the reserved transaction directly; allocation or cancellation is committed only after the PostgreSQL read-only scope validation and final authorization succeed. This rejects an already-stale local installation and serializes watch state with shared lifecycle and session writers. It does not fence the independent observation handoff, eliminate cross-store lock ordering or replace the required PostgreSQL policy authority. Production gates remain unchanged.

### Shared policy reservation for native observation delivery

The host relay now reserves shared durable policy before PostgreSQL claims, renewals and acknowledgments, rechecking authorization under each reservation. Recipient selection, watch revision rotation, queue insertion and deduplication receipts commit in the same reserved SQLite transaction while the native lease and publication are locked. Watch commands take the reservation before entering PostgreSQL as well. A revoked or stale host cannot consume another delivery attempt or commit a newly unauthorized handoff. A failed native acknowledgment after durable handoff is recovered with the existing receipt. The SQLite single-writer bridge is not independent-host PostgreSQL authority; terminal receipt reclamation and production release gates remain separate work.

### Fenced terminal receipt reclamation

Terminal receipt reclamation now follows the policy-reservation-before-PostgreSQL order. Candidates are rechecked under the writer reservation, and deletion or retry deferral commits only after native terminal identity validation and current authorization. A failed receipt deletion rolls back without undoing an already-acknowledged native event; later maintenance retries reclamation without rotating watch revisions or replaying effects. Historical receipts without source identity remain retained. This completes the lock-order change for the SQLite relay bridge, not the PostgreSQL authority migration.

### Durable host observer policy checks

Generic durable host publication now selects and enqueues recipients under the shared policy reservation. Durable queued observer admission and post-worker authorization compare the local and persisted project policy snapshots. A stale host leaves the queue entry and attempt count intact for a current host rather than treating stale policy as a permanent denial. Successful observer receipts and queue removal commit under the shared SQLite policy writer, rechecking source and recipient authorization inside that reservation. This does not hold a writer during worker execution, provide an atomic fence for arbitrary observer-specific effects, or implement cross-host queue leases. Those remain separate release requirements.

### PostgreSQL project policy authority foundation

Offline project reprovisioning installs a host-only singleton policy document in each project schema. Its opaque revision is replaced with compare-and-swap; initialization is explicit, never a fallback from missing state. The restricted runtime role can access it only under the reserved system policy principal. A host transaction can pin the expected project revision, read and lock the current policy with FOR SHARE, restore the original application actor, and authorize both before work and before commit. Concurrent policy updates serialize against that row without blocking unrelated projects. The broker remains responsible for semantic lifecycle, grant and session validation. This is a dormant storage and transaction primitive: existing SQLite registry, access-rule and session state are not yet imported or switched to PostgreSQL. Do not enable release gates until the complete migration, runtime integration and recovery acceptance are verified.

### Offline project policy seed

After stopping every legacy writer, verifying backups and reprovisioning the project, initialize the PostgreSQL policy snapshot from the original SQLite file:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-policy-seed PROJECT_ID --confirm
```

Use the existing explicit `PROJECTS_FILE` and secret-managed restricted `BRAIN_DATABASE_DSN`. The source is opened read-only; a single SQLite transaction captures the named project's active status, lifecycle, readiness, installation/resource grants and all access rules (including denies and revoked records). A fresh source comparison at PostgreSQL admission and commit rejects changed input. The output contains only project identity, policy revision, canonical SHA-256, active status, counts and whether an identical existing revision was reused. No configuration or rule document is printed. A conflicting destination is never overwritten. Inactive projects remain inactive. Retain the source and freeze writers until verified cutover; the seed does not switch the runtime, migrate sessions, or enable any production gate.

### PostgreSQL-authoritative host credential execution

The trusted local credential command can explicitly select the seeded PostgreSQL authority with `BRAIN_DATABASE_POLICY_AUTHORITY=postgres`. This path reads the project policy from PostgreSQL, uses the discovered manifests and the existing broker, and does not open `PROJECTS_FILE` or start workers. Both credential authentication and the compiled operation pin the same project policy revision inside their native transactions; a changed revision denies admission or receipt replay. Current resource grants, deny-overrides access rules, publication gates, credential scope and native row policies remain independent requirements. Missing or inactive policy fails closed; no SQLite fallback occurs. The default legacy path is unchanged. This is a staged host-only integration, not the general runtime cutover: authoritative online policy management, user sessions, watches and other runtime paths still require migration and production acceptance. Freeze legacy writers and do not use this mode in production until coordinated cutover is verified.

### Durable project policy revision audit

Reprovision projects offline to install the owner-controlled policy audit trigger. Each successful initialization or replacement records only the revision, predecessor, action and database timestamp in the same transaction. Failed authorization, failed CAS and rolled-back operations leave no successful change event. The runtime and direct-writer roles cannot insert, change, delete or read audit rows; the trigger rejects same-revision changes and reuse of any recorded revision. An existing unaudited snapshot is recorded as a baseline on its first subsequent replacement; its original creation time is not inferred, and historical pre-upgrade changes cannot be reconstructed.

Read bounded, project-scoped revision metadata using the existing offline migration connection (including inactive projects):

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-policy-audit PROJECT_ID 0 100
```

Continue with the returned decimal-string cursor. No policy documents, grant details, configuration or credential secrets are exposed. This records durable revision transitions, not individual operator identity or full policy-management semantics; those require the trusted management boundary. Production gates remain unchanged.

### PostgreSQL Access Management model adapter

The trusted host adapter for the existing manifest-declared Access Management rule list, read, create and revoke operations now uses the authoritative PostgreSQL policy document. It requires a host-bound authenticated operator and an independent admission/commit authorization guard. Reads are revision-fenced; writes require the reviewed policy revision, and revocation also requires the reviewed rule revision. The existing target-route, capability, resource, lifecycle and provider validation rules remain in force. Independent hosts observe committed changes without a shared SQLite file, and receipt replay rechecks current rules. No alternate public endpoint or runtime cutover is enabled by this adapter. Online operator transport integration and durable actor-attributed management audit remain separate acceptance work.

### PostgreSQL authoritative lifecycle restrictions

The existing trusted operator lifecycle service can now invoke revision-checked PostgreSQL policy restrictions for capability revocation, immediate stop and project deactivation, and invoke the existing Access Management model adapter with an authenticated operator. The independent operator guard is evaluated at admission and before commit. Restriction changes reuse existing registry lifecycle semantics on a request-local catalog view, and commit only by comparing the reviewed durable revision. The existing policy revision audit records successful changes atomically. They cannot enable a project or publication gate, and do not mutate SQLite or stop unrelated legacy processes. These are service-layer adapters for coordinated cutover; no public management route or default runtime authority change is enabled. Operator sessions are still local and require distributed persistence and fencing before multi-host production acceptance.

### PostgreSQL declared-model persistence

Offline reprovisioning installs the native project-local model table with separate host-only row scope for each plugin and declared model. The explicit trusted operator adapter reuses the existing manifest model validation, CRUD/transition semantics, schema version checks and revision CAS for PostgreSQL, holding the authoritative policy revision through the effect and commit. PostgreSQL RLS denies ordinary application actors and direct writers; the host never supplies raw SQL to workers. The existing Access Management rules stay in the authoritative policy document, not a duplicated model table. Existing SQLite model records are not automatically imported, and mismatched schema versions fail closed. Keep the explicit adapter staged until offline model import, reviewed schema migration, all actor paths and runtime cutover are verified.

### Offline declared-model seed and native admission marker

Freeze legacy writers and verify backups. After seeding the project policy and reprovisioning the project, import each installed declared model using its discovered manifest and the reviewed policy revision:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-model-seed PROJECT_ID POLICY_REVISION PLUGIN_ID VERSION MODEL --confirm
```

The read-only SQLite source is checked against the installed manifest and read in deterministic record order. The import preserves record IDs, field values, states and revisions; it compares canonical SHA-256 and exact record count before and after import, and checks the source again at admission and commit. An empty model also requires an explicit completion marker. The marker and rows commit atomically, and native model commands fail closed when it is absent or has a different schema version. Repeated imports only succeed when source and current destination still match; a changed destination is not overwritten. The bounded seed supports at most 4,096 records and 8 MiB of canonical data per model. Larger models, reviewed version transitions and general runtime cutover require additional migration work. Production gates remain unchanged.

### PostgreSQL-authoritative operator and public database routes

The staged trusted host adapter resolves the existing database manifest route against the authoritative PostgreSQL policy, selects only the exact bound installation worker (including the existing scheduled execution handle), and retains the TypeScript approval and host SQL compiler. The proposed effect, receipt replay and final authorization run under the same pinned policy revision; a policy change during worker execution denies the effect. Operator routes retain their structured command and child authorization checks; anonymous public reads retain publication gates and native row policies. Authenticated user and watch routes are deliberately excluded until session and delivery authority is migrated. The adapter has no default HTTP registration or SQLite fallback; coordinated runtime cutover remains required.

### PostgreSQL access-session authority foundation

Offline reprovisioning installs host-only project-local account status and access-session digest tables. Explicit snapshot seeding compares exact account and session metadata, commits an initialization marker atomically and refuses to restore changed or revoked authority. Session authentication returns a host-private binding; a native effect must pin both its project policy revision and the same user session. PostgreSQL locks the account before the session, restores the original user actor before application SQL, and checks expiry again before commit. Account-wide revocation and suspension acquire the same locks and cannot cross an admitted effect. Raw tokens and password hashes are not stored by this primitive. It is not yet a complete auth-plugin adapter: legacy projection import, session issuance/refresh, user route integration and transport acceptance remain necessary.

### PostgreSQL-authenticated published record routes

The staged session entry point derives the user from the PostgreSQL access-session digest, verifies the current Auth identity grant and resolves the existing user database route. The session binding never enters serialized worker input; the existing TypeScript approval and owner-aware compiler are reused. The application transaction pins the same policy revision and account/session rows, rechecking expiration before commit. Revocation between worker approval and commit denies reads, writes and receipt replay. Watches and legacy session issuance/refresh remain outside this staged adapter; no public route switch or production gate is enabled.

### Offline access-session authority migration

Freeze legacy writers, retain the original SQLite file and verify backups. After project policy seeding and reprovisioning, import the existing access-session authority with:

```sh
export BRAIN_DATABASE_MIGRATION_OFFLINE=1
brain database-migration-session-seed PROJECT_ID POLICY_REVISION --confirm
```

The read-only source projection validates exact project identity, account suspension, registered and guest usernames, access-session digest keys and expiry. Foreign project records are excluded; malformed records and orphaned registered sessions are rejected. The import compares its deterministic projection at admission and commit, and atomically initializes native session metadata. Repeat imports compare the actual destination and cannot restore a revoked session. Only counts, checksum and reuse status are reported. This bounded migration supports 4,096 accounts and 4,096 access sessions per project; password hashes and refresh credentials are not migrated here. Session issuance/refresh, large-scale imports and production cutover remain separate acceptance requirements.

### Native access-session restrictions and durable audit

The existing Auth operator manifest operations for session revocation and account suspension have a staged trusted native restriction adapter. It validates the exact Auth resource and operator policy, requires the reviewed revision, and rechecks the authenticated operator before commit. The native transaction records a single append-only audit event with the operator, username, policy revision, restriction and affected access-session count. The event and restriction roll back together. The runtime cannot read or modify the audit journal; offline review uses the schema-owner migration connection:

```sh
brain database-migration-session-audit PROJECT_ID AFTER LIMIT
```

No tokens, digests, hashes or refresh credentials enter audit output. These restrictions apply only to the initialized PostgreSQL access-session authority; legacy issuance and refresh must remain frozen. No Auth observation or public management transport is switched to the staged adapter until durable delivery and full auth cutover are verified.

### Composite constraints and restricted cascades

Guided table creation and forward migrations now support composite foreign keys (`add_foreign_key`), column-to-column and compound `AND`/`OR` check constraints, and restricted referential actions (`no_action`, `restrict`, `cascade`, `set_null`, `set_default`). Mutating actions validate nullable/default requirements, reject immutable `id` updates and self-referential cascades, verify target column types and exact composite unique-key coverage, and enforce acyclic cascade graphs bounded to depth 4. Operator schema inspection (`tables.describe`) projects `on_delete` and `on_update` metadata. At write execution and commit, the host resolves transitive cascade targets from PostgreSQL catalog constraints, inspects every affected child table, and enforces operator/server-credential authorization on every cascaded child table before committing atomically.

### Authorized relationship traversal and relationship-aware owner writes

`ReadExposure` supports owner-reviewed `relationships` metadata bound into the policy SHA-256 digest and verified against PostgreSQL foreign keys and target exposures. Bounded relationship traversal (`include`, up to 4 relationships, 25 rows per relation, 200 total nested rows, 200 KiB response ceiling) requires independent host authorization on every target table at admission and commit and executes under PostgreSQL RLS. Owner-write safety permits owner-scoped unique keys (composite with `owner_column` on readable columns), reviewed outgoing foreign keys backed by relationship-aware `WITH CHECK` RLS predicates and normalized conflict responses (preventing hidden-parent existence oracles), and owner-bound incoming foreign keys, while continuing to fail closed on unreviewed keys, hidden columns, or cross-owner cascades.

### Restricted destructive and type-change migrations

Destructive steps (`drop_column`, `drop_index`, `drop_constraint`, `drop_table`, `rename_table`) and allowlisted `alter_column_type` conversions are segregated from ordinary forward migrations. Execution requires explicit operator confirmation, recent operator authentication (`operator.Store.RequireRecentAuth`, default 15-minute window, refreshable via `ReauthenticateSession`), a fresh project-scoped backup attestation (`BackupPrerequisite`), prior table exposure suspension (`SuspendTableExposure`, which fails closed on all published/server policies), and catalog dependency validation (`CheckMigrationDependencies`). Suspension can be rolled back cleanly before destructive DDL (`RollbackSuspendedExposure`), remains active after DDL, and requires an explicitly reviewed post-migration `RepublishSuspendedTable` step. Every suspend, apply, rejection, rollback, and republish transition is recorded in the owner-only `_brain_schema_audit` table (`ReviewMigrationAudit`).

### Realtime database WebSocket watches and cross-host watch store

Database watches now support `public`, `authenticated`, and `owner` modes across both HTTP polling (`open`, `poll`, `renew`, `close`) and the shared WebSocket gateway (`POST /{project}/ws` -> `GET /{project}/ws`) with dedicated subscription capacity slots isolated from gameplay sockets. Each database watch socket subscribes to local wakeups before opening or resuming its durable watch (guaranteeing subscribe-before-fetch ordering), delivers invalidations through a bounded `WebSocketSendQueue` (evicting slow consumers), enforces `HeartbeatTracker` liveness and control-frame rate limits, handles `ack`/`renew`/`ping`/`unsubscribe` control frames, signals `resnapshot` on expiry or schema drift, and terminates promptly on session revocation, account suspension, or policy/grant changes. Project provisioning also installs `_brain_database_watches` for PostgreSQL-backed cross-host watch state (`OpenDatabaseWatch`, `PollDatabaseWatch`, `RenewDatabaseWatch`, `CloseDatabaseWatch`, `RotateDatabaseWatchesForChange`).

### Server-credential batch/transaction execution, online management, and pool isolation

Server-credential execution (`WriteCompiledServerCredentialBatchCommand` and `Registry.ExecuteServerCredentialCommand` / `ExecutePostgresServerCredentialCommand`) now supports `records.upsert`, `records.bulk_insert`, `records.bulk_update`, `records.bulk_delete`, and `records.transaction` under one durable credential fence, per-table exposure/cascade checks, and generation-bound idempotency receipts. Trusted online operator management (`internal/admin/postgres_credentials.go`) enforces recent operator authentication and explicit confirmation for credential issuance, rotation, revocation, and receipt reclamation. `app.ServerCredentialHandler` provides a dedicated `POST /{project}/_server/database/{kind}` boundary with `Cache-Control: no-store`, strict project-context selection, and zero credential disclosure to workers, clients, or logs. Single-connection (`MaxOpen: 1`) pool tests verify zero `brain.*` GUC or role leakage across all principal types and rolled-back transactions.

### Multi-host PostgreSQL observation handoff, external workers, model migration, and sandboxed extensions

- **Multi-host observation handoff and drain**: `Registry.HandoffPostgresDatabaseChanges` and `Registry.DrainPostgresObservations` coordinate committed `_brain_outbox` handoff, `_brain_database_watches` rotation, `_brain_observation_queue` delivery (`FOR UPDATE SKIP LOCKED`), recursion rejection, policy-revocation fencing, and local WebSocket wakeups across independent hosts under `WithPinnedProjectPolicy`. `Store.ReclaimObservationState`, `Store.ListDeadLetterObservations`, and `Store.RequeueDeadLetterObservation` manage retention and dead-letter recovery.
- **Credential-bound external workers**: `plugin.ExternalHTTPWorker` authenticates via HMAC-signed `Handshake` (`Protocol|ProjectID|PluginID|Version|ServiceID`), enforces HTTPS/loopback endpoints and 256 KiB response caps, and binds invocations to single-use `Broker` credentials verified at commit.
- **Declared-model version migration & effectful plugin calls**: `Store.MigrateProjectModelVersion` performs atomic N->N+1 record and `_brain_model_seed` updates under an exclusive model advisory lock and pinned project policy. `PluginCall.Effectful` permits authorized storage/model dependency calls under dual-installation admission and commit fencing with a hard call-depth cap (`maxPluginCallDepth = 2`).
- **Sandboxed UI extensions & deployment-plugin isolation**: `AdminCustomView` and `ValidateCustomViewBridgeAction` forbid combining `allow-scripts` with `allow-same-origin` or `allow-top-navigation`, block host-origin reuse and credential/sensitive keys in postMessage payloads, and enforce trusted operator confirmations. `ValidateDeploymentScope` and `AuthorizeDeploymentHook` prevent deployment-scoped plugins from installing into project runtimes or accessing host database, operator, GitHub, or Docker credentials.

### Durable function triggers, lease-bound effects, and workflows

- **PostgreSQL trigger & publication storage**: Project provisioning installs RLS-forced `_brain_function_publications`, `_brain_function_schedules`, `_brain_record_triggers`, and `_brain_function_jobs` tables. `ParseUTCCron` and `Store.ClaimDueFunctionSchedules` evaluate 5-field UTC cron schedules under `FOR UPDATE SKIP LOCKED`, coalescing missed windows into one idempotent job while atomically advancing `next_run_at`. `admin.MigrateLegacyFunctionsToPostgres` imports pinned published versions from legacy `.local/function-drafts.json` idempotently without replaying historical outbox rows.
- **Filtered record-change triggers & async recursion suppression**: `_brain_capture_scoped_v1` records `async_source` (derived strictly from transaction-local `brain.async_function_origin`, reset on every pooled transaction start) and bounded `trigger_fields` on `_brain_outbox`. `database.MatchAndEnqueueRecordTriggers` (invoked during `Registry.HandoffPostgresDatabaseChanges`) enforces allowlisted column-equality filters and `MaxTriggerFanout` for normal writes while suppressing recursive record-change triggers on asynchronous trigger/workflow writes—keeping `_brain_database_watches` invalidation and realtime subscription delivery active for async writes.
- **Lease-bound atomic effects & multi-host dispatch**: `Store.CommitFunctionJobWithDatabaseEffects` locks the leased `_brain_function_jobs` row (`FOR UPDATE`), sets `brain.async_function_origin = '1'`, executes staged validated database commands, and marks the job `completed` in a single transaction pinned to `_brain_project_policy` (rolling back both writes and completion on lease expiry or policy revocation). `Registry.DispatchPostgresFunctionJobs` and `Registry.RunPostgresMaintenanceTick` coordinate schedule claiming, job dispatch, dead-letter fencing, and retention reclaim across hosts, while `execution.FunctionHostCallAllowed` admits project-scoped `functions.trigger` and `functions.workflow` callers reusing published-function host calls.
- **Durable workflows, approvals, and deterministic replay**: Provisioning installs `_brain_workflows`, `_brain_workflow_runs`, `_brain_workflow_steps`, and `_brain_workflow_approvals`. `Registry.AdvancePostgresWorkflowRun` and `Store.DecideWorkflowApproval` enforce an idempotent step ledger (skipping already-completed steps on replay), distinct `requester != approver` operator confirmations, and pinned policy rechecks before resuming.
