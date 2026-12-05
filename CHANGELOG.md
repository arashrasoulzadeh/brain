# Changelog

Automatically generated from commits on main.

## Unreleased
- `1dcbb619` — 2026-12-05 11:50:43 +0330 — feat(database): audit credential lifecycle and support offline inventory and revocation
  Files: cmd/brain/database_migration.go,docs/database-redesign.md internal/database/provision.go,internal/database/server_credential.go internal/database/server_credential_audit.go,internal/database/server_credential_inventory.go internal/database/server_credential_offline.go,tests/database/server_credential_receipt_postgres_test.go
- `9d6a44c5` — 2026-12-04 21:53:57 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `cdfd7e8e` — 2026-12-05 01:23:40 +0330 — fix(runtime): fence stale lifecycle snapshots with durable compare-and-swap
  Files: internal/plugin/plugin.go,internal/plugin/registry_storage.go internal/plugin/sqlite_storage.go,tests/plugin/server_credential_database_test.go
- `dc87ed5f` — 2026-12-04 19:10:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5b9cea9a` — 2026-12-04 22:39:55 +0330 — feat(runtime): fence shared credential policy and expose offline maintenance
  Files: cmd/brain/database_migration.go,docs/database-redesign.md internal/plugin/server_credential_database.go,internal/plugin/server_credential_policy_fence.go tests/cli/test_cli.py,tests/plugin/server_credential_database_test.go
- `5980ebd5` — 2026-12-03 22:37:22 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4219a966` — 2026-12-04 02:06:50 +0330 — feat(database): publish server credential writes and reclaim retired receipts
  Files: internal/database/exposure.go,internal/database/exposure_store.go internal/database/provision.go,internal/database/server_credential.go internal/database/server_credential_command.go,internal/database/server_credential_receipt.go internal/database/server_credential_reclaim.go,internal/database/server_write_exposure.go internal/database/transaction.go,tests/database/server_credential_receipt_postgres_test.go tests/plugin/database_published_function_postgres_test.go,tests/plugin/server_credential_writes_postgres_test.go
- `7c007c26` — 2026-12-03 11:34:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f97fea08` — 2026-12-03 15:04:10 +0330 — feat(broker): integrate reviewed server-only database reads
  Files: internal/database/exposure.go,internal/database/exposure_store.go internal/database/server_credential_command.go,internal/database/transaction.go internal/plugin/relational_storage.go,internal/plugin/server_credential_database.go tests/plugin/database_published_function_postgres_test.go,tests/plugin/server_credential_database_postgres_test.go tests/plugin/server_credential_database_test.go
- `f6c2446f` — 2026-12-03 10:53:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5c1109fa` — 2026-12-03 14:22:54 +0330 — feat(database): execute scoped credential commands with durable receipts
  Files: internal/database/command.go,internal/database/server_credential.go internal/database/server_credential_command.go,internal/database/server_credential_fence.go internal/database/server_credential_receipt.go,tests/database/server_credential_compiled_postgres_test.go
- `2c9d7fdf` — 2026-12-03 10:38:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `6582f18f` — 2026-12-03 14:08:04 +0330 — feat(database): fence compiled credential commands in one transaction
  Files: internal/database/server_credential.go,internal/database/server_credential_command.go internal/database/server_credential_fence.go,tests/database/server_credential_compiled_postgres_test.go tests/database/server_credential_fence_postgres_test.go
- `e3e8c001` — 2026-12-03 10:21:07 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a4c41695` — 2026-12-03 13:50:54 +0330 — feat(database): compile credential scopes from normalized record commands
  Files: internal/database/command.go,internal/database/server_credential_command.go tests/database/server_credential_command_test.go
- `8e74fdba` — 2026-12-02 21:59:40 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `7779ad7b` — 2026-12-02 23:44:21 +0330 — fix(broker): reclaim abandoned expired invocation credentials
  Files: internal/plugin/broker.go,tests/plugin/broker_expiry_test.go
- `a0e155e5` — 2026-12-02 20:09:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `cba453e4` — 2026-12-02 23:19:07 +0330 — test(database): verify credential receipt recovery and revocation across independent hosts
  Files: tests/database/postgres_test.go,tests/database/server_credential_cross_host_postgres_test.go
- `0ff6a7bb` — 2026-12-02 19:33:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c4883442` — 2026-12-02 23:01:05 +0330 — feat(database): isolate fenced write receipts by server credential generation
  Files: internal/database/server_credential_receipt.go,tests/database/server_credential_fence_postgres_test.go tests/database/server_credential_receipt_postgres_test.go
- `ee1de824` — 2026-12-02 18:27:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b5bb4a1c` — 2026-12-02 21:57:11 +0330 — feat(database): derive credential aggregate read footprints
  Files: internal/database/aggregate.go,tests/database/server_credential_aggregate_test.go
- `af3b2956` — 2026-12-02 21:53:40 +0330 — feat(database): admit merged credential batches within a single durable fence
  Files: internal/database/server_credential_fence.go,tests/database/server_credential_batch_test.go tests/database/server_credential_fence_postgres_test.go
- `8b40b20b` — 2026-12-02 21:50:22 +0330 — feat(database): merge complete credential footprints for batch admission
  Files: internal/database/server_credential_scope.go,tests/database/server_credential_scope_merge_test.go
- `6c771f91` — 2026-12-02 17:54:14 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a5a03cf5` — 2026-12-02 21:24:02 +0330 — fix(database): stop cancelled transactions before commit authorization
  Files: internal/database/transaction.go,tests/database/transaction_failure_test.go
- `6d26872c` — 2026-12-02 17:17:48 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a6cf6ff4` — 2026-12-02 20:47:23 +0330 — fix(database): pin credential transactions to read committed isolation
  Files: internal/database/server_credential.go,internal/database/transaction.go tests/database/postgres_test.go,tests/database/server_credential_isolation_postgres_test.go
- `9c0b6dca` — 2026-12-02 15:17:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ccdc3efa` — 2026-12-02 18:44:12 +0330 — feat(database): fence complete multi-operation credential scopes
  Files: internal/database/server_credential.go,internal/database/server_credential_fence.go internal/database/server_credential_scope.go,tests/database/server_credential_fence_postgres_test.go
- `5bc31b80` — 2026-12-02 15:12:11 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2afce5d6` — 2026-12-02 18:38:45 +0330 — fix(database): enforce final projection limit across query paths
  Files: internal/database/query.go,tests/database/query_projection_limit_test.go
- `700f835b` — 2026-12-02 18:36:51 +0330 — fix(broker): release invocation token lock before external authorization
  Files: internal/plugin/broker.go,tests/plugin/broker_lock_test.go
- `471b13fd` — 2026-12-02 14:02:40 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9fe2dc7c` — 2026-12-02 17:30:02 +0330 — feat(database): derive server credential mutation permission footprints
  Files: internal/database/server_credential_mutation.go,tests/database/server_credential_mutation_test.go
- `7a776cdf` — 2026-12-02 13:58:05 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
