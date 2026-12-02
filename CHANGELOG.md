# Changelog

Automatically generated from commits on main.

## Unreleased
- `e0d574ac` — 2026-12-02 17:22:39 +0330 — feat(database): derive credential read footprints from the SQL compiler
  Files: internal/database/query.go,internal/database/server_credential_query.go tests/database/server_credential_query_test.go
- `91032aa7` — 2026-12-02 17:20:34 +0330 — feat(database): add host-only credential transaction fencing
  Files: internal/database/server_credential.go,internal/database/server_credential_fence.go tests/database/server_credential_fence_postgres_test.go,tests/database/server_credential_fence_test.go tests/database/server_credential_postgres_test.go
- `4150571c` — 2026-12-02 13:46:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `39b13256` — 2026-12-02 17:10:27 +0330 — fix(database): recheck durable credential reads after commit authorization
  Files: internal/database/server_credential.go,tests/database/server_credential_postgres_test.go
- `68066709` — 2026-12-02 17:08:35 +0330 — fix(database): reject unknown and case-aliased durable credential grant fields
  Files: internal/database/server_credential.go,tests/database/server_credential_postgres_test.go
- `a6add093` — 2026-12-02 17:05:20 +0330 — test(database): verify durable credential corruption and storage privilege failures
  Files: tests/database/server_credential_postgres_test.go
- `83a51752` — 2026-12-02 17:04:08 +0330 — fix(database): fence server credential admission against cancellation
  Files: internal/database/server_credential.go,tests/database/server_credential_admission_test.go
- `4cc1b8ea` — 2026-12-02 13:32:42 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d002639f` — 2026-12-02 17:01:27 +0330 — fix(execution): reject malformed UTF-8 host-call payloads
  Files: internal/execution/host_call.go,tests/execution/host_call_utf8_test.go
- `ea3983a3` — 2026-12-02 13:21:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `536c19fa` — 2026-12-02 16:46:18 +0330 — fix(execution): enforce one bounded host-call payload contract across transports
  Files: internal/admin/published_function_database.go,internal/execution/host_call.go internal/plugin/typescript_worker.go,internal/synapse/grpc_host_client.go internal/synapse/grpc_server.go,tests/execution/host_call_response_test.go
- `a7e44e6a` — 2026-12-02 16:43:36 +0330 — fix(functions): reject ambiguous persisted draft grants across invocation paths
  Files: internal/admin/function_database_intent.go,internal/admin/function_draft_lookup.go internal/admin/function_plugin_bridge.go,internal/admin/function_publication.go tests/plugin/function_read_bridge_test.go
- `a2adade2` — 2026-12-02 13:12:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5e5aeb68` — 2026-12-02 16:40:00 +0330 — fix(execution): enforce project binding in function host call guard
  Files: internal/execution/host_call.go,tests/execution/function_host_scope_test.go
- `d1220fb7` — 2026-12-02 16:37:52 +0330 — fix(execution): fence host call responses after cancellation
  Files: internal/execution/host_call.go,tests/execution/host_call_boundary_test.go
- `67a42c96` — 2026-12-02 13:07:24 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `25181650` — 2026-12-02 16:36:15 +0330 — fix(test): restore PostgreSQL regression compilation after import coverage change
  Files: tests/database/postgres_test.go
- `68355d1b` — 2026-12-02 12:39:14 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
