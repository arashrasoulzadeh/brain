# Changelog

Automatically generated from commits on main.

## Unreleased
- `954862fe` — 2026-12-12 16:47:03 +0330 — test: verify persisted session binding identity and expiry fences
  Files: tests/database/project_session_binding_postgres_test.go,tests/database/project_session_postgres_test.go
- `e2473aa2` — 2026-12-12 16:45:59 +0330 — test: cover persisted session authentication and revocation admission
  Files: tests/database/project_session_admission_test.go
- `85857a43` — 2026-12-12 12:35:46 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `fced5fa8` — 2026-12-12 16:02:05 +0330 — test: verify persisted policy pin rebinding and snapshot isolation
  Files: tests/database/project_policy_postgres_test.go
- `4db363ad` — 2026-12-12 16:01:29 +0330 — test: cover persisted project policy admission and pin binding
  Files: tests/database/project_policy_admission_test.go
- `cb6b0923` — 2026-12-12 12:19:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5cce58a0` — 2026-12-12 15:49:32 +0330 — docs: record workflow result fencing and PostgreSQL renewal verification [skip ci]
  Files: todo.md
- `4fe2ec08` — 2026-12-12 15:49:02 +0330 — fix: withhold workflow definitions on transaction failure
  Files: internal/database/workflows.go,tests/database/durable_functions_workflows_postgres_test.go
- `2d95f6cd` — 2026-12-12 12:09:00 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f87bbc32` — 2026-12-12 15:36:07 +0330 — docs: record function job completion and transaction result fencing [skip ci]
  Files: todo.md
- `823cc563` — 2026-12-12 15:35:33 +0330 — fix: withhold function transaction results on authorization failure
  Files: internal/database/function_triggers.go,tests/database/durable_functions_workflows_postgres_test.go
- `77f716f4` — 2026-12-12 12:05:21 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0dda9e01` — 2026-12-12 15:33:21 +0330 — fix: fence function job completion and discard rolled-back claims
  Files: internal/database/function_triggers.go,tests/database/durable_functions_workflows_postgres_test.go tests/database/function_job_renewal_test.go
- `52c5392a` — 2026-12-12 11:59:30 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `774f803b` — 2026-12-12 15:27:35 +0330 — docs: record function renewal fencing and identity coverage [skip ci]
  Files: todo.md
- `325104bc` — 2026-12-12 15:26:54 +0330 — fix: fence function job lease renewal through commit authorization
  Files: internal/database/function_triggers.go,tests/database/durable_functions_workflows_postgres_test.go tests/database/function_job_renewal_test.go,tests/database/postgres_test.go
- `dc8506ef` — 2026-12-12 11:54:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f0cf8e4a` — 2026-12-12 15:23:02 +0330 — docs: record namespace constraint regression and configuration CI [skip ci]
  Files: todo.md
- `cdcb678b` — 2026-12-12 15:22:18 +0330 — test: cover SQLite namespace constraint failure recovery
  Files: tests/project/sqlite_namespace_constraint_test.go
- `be025491` — 2026-12-12 11:48:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `12faa64c` — 2026-12-12 15:13:48 +0330 — docs: record invalid identity regression and atomic write verification [skip ci]
  Files: todo.md
- `22f3422d` — 2026-12-12 15:13:32 +0330 — test: reject invalid persisted project identities at URL boundary
  Files: tests/project/sqlite_invalid_identity_test.go
- `35fc280c` — 2026-12-12 15:12:26 +0330 — docs: record concurrent configuration correction and latest coverage [skip ci]
  Files: todo.md
- `69c130cd` — 2026-12-12 11:42:05 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9b8bf1b7` — 2026-12-12 15:11:48 +0330 — fix: preserve omitted fields across concurrent SQLite configuration
  Files: internal/project/project_namespace.go,tests/project/sqlite_configuration_merge_test.go
- `e497a709` — 2026-12-12 15:08:43 +0330 — docs: record atomic namespace writes and initialization verification [skip ci]
  Files: todo.md
- `23e655f6` — 2026-12-12 11:38:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `de55b4d9` — 2026-12-12 15:08:04 +0330 — fix: make SQLite namespace collision checks atomic with writes
  Files: internal/project/project_namespace.go,tests/project/sqlite_namespace_write_test.go
- `17f47dee` — 2026-12-12 11:36:43 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d2ed33a7` — 2026-12-12 15:05:15 +0330 — docs: record namespace isolation fix and latest project coverage [skip ci]
  Files: todo.md
- `b4c5b3da` — 2026-12-12 15:03:47 +0330 — fix: deny ambiguous project namespace resolution
  Files: internal/project/project.go,internal/project/project_namespace.go tests/project/ambiguous_namespace_test.go,tests/project/sqlite_ambiguous_namespace_test.go
- `a6fa1778` — 2026-12-12 11:28:51 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `477cb874` — 2026-12-12 14:58:13 +0330 — test: cover SQLite project initialization failures and repair
  Files: tests/project/sqlite_initialization_test.go
- `e77bf459` — 2026-12-12 14:55:34 +0330 — docs: record project coverage and SQLite corruption regression [skip ci]
  Files: todo.md
- `bd4c6355` — 2026-12-12 11:25:26 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0c014bee` — 2026-12-12 14:54:33 +0330 — test: cover SQLite project corruption and closed-store boundaries
  Files: tests/project/sqlite_corruption_test.go
- `50227683` — 2026-12-12 14:52:13 +0330 — docs: record persistence encoding regression and SQLite test result [skip ci]
  Files: todo.md
- `efdab3f1` — 2026-12-12 11:21:19 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `25a9d6b8` — 2026-12-12 14:49:29 +0330 — test: cover project persistence encoding failure and denied activation
  Files: tests/project/persistence_encoding_failure_test.go
- `2d9f16a7` — 2026-12-12 11:16:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `dd6fb6dd` — 2026-12-12 14:45:37 +0330 — docs: record SQLite verification and namespace regression [skip ci]
  Files: todo.md
- `46a7a2eb` — 2026-12-12 14:44:47 +0330 — test: cover default project namespace isolation and persistence
  Files: tests/project/default_namespace_test.go
- `3b09d607` — 2026-12-12 11:12:33 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ea849018` — 2026-12-12 14:40:13 +0330 — docs: record database verification and SQLite contention correction [skip ci]
  Files: todo.md
- `54c5970c` — 2026-12-12 14:39:23 +0330 — fix(storage): serialize direct SQLite appends per handle
  Files: internal/plugin/sqlite_storage.go
- `530efd23` — 2026-12-12 11:04:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `3cc3b819` — 2026-12-12 14:34:31 +0330 — fix(database): reject unsupported credential relationship reads
  Files: internal/database/server_credential_command.go,tests/database/server_credential_command_test.go
- `fe6a691e` — 2026-12-12 14:32:34 +0330 — docs: record relationship JSON correction and CI evidence [skip ci]
  Files: todo.md
- `972b74a5` — 2026-12-12 11:01:39 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `67ec15f3` — 2026-12-12 14:31:25 +0330 — fix(database): reject ambiguous relationship include JSON members
  Files: internal/database/command_json.go,tests/database/relationship_include_json_test.go
