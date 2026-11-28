# Relational Database

Opt-in native PostgreSQL storage for managed project tables. See the [manifest](../../plugins/database/plugin.yaml) and [database rollout guide](../database-redesign.md).

## Developer

The release candidate accepts operator-authenticated structured commands. Separate public and user read routes are present but denied by default; keep `publishedReads` disabled until integration gates pass. Each record command uses a table resource. Native records have UUID IDs, timestamps and a string-encoded bigint version. Updates and deletes require the current version. Every mutation requires an idempotency key scoped to actor, operation and table. Bigint and decimal inputs are strings; integer inputs are JSON numbers. No raw SQL or client-supplied project identity is accepted. Record lists support bounded nested AND/OR filters, typed comparison/membership/range/text predicates and composite keyset pagination. The operator-only manifest includes bounded aggregates and homogeneous bulk writes. Refer to the rollout guide for wire formats, explicit limits and remaining verification gates. Public/authenticated/owner policies use native SELECT RLS plus reviewed projection, filter and sort allowlists at the host query boundary. They do not authorize client writes.

## Administrator

Provision the project namespace and managed tables with the trusted migration connection before enabling the plugin. PostgreSQL 16+ role membership checks run on transaction admission and commit. Guided table creation supports composite and unique indexes, unique constraints and same-project foreign keys. The manifest-driven Relational Database page provides schema inspection, record commands and change-history queries. Keep the legacy Tables plugin enabled until snapshot data is migrated and verified. Do not treat this candidate as a replacement for existing storage until PostgreSQL integration and release gates pass.

Published reads require a reviewed `read_exposure` migration, an exact table installation grant, the existing Access Management actor rule and (for authenticated reads) a live project session. Public policy and authenticated policy are intentionally separate. The owner value must be the full project-scoped auth user ID. Revoke the publication before incompatible schema changes. Production rollout remains blocked on PostgreSQL and full broker verification.

Owner publications may opt into separately reviewed insert/update/delete permissions via the migration's `writes` metadata. The user routes require the separate default-denied `publishedWrites` config, exact table grant, live session and matching actor rule. Clients may not set ownership, record identity on insert or managed metadata; versions and idempotency keys are mandatory for update/delete. Keep this gate disabled pending real PostgreSQL and full broker integration verification. Foreign-key and non-primary unique-key tables are not supported for owner writes yet.
