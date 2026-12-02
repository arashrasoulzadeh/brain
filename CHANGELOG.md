# Changelog

Automatically generated from commits on main.

## Unreleased
- `15b56641` — 2026-12-02 14:50:57 +0330 — test(database): exercise native command pagination and typed validation failures
  Files: tests/database/postgres_test.go
- `e3947d07` — 2026-12-02 14:49:43 +0330 — fix(database): return outbox claims in deterministic sequence order
  Files: internal/database/outbox.go,tests/database/outbox_order_postgres_test.go tests/database/postgres_test.go
- `7b363d37` — 2026-12-02 14:49:00 +0330 — fix(ci): restore Go formatting and record verified observation rollback
  Files: tests/database/batch_test.go,tests/plugin/database_published_function_postgres_test.go todo.md
- `4db16340` — 2026-12-02 10:34:30 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `02db1df4` — 2026-12-02 13:57:36 +0330 — fix(database): align observation lease key validation and test rollback fences
  Files: internal/database/observation_claims.go,internal/database/observation_handoff.go tests/database/observation_claims_postgres_test.go,tests/database/observation_lease_test.go
- `430df261` — 2026-12-02 13:55:57 +0330 — fix(database): preserve deterministic observation claim batch order
  Files: internal/database/observation_claims.go,tests/database/observation_claims_postgres_test.go
- `55131223` — 2026-12-02 10:24:45 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `8b66ed6f` — 2026-12-02 13:48:47 +0330 — fix(database): reject duplicate JSON members before command canonicalization
  Files: docs/plugin-guides/database.md,internal/database/command.go internal/database/command_json.go,tests/database/command_test.go
- `a413248e` — 2026-12-02 13:42:46 +0330 — test(database): verify transaction response budget rollback and missing table fences
  Files: tests/database/postgres_test.go
- `6590d739` — 2026-12-02 13:41:27 +0330 — test(database): cover command validation and trusted project metadata boundaries
  Files: tests/database/command_test.go
- `81c5c0c0` — 2026-12-02 13:38:32 +0330 — test(database): exercise combined transaction budgets and malformed child commands
  Files: tests/database/batch_test.go
- `1a899a5f` — 2026-12-02 13:37:27 +0330 — test(database): assert atomic receipt rollback and deny revoked actor replay
  Files: tests/plugin/database_published_function_postgres_test.go
- `8787c3f0` — 2026-12-02 13:36:12 +0330 — test(database): recheck persisted actor revocations after dispatch
  Files: tests/plugin/database_function_transaction_test.go
- `081267f2` — 2026-12-02 10:03:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2efd6569` — 2026-12-02 13:33:25 +0330 — test(database): distinguish final SQL guard from invocation-context authorization
  Files: tests/plugin/database_published_function_postgres_test.go
- `6bd50c95` — 2026-12-02 13:32:38 +0330 — test(database): prove final authorization rollback and receipt retry in PostgreSQL
  Files: tests/plugin/database_published_function_postgres_test.go
- `6be04554` — 2026-12-02 13:32:18 +0330 — test(database): reject multi-table scope gaps and post-worker child revocation
  Files: tests/plugin/database_function_transaction_test.go
- `891e770a` — 2026-12-02 10:01:29 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `3d14e997` — 2026-12-02 13:30:54 +0330 — test(database): reject missing actor policies and forged transaction approvals
  Files: tests/plugin/database_function_transaction_test.go
- `4c8f0a22` — 2026-12-02 13:29:32 +0330 — test(database): reject canceled, malformed and parent-denied function transactions
  Files: tests/plugin/database_function_transaction_test.go
- `c57dba1c` — 2026-12-02 13:26:18 +0330 — test(database): enforce function transaction size limit after retry-key binding
  Files: tests/database/function_transaction_test.go
- `7fcf200d` — 2026-12-02 09:55:53 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9f249366` — 2026-12-02 13:23:54 +0330 — test(database): verify operator draft commit and replay recheck saved permissions and revision
  Files: tests/plugin/database_published_function_postgres_test.go
