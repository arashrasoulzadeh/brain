# Changelog

Automatically generated from commits on main.

## Unreleased
- `67e5a2e9` — 2026-12-02 16:05:23 +0330 — fix(execution): reject symlinked runtime source parent directories
  Files: internal/execution/runtime_identity.go,tests/execution/runtime_identity_symlink_test.go
- `52fee53d` — 2026-12-02 16:02:53 +0330 — test(execution): verify function profile output size and envelope boundaries
  Files: tests/execution/function_profile_limits_test.go
- `ae4d63c7` — 2026-12-02 15:58:36 +0330 — fix(database): reject ambiguous nested legacy import data without advancing checkpoints
  Files: internal/database/import.go,internal/database/legacy_mapping.go tests/database/legacy_snapshot_postgres_test.go,tests/database/postgres_test.go todo.md
- `4c704ce9` — 2026-12-02 15:56:32 +0330 — test(database): verify server credential commit rollback and invalid scope boundaries
  Files: tests/database/server_credential_postgres_test.go
- `97104b53` — 2026-12-02 12:24:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0e30ca39` — 2026-12-02 15:54:23 +0330 — test(cli): verify read-only legacy inventory pagination and import admission
  Files: tests/cli/test_cli.py
- `27444f28` — 2026-12-02 12:23:34 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d01092ba` — 2026-12-02 15:53:28 +0330 — fix(cli): validate offline migration requests before opening privileged database pool
  Files: cmd/brain/database_migration.go,tests/cli/test_cli.py
- `a295b448` — 2026-12-02 15:52:38 +0330 — test(cli): exercise native database schema planning and offline admission boundaries
  Files: tests/cli/test_cli.py
- `d154f0be` — 2026-12-02 12:21:46 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b5c069b7` — 2026-12-02 15:50:40 +0330 — test(database): exercise delivery runner failure, cancellation and identity boundaries
  Files: tests/database/delivery_runner_test.go
- `e115dc21` — 2026-12-02 12:16:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `61a486fc` — 2026-12-02 15:45:25 +0330 — fix(database): reject ambiguous case aliases in typed command objects
  Files: docs/plugin-guides/database.md,internal/database/command_json.go tests/database/command_test.go
- `37ca890b` — 2026-12-02 15:44:13 +0330 — fix(database): reject malformed command UTF-8 and exercise handoff admission fences
  Files: docs/plugin-guides/database.md,internal/database/command.go tests/database/command_test.go,tests/database/outbox_admission_test.go
- `744c3ebd` — 2026-12-02 12:13:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5988feb8` — 2026-12-02 15:41:20 +0330 — test(database): verify scoped handoff and terminal receipt revocation checkpoints
  Files: tests/database/scoped_capture_postgres_test.go
- `72ec83f5` — 2026-12-02 15:40:12 +0330 — test(plugin): cover published function database admission and permission denial
  Files: tests/plugin/database_published_function_admission_test.go,todo.md
- `180a1c4b` — 2026-12-02 11:35:52 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f0d2fc23` — 2026-12-02 15:02:29 +0330 — test(database): fence final outbox retry and crash reaping with atomic capacity rollback
  Files: tests/database/outbox_final_attempt_postgres_test.go,tests/database/postgres_test.go
- `0d194cb1` — 2026-12-02 15:01:36 +0330 — fix(database): fail closed on missing claim authorization and test retention rollback
  Files: internal/database/outbox.go,tests/database/outbox_admission_test.go tests/database/postgres_test.go
- `b7fff249` — 2026-12-02 11:31:04 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `95a0af0a` — 2026-12-02 15:00:39 +0330 — docs: record verified combined native PostgreSQL and function runtime gate
  Files: todo.md
- `52c08b03` — 2026-12-02 11:24:01 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
