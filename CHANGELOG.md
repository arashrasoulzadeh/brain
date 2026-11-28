# Changelog

Automatically generated from commits on main.

## Unreleased
- `f331790b` — 2026-11-28 22:40:44 +0330 — Merge pull request #70 from arashrasoulzadeh/database-production-verification
  Files: 
- `cc0d90e9` — 2026-11-28 22:33:42 +0330 — Record PR 69 verification failures and expanded database CI gate
  Files: roadmap_backend.md
- `fab25f44` — 2026-11-28 22:33:35 +0330 — Expose database formatting diffs and run broker regression contracts in database CI
  Files: .github/workflows/database.yml
- `f8f4930c` — 2026-11-28 22:33:01 +0330 — Include relational database in mandatory plugin guide index
  Files: docs/plugin-guides/index.md
- `9a0a47ee` — 2026-11-28 22:32:46 +0330 — Fix remaining PR 69 database and observation formatting failures
  Files: internal/plugin/database_observation_reclaim.go,internal/plugin/database_watch.go internal/plugin/observation_handoff.go,internal/plugin/observations.go tests/database/scale_benchmark_test.go,tests/plugin/database_watch_broker_test.go
- `681f1a4d` — 2026-11-28 18:54:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ad4a9e1f` — 2026-11-28 22:18:24 +0330 — Record observed database baseline CI failures and executable release gates
  Files: roadmap_backend.md
- `4ad3890f` — 2026-11-28 22:17:59 +0330 — Add database guide payload examples and explicit release limitations
  Files: docs/plugin-guides/database.md
- `0468f89f` — 2026-11-28 22:17:50 +0330 — Document mounted metrics and Neuron management HTTP routes
  Files: docs/http-api.md
- `0b2c77da` — 2026-11-28 22:17:44 +0330 — Align legacy worker recovery test with shared Neuron refresh action
  Files: tests/admin-ui/pages.test.mjs
- `213befb3` — 2026-11-28 22:17:08 +0330 — Apply CI-reported Go formatting corrections (HTTP and execution tests)
  Files: internal/app/admin.go,internal/app/neuron_metrics.go internal/app/project_http.go,tests/execution/function_profile_test.go tests/neuron/function_warm_macos_test.go
- `22bac3d4` — 2026-11-28 22:16:53 +0330 — Apply CI-reported Go formatting corrections (Neuron runtime)
  Files: internal/execution/function_profile.go,internal/neuron/function_runtime.go internal/neuron/function_warm_pool.go,internal/neuron/function_warm_pool_test.go internal/neuron/warm_start_gate_darwin.go,internal/neuron/warm_start_gate_other.go
- `8dd2a093` — 2026-11-28 22:16:37 +0330 — Apply CI-reported Go formatting corrections (storage and logs)
  Files: internal/admin/function_logs.go,internal/admin/function_logs_test.go internal/plugin/legacy_storage_adapter.go,internal/plugin/legacy_table_admin_test.go internal/plugin/sqlite_storage.go,internal/plugin/typescript_worker.go
- `f17950c3` — 2026-11-28 22:16:21 +0330 — Apply CI-reported Go formatting corrections (Cortex and admin)
  Files: cmd/brain/neuron.go,internal/admin/functions.go internal/cortex/function_histograms.go,internal/cortex/performance.go internal/cortex/scheduler.go,internal/cortex/telemetry.go
- `e4ccae4d` — 2026-11-28 21:53:15 +0330 — Merge pull request #69 from arashrasoulzadeh/database-redesign-next
  Files: 
- `eef16998` — 2026-11-28 21:48:50 +0330 — test(database): cover disabled capture, forged watch audience and invalid poll payloads
  Files: docs/database-redesign.md,tests/database/scoped_capture_postgres_test.go tests/plugin/database_watch_broker_test.go
- `5a5ac32c` — 2026-11-28 21:46:43 +0330 — feat(clients): expose authenticated database watch polling across SDKs
  Files: clients/android/src/main/kotlin/com/brain/client/DatabaseClient.kt,clients/flutter/lib/database_client.dart clients/javascript/src/database.ts,clients/javascript/src/index.ts docs/database-redesign.md,internal/app/project_http.go internal/plugin/database_watch.go,internal/plugin/database_watch_storage.go roadmap_backend.md,tests/android/DatabaseClientTest.kt tests/client/database-watch-client.test.ts,tests/flutter/database_client_test.dart
- `076ddaa1` — 2026-11-28 21:44:04 +0330 — feat(database): wire gated authenticated watch polling into durable scoped event delivery
  Files: docs/database-redesign.md,internal/database/outbox_schema.go internal/database/watch.go,internal/plugin/database_observations.go internal/plugin/database_watch.go,internal/plugin/observation_handoff.go internal/plugin/published_database_read.go,internal/plugin/relational_storage.go plugins/database/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts roadmap_backend.md,tests/plugin/database_watch_broker_test.go
- `67c08a90` — 2026-11-28 21:42:21 +0330 — feat(database): add session-bound watch storage and native publication verification
  Files: docs/database-redesign.md,internal/database/change_handoff.go internal/database/watch.go,internal/plugin/database_watch_storage.go internal/plugin/sqlite_storage.go,tests/database/scoped_capture_postgres_test.go tests/database/watch_test.go
- `f9f2fd0b` — 2026-11-28 21:34:43 +0330 — feat(database): reclaim durable handoff receipts only after terminal event verification
  Files: docs/database-redesign.md,internal/database/change_terminal.go internal/plugin/database_observation_reclaim.go,internal/plugin/database_observations.go internal/plugin/observation_handoff.go,internal/plugin/observation_queue.go internal/plugin/observation_storage.go,roadmap_backend.md tests/database/scoped_capture_postgres_test.go,tests/plugin/observation_handoff_upgrade_test.go
- `29a25cca` — 2026-11-28 21:32:26 +0330 — fix(subscriptions): declare observer import and tighten envelope validation
  Files: docs/plugin-guides/database.md,docs/plugin-guides/subscriptions.md plugins/subscriptions/database-observation.ts,plugins/subscriptions/plugin.yaml tests/subscriptions/database-observation.test.ts
- `dd7e5a43` — 2026-11-28 21:31:49 +0330 — feat(database): relay fenced change leases to scoped subscription observations
  Files: docs/database-redesign.md,internal/database/change_handoff.go internal/plugin/database_observations.go,internal/plugin/legacy_subscription_storage.go internal/plugin/observation_handoff.go,internal/plugin/observation_queue.go internal/plugin/observation_storage.go,plugins/database/plugin.yaml plugins/subscriptions/database-observation.ts,plugins/subscriptions/index.ts plugins/subscriptions/plugin.yaml,roadmap_backend.md tests/database/scoped_capture_postgres_test.go,tests/plugin/database_observation_test.go tests/subscriptions/database-observation.test.ts
- `b2232588` — 2026-11-28 21:29:08 +0330 — feat(observations): bind durable observer grants to manifest-declared resource fields
  Files: docs/database-redesign.md,internal/plugin/access_management.go internal/plugin/invocation_context.go,internal/plugin/manifest.go internal/plugin/observation_handoff.go,internal/plugin/observation_queue.go internal/plugin/observation_resource.go,internal/plugin/observations.go internal/plugin/registry_workers.go,roadmap_backend.md tests/plugin/observation_resource_test.go
- `d31775a2` — 2026-11-28 21:26:39 +0330 — feat(observations): add atomic idempotent host event handoff to durable queue
  Files: docs/database-redesign.md,internal/plugin/observation_handoff.go internal/plugin/observation_queue.go,internal/plugin/observation_storage.go internal/plugin/observations.go,internal/plugin/registry_workers.go internal/plugin/worker.go,roadmap_backend.md tests/plugin/durable_host_observation_test.go
- `76438f8f` — 2026-11-28 21:23:37 +0330 — feat(database): add bounded host delivery batch contract and stable event identities
  Files: docs/database-redesign.md,internal/database/delivery_runner.go roadmap_backend.md,tests/database/delivery_runner_test.go
- `b5086654` — 2026-11-28 21:20:36 +0330 — feat(database): stage scheduled function transaction intents behind broker gate
  Files: docs/database-redesign.md,internal/admin/function_database_intent.go internal/admin/functions.go,internal/database/function_transaction.go internal/plugin/function_transaction.go,internal/plugin/registry_workers.go internal/plugin/relational_storage.go,internal/plugin/worker.go plugins/database/plugin.yaml,roadmap_backend.md tests/database/function_transaction_test.go,tests/plugin/database_function_transaction_test.go
- `657f4cd4` — 2026-11-28 21:17:55 +0330 — feat(database): expose bounded native schema details and migration audit metadata
  Files: docs/database-redesign.md,internal/database/catalog.go internal/database/command.go,internal/database/fingerprint.go internal/database/schema_inspection.go,plugins/database/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,roadmap_backend.md tests/database/advanced_schema_postgres_test.go,tests/database/schema_inspection_test.go
- `7f3f820c` — 2026-11-28 21:15:34 +0330 — feat(database): add typed schema defaults, check constraints and guided nullability migrations
  Files: docs/database-redesign.md,internal/database/migration_plan.go internal/database/schema.go,internal/database/schema_values.go roadmap_backend.md,tests/database/advanced_schema_postgres_test.go tests/database/advanced_schema_test.go,tests/database/postgres_test.go
- `aef4fb72` — 2026-11-28 21:11:51 +0330 — test(database): add opt-in isolated PostgreSQL scale benchmark and report workflow
  Files: .github/workflows/database-scale.yml,docs/database-scale.md roadmap_backend.md,tests/database/benchmark_helpers_test.go tests/database/benchmark_metrics_test.go,tests/database/scale_benchmark_test.go
- `d97a10f2` — 2026-11-28 21:10:05 +0330 — feat(client): add Kotlin and Flutter published database transport contracts
  Files: clients/android/README.md,clients/android/src/main/kotlin/com/brain/client/DatabaseClient.kt clients/flutter/lib/database_client.dart,roadmap_backend.md tests/android/DatabaseClientTest.kt,tests/flutter/database_client_test.dart
- `23a12d7c` — 2026-11-28 21:09:03 +0330 — feat(client): add explicit public and user database query contracts
  Files: clients/javascript/src/database.ts,clients/javascript/src/index.ts tests/client/published-database-client.test.ts
- `3c268f69` — 2026-11-28 21:07:01 +0330 — feat(database): add lease-bound scoped invalidation checks and PostgreSQL regression cases
  Files: docs/database-redesign.md,internal/database/change_invalidation.go roadmap_backend.md,tests/database/postgres_test.go tests/database/scoped_capture_postgres_test.go
- `4d87acc1` — 2026-11-28 21:05:44 +0330 — feat(database): capture bounded old/new authorization scopes through reviewed migrations
  Files: docs/database-redesign.md,internal/database/catalog.go internal/database/change_scope.go,internal/database/migration_plan.go internal/database/outbox.go,internal/database/provision.go internal/database/scoped_capture.go,tests/database/change_scope_test.go
- `c5aafae5` — 2026-11-28 21:03:09 +0330 — test(database): exercise owner mutations, revocation, retries and constraint safety
  Files: docs/plugin-guides/database.md,internal/database/exposure_store.go roadmap_backend.md,tests/database/owner_write_postgres_test.go tests/database/postgres_test.go
- `8acc53f5` — 2026-11-28 21:02:28 +0330 — feat(database): expose default-denied authenticated owner mutation routes
  Files: docs/database-redesign.md,internal/database/exposure_store.go internal/database/owner_write_safety.go,internal/plugin/published_database_read.go internal/plugin/registry_workers.go,internal/plugin/relational_storage.go internal/plugin/user_session.go,plugins/database/index.ts plugins/database/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts tests/database/plugin.test.ts,tests/plugin/database_published_read_test.go
- `cfe958a3` — 2026-11-28 21:01:20 +0330 — feat(database): add explicit owner-write RLS policies and transactional mutation primitive
  Files: internal/database/exposure.go,internal/database/exposure_store.go internal/database/owner_write.go,internal/database/owner_write_store.go tests/database/owner_write_test.go
- `50652786` — 2026-11-28 20:58:06 +0330 — Merge pull request #68 from arashrasoulzadeh/database-redesign-followup
  Files: 
- `9a704f84` — 2026-11-28 20:56:01 +0330 — test(database): exercise ownership changes and fail-closed exposure drift
  Files: docs/plugin-guides/database.md,internal/database/migration.go tests/database/exposure_postgres_test.go,tests/plugin/access_management_test.go
- `2512822a` — 2026-11-28 20:54:29 +0330 — feat(database): wire default-denied published read routes through existing auth broker
  Files: docs/database-redesign.md,internal/database/migration_plan.go internal/plugin/published_database_read.go,internal/plugin/registry_workers.go internal/plugin/relational_storage.go,internal/plugin/user_session.go internal/plugin/worker.go,plugins/database/index.ts plugins/database/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts roadmap_backend.md,tests/database/plugin.test.ts tests/plugin/access_management_test.go,tests/plugin/database_published_read_test.go
- `9cfd7115` — 2026-11-28 20:52:10 +0330 — feat(database): add versioned read exposure policies and restricted host reads
  Files: docs/database-redesign.md,internal/database/command.go internal/database/exposure.go,internal/database/exposure_store.go internal/database/fingerprint.go,internal/database/migration.go internal/database/migration_plan.go,tests/database/exposure_postgres_test.go tests/database/exposure_test.go,tests/database/postgres_test.go
- `d6205206` — 2026-11-28 20:47:52 +0330 — docs(database): record remaining verification and production release gates
  Files: roadmap_backend.md
- `4917966e` — 2026-11-28 20:46:51 +0330 — feat(client): add typed database query builder and mutation API to JavaScript client
  Files: clients/javascript/src/client.ts,clients/javascript/src/database.ts clients/javascript/src/index.ts,docs/database-redesign.md tests/client/database-client.test.ts
- `88c5a2bf` — 2026-11-28 20:44:45 +0330 — feat(database): expose reviewed reads through existing function bridge and test batch permissions
  Files: docs/database-redesign.md,internal/plugin/function_read.go internal/plugin/registry_storage.go,internal/plugin/registry_workers.go plugins/database/plugin.yaml,tests/plugin/database_broker_test.go
- `54b1a898` — 2026-11-28 20:43:47 +0330 — feat(database): execute mixed transactions with per-operation broker checks
  Files: docs/database-redesign.md,internal/database/batch.go internal/database/command.go,internal/plugin/relational_storage.go plugins/database/index.ts,plugins/database/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/database/batch_test.go tests/database/plugin.test.ts,tests/database/postgres_test.go
- `9e36a2d4` — 2026-11-28 20:40:29 +0330 — test(database): cover resumable imports and isolate incomplete targets
  Files: docs/database-redesign.md,internal/database/import.go internal/database/import_resumable.go,internal/plugin/relational_storage.go tests/database/postgres_test.go
- `3a057b50` — 2026-11-28 20:39:50 +0330 — feat(database): implement resumable offline SQLite import with durable checkpoints
  Files: cmd/brain/database.go,cmd/brain/database_import_resumable.go docs/database-redesign.md,internal/database/catalog.go internal/database/import_checkpoint.go,internal/database/import_resumable.go internal/database/legacy_mapping.go,internal/database/legacy_source.go internal/database/legacy_stream.go,internal/database/provision.go tests/database/legacy_stream_test.go
- `cc9c86b6` — 2026-11-28 20:37:01 +0330 — fix(database): keep delivery dormant until consumers are ready and expose schema drift status
  Files: docs/database-redesign.md,internal/database/migration.go internal/database/outbox_schema.go,tests/database/postgres_test.go
- `ae1e85ee` — 2026-11-28 20:36:15 +0330 — feat(database): add durable outbox leases retries dead letters and capacity backpressure
  Files: docs/database-redesign.md,internal/database/journal.go internal/database/outbox.go,internal/database/outbox_schema.go internal/database/provision.go,tests/database/postgres_test.go
- `7b154d9d` — 2026-11-28 20:34:20 +0330 — feat(database): add guided versioned migrations and fail-closed schema fingerprints
  Files: cmd/brain/database.go,cmd/brain/database_migration.go docs/database-redesign.md,internal/database/catalog.go internal/database/fingerprint.go,internal/database/migration.go internal/database/migration_plan.go,internal/database/provision.go internal/database/transaction.go,tests/database/migration_test.go tests/database/postgres_test.go
- `effa500f` — 2026-11-28 20:32:00 +0330 — feat(database): add version-checked native upsert with explicit operator grant
  Files: docs/database-redesign.md,internal/database/command.go internal/database/mutation.go,plugins/database/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/database/mutation_test.go tests/database/plugin.test.ts,tests/database/postgres_test.go
