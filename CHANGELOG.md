# Changelog

Automatically generated from commits on main.

## Unreleased
- `a95791b8` — 2026-12-05 16:05:31 +0330 — fix(matchmaking): preserve tickets on stale assignment and exercise auth failure guards
  Files: plugins/auth/service.ts,plugins/matchmaking/queue.ts tests/auth/durable-dispatch.test.ts,tests/matchmaking/matchmaking.test.ts
- `386e41a1` — 2026-12-05 12:34:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `aa56c615` — 2026-12-05 16:00:52 +0330 — fix(observations): fence durable publication and success receipts across hosts
  Files: docs/database-redesign.md,internal/plugin/observation_handoff.go internal/plugin/observation_queue.go,internal/plugin/observation_storage.go internal/plugin/server_credential_policy_fence.go,tests/plugin/durable_host_observation_test.go
- `90fe8d17` — 2026-12-05 12:28:01 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `52896ece` — 2026-12-05 14:15:22 +0330 — fix(database): fence terminal receipt reclamation and recover failed cleanup
  Files: docs/database-redesign.md,internal/plugin/database_observation_reclaim.go internal/plugin/database_observations.go,tests/plugin/database_watch_postgres_test.go
- `eee987b3` — 2026-12-05 10:44:26 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ab2a64cd` — 2026-12-05 14:09:27 +0330 — fix(database): fence native observation leases and atomic handoff
  Files: docs/database-redesign.md,internal/plugin/database_delivery_policy.go internal/plugin/database_observations.go,internal/plugin/database_watch.go internal/plugin/observation_handoff.go,internal/plugin/server_credential_policy_fence.go tests/plugin/database_watch_postgres_test.go
- `91b24219` — 2026-12-05 10:38:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5b0eec4a` — 2026-12-05 14:04:42 +0330 — fix(database): fence watch operations against durable policy revocation
  Files: docs/database-redesign.md,internal/plugin/database_watch.go internal/plugin/database_watch_storage.go,internal/plugin/server_credential_policy_fence.go tests/plugin/database_watch_postgres_test.go
- `c8228d79` — 2026-12-05 10:29:53 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `343fbbc3` — 2026-12-05 13:58:17 +0330 — Merge verified relational policy fencing
  Files: docs/database-redesign.md
- `1eb6fef4` — 2026-12-05 10:27:29 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ab40c568` — 2026-12-05 13:57:08 +0330 — Merge verified trusted host credential execution
  Files: 
- `b84a511e` — 2026-12-05 09:56:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `78f28e91` — 2026-12-05 13:24:05 +0330 — fix(runtime): restore authoritative lifecycle and validate stored project identity
  Files: internal/plugin/lifecycle_failure_coverage_test.go,internal/plugin/registry_storage.go tests/plugin/lifecycle_persistence_test.go
- `5741132e` — 2026-12-05 13:23:38 +0330 — fix(broker): fence relational record commits against shared policy changes
  Files: docs/database-redesign.md,internal/plugin/relational_storage.go internal/plugin/server_credential_policy_fence.go,tests/plugin/database_published_function_postgres_test.go
- `9803e160` — 2026-12-05 13:14:32 +0330 — feat(runtime): connect trusted local host commands to credential broker
  Files: cmd/brain/database.go,cmd/brain/database_credential_execute.go docs/database-redesign.md,tests/cli/test_cli.py
- `bafddcc1` — 2026-12-05 09:40:29 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f94de59f` — 2026-12-05 13:10:05 +0330 — fix(database): enforce irreversible credential lifecycle transitions
  Files: docs/database-redesign.md,internal/database/provision.go internal/database/server_credential_transition.go,tests/database/server_credential_postgres_test.go
- `079074a8` — 2026-12-05 09:19:44 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `6a23396d` — 2026-12-05 12:48:30 +0330 — feat(cli): issue and rotate server credentials into private files
  Files: cmd/brain/database_credential_secret.go,cmd/brain/database_migration.go docs/database-redesign.md,tests/cli/test_cli.py
- `fb9ef4f4` — 2026-12-05 09:04:03 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `fd353250` — 2026-12-05 12:33:47 +0330 — fix(database): fence receipt journal access by credential identity
  Files: internal/database/journal.go,internal/database/server_credential_fence.go internal/database/transaction.go,tests/database/server_credential_batch_test.go tests/database/server_credential_cross_host_postgres_test.go
- `b2fa5276` — 2026-12-05 08:20:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
