# Relational Database

Opt-in native PostgreSQL storage for managed project tables. See the [manifest](../../plugins/database/plugin.yaml) and [database rollout guide](../database-redesign.md).

## Developer

The current release candidate accepts operator-authenticated structured commands only. Each record command uses a table resource. Native records have UUID IDs, timestamps and a string-encoded bigint version. Updates and deletes require the current version. Every mutation requires an idempotency key scoped to actor, operation and table. Bigint and decimal inputs are strings; integer inputs are JSON numbers. No raw SQL or client-supplied project identity is accepted. Record lists support bounded nested AND/OR filters, typed comparison/membership/range/text predicates and composite keyset pagination. The operator-only manifest includes bounded aggregates and homogeneous bulk writes. Refer to the rollout guide for wire formats, explicit limits and remaining verification gates.

## Administrator

Provision the project namespace and managed tables with the trusted migration connection before enabling the plugin. PostgreSQL 16+ role membership checks run on transaction admission and commit. Guided table creation supports composite and unique indexes, unique constraints and same-project foreign keys. The manifest-driven Relational Database page provides schema inspection, record commands and change-history queries. Keep the legacy Tables plugin enabled until snapshot data is migrated and verified. Do not treat this candidate as a replacement for existing storage until PostgreSQL integration and release gates pass.