- `d5b3f968` — 2026-12-02 13:23:01 +0330 — style(tests): format PostgreSQL observation rollback fixture
  Files: tests/database/observation_claims_postgres_test.go
- `c4926301` — 2026-12-02 09:52:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `bb94fb2c` — 2026-12-02 13:21:52 +0330 — test(database): verify permanent observation failure rollback and replay fencing in PostgreSQL
  Files: tests/database/observation_claims_postgres_test.go
- `48191850` — 2026-12-02 09:50:08 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e63eb9ed` — 2026-12-02 13:19:53 +0330 — docs(todo): consolidate remaining feature, verification and release checklists
  Files: todo.md
- `f8c6d8a3` — 2026-12-02 09:44:58 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e8034608` — 2026-12-02 13:14:45 +0330 — test(admin): exercise dialog cancellation, settings confirmation and file controls
  Files: tests/admin-ui/dialog-file-config.test.mjs
- `02ad6f56` — 2026-12-02 09:31:45 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a0f61464` — 2026-12-02 13:01:33 +0330 — test(admin): verify project navigation state isolation and file proxy boundaries
  Files: tests/admin-ui/dom-harness.mjs,tests/admin-ui/file-proxy.test.mjs tests/admin-ui/project-boundaries.test.mjs
- `e8ec4be7` — 2026-12-02 09:24:24 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `90880340` — 2026-12-02 12:54:10 +0330 — test(plugins): cover account pagination, invocation failures and subscription capacity
  Files: tests/coverage/final-plugin-boundaries.test.ts
- `9eaed82a` — 2026-12-02 08:44:53 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f14002ac` — 2026-12-02 12:11:31 +0330 — test(relay): synchronize shutdown with admitted pending request
  Files: tests/coverage/backend-relay.test.ts
- `7b27d0f7` — 2026-12-02 12:11:15 +0330 — test(tooling): exercise relay request limits and shutdown; fix fixture lint
  Files: tests/coverage/backend-relay.test.ts,tests/coverage/tooling.test.ts
- `13f8e80e` — 2026-12-02 08:17:02 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `169a2a73` — 2026-12-02 11:43:37 +0330 — test(tooling): cover worker dispatch boundaries and portable formatter failures
  Files: scripts/format-typescript.mjs,tests/coverage/tooling.test.ts tests/coverage/typescript-worker-boundaries.test.ts
- `de9d4597` — 2026-12-02 08:12:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b38f68e4` — 2026-12-02 11:41:12 +0330 — test(plugins): cover invitation recovery and IPv6 transport checks
  Files: plugins/files/routes.ts,tests/coverage/invite-https-boundaries.test.ts
- `76bccaf9` — 2026-12-02 11:39:34 +0330 — test(plugins): cover durable auth and dashboard page validation
  Files: tests/auth/durable-dispatch.test.ts,tests/coverage/dashboard-page-edges.test.ts
- `1c1bdd98` — 2026-12-02 11:38:48 +0330 — test(plugins): apply pending matchmaking, subscriptions and table boundary coverage
  Files: tests/coverage/matchmaking-subscription-edges.test.ts,tests/coverage/subscription-table-route-edges.test.ts
- `7e1e5805` — 2026-12-02 11:38:27 +0330 — fix(tests): correct strict TypeScript conversion in stale version fixture
  Files: tests/coverage/function-validation-edges.test.ts
- `58235a78` — 2026-12-01 22:51:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0f455c1d` — 2026-12-02 02:20:51 +0330 — test(plugins): cover database intent and function validation boundaries
  Files: tests/coverage/function-validation-edges.test.ts,tests/database/plugin.test.ts
- `5228d38d` — 2026-12-01 22:46:01 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b1361097` — 2026-12-02 02:15:48 +0330 — test(files): cover upload metadata and streaming boundaries; fix test title lint
  Files: tests/coverage/file-upload-boundaries.test.ts,tests/rooms/matched-room.test.ts
- `a4005426` — 2026-12-01 22:01:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `224f06a5` — 2026-12-02 01:30:57 +0330 — test(plugins): cover dashboard authorization and function scheduling rejection paths
  Files: tests/coverage/dashboard-scheduling-edges.test.ts
