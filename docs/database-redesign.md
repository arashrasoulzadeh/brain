# Relational database release candidate

This branch introduces a separate, opt-in `database@0.1.0` plugin. It does not replace the legacy `tables` plugin or the platform's SQLite registry. The existing `RUNTIME_DSN` / `MIGRATION_DSN` rejection remains in place because platform storage is not yet PostgreSQL-backed.

## Deployment

Use a separate PostgreSQL database for application tables. Create a restricted host login with LOGIN, NOINHERIT, NOSUPERUSER, NOCREATEDB, NOCREATEROLE, NOREPLICATION, NOBYPASSRLS. Do not grant the host login schema-owner or migration permissions. Configure `BRAIN_DATABASE_DSN` in the host only (TLS verification required for remote production connections). Leave it unset to keep relational commands unavailable. The plugin fails closed rather than using SQLite or worker memory. The pool is limited to 16 connections and each transaction has a five-second deadline.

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

Provisioning creates project-specific schema and restricted owner/runtime/writer roles. Names are derived from fixed-width hashes so long and mixed-case project IDs cannot collide through PostgreSQL identifier truncation. The writer role is reserved; it has no direct table grants. The schema CLI creates UUID primary keys, record versions, timestamps, RLS and transactional capture triggers. It does not expose arbitrary SQL or destructive schema changes. The migration role must be authorized to create roles, create schemas and set the project owner role.

Install and enable the new plugin only after provisioning. Grant its capabilities and appropriate exact-resource access rules through existing operator controls. The new page is the manifest-driven Relational Database screen; the old Database alias remains bound to Tables.

## Native commands

All routes are operator-only. They use the normal project-first HTTP contract, with `/database` as the plugin mount. See the manifest for authoritative routes and capabilities. The worker approves a structured input; the trusted host independently decodes it and performs bounded parameterized operations only after admission and commit checks. No plugin receives database credentials, SQL connection handles, or arbitrary SQL access.

- Tables: list and describe managed tables.
- Records: get, list, insert, update, delete. List supports equality/inequality and null filters, projected readable fields, primary-key ordering and bounded keyset pagination. Mutations require an idempotency key and update/delete require a string-encoded positive version.
- Changes: list durable insert/update/delete metadata for a table. This is inspection/history, not a reliable consumer checkpoint; PostgreSQL sequences are not commit-order cursors.
- Bigint and decimal use lossless strings; UUID uses a string; binary uses base64. JSON values and result sets are bounded.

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

The implementation is a release candidate, not an automatic migration. Existing SQLite snapshots are untouched. Remaining work includes migration of existing rows with stable IDs and rollback; published user/server exposure and ownership policies; advanced guided schema migrations, indexes and relationships; verified schema/grant fingerprint drift detection; outbox leasing, retention, delivery to subscriptions/functions and old/new ownership scopes; a dedicated spreadsheet-like admin workspace; generated client SDK integration and compatibility; capacity measurement and production PostgreSQL deployment/restore rehearsal. Until these are verified, do not disable Tables or claim the database redesign complete.
