# Relational Database

Opt-in native PostgreSQL storage for managed project tables. See the [manifest](../../plugins/database/plugin.yaml) and [database rollout guide](../database-redesign.md).

## Developer

The current release candidate accepts operator-authenticated structured commands only. Each record command uses a table resource. Native records have UUID IDs, timestamps and a string-encoded bigint version. Updates and deletes require the current version. Every mutation requires an idempotency key scoped to actor, operation and table. Bigint and decimal inputs are strings; integer inputs are JSON numbers. No raw SQL or client-supplied project identity is accepted.

## Administrator

Provision the project namespace and managed tables with the trusted migration connection before enabling the plugin. The manifest-driven Relational Database page provides schema inspection, record commands and change-history queries. Keep the legacy Tables plugin enabled until snapshot data is migrated and verified. Do not treat this candidate as a replacement for existing storage until PostgreSQL integration and release gates pass.
