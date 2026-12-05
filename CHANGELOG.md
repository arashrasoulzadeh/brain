# Changelog

Automatically generated from commits on main.

## Unreleased
- `67bd6401` — 2026-12-06 02:11:34 +0330 — feat(functions): implement durable triggers, lease-bound async effects, workflows, and legacy migration
  Files: docs/database-redesign.md,internal/admin/function_migration.go internal/database/function_lease_commit.go,internal/database/function_triggers.go internal/database/outbox.go,internal/database/provision.go internal/database/scoped_capture.go,internal/database/transaction.go internal/database/workflows.go,internal/execution/host_call.go internal/plugin/function_triggers_dispatcher.go,internal/plugin/postgres_observation_dispatcher.go tests/database/durable_functions_workflows_postgres_test.go,tests/database/function_triggers_test.go tests/database/postgres_test.go,tests/database/principal_pool_isolation_postgres_test.go tests/plugin/database_published_function_postgres_test.go,tests/plugin/durable_functions_dispatcher_postgres_test.go
- `580a064d` — 2026-12-05 22:31:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a38c3b7b` — 2026-12-06 02:01:33 +0330 — feat(runtime): wire multi-host observation handoff, external workers, model migration, and sandboxed extensions
  Files: docs/database-redesign.md,internal/database/declared_model.go internal/database/declared_model_migrate.go,internal/database/declared_model_seed.go internal/database/observation_queue_schema.go,internal/database/observation_reclaim.go internal/database/server_credential_batch.go,internal/plugin/admin_manifest.go internal/plugin/deployment_scope.go,internal/plugin/external_worker.go internal/plugin/manifest.go,internal/plugin/plugin_call.go internal/plugin/postgres_observation_dispatcher.go,internal/plugin/registry_catalog.go internal/plugin/worker.go,tests/database/postgres_test.go tests/database/principal_pool_isolation_postgres_test.go,tests/database/step6_postgres_test.go tests/plugin/custom_view_deployment_scope_test.go,tests/plugin/database_published_function_postgres_test.go tests/plugin/effectful_plugin_call_test.go,tests/plugin/external_worker_test.go tests/plugin/postgres_observation_dispatcher_postgres_test.go
- `7f7ee893` — 2026-12-05 22:07:15 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `237d02e3` — 2026-12-06 01:37:00 +0330 — feat(database): add server-credential batch/tx execution, online management, HTTP boundary, and pool isolation
  Files: docs/database-redesign.md,internal/admin/postgres_credentials.go internal/app/server_credential_http.go,internal/database/server_credential_batch.go internal/plugin/server_credential_database.go,tests/admin/postgres_credentials_test.go tests/app/server_credential_http_test.go,tests/database/postgres_test.go tests/database/principal_pool_isolation_postgres_test.go,tests/plugin/database_watch_websocket_postgres_test.go tests/plugin/server_credential_database_test.go
- `1cdfd494` — 2026-12-05 21:58:41 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `efe1c0af` — 2026-12-06 01:28:22 +0330 — feat(database): add realtime WebSocket database watches, public/renew routes, and cross-host watch store
  Files: docs/database-redesign.md,internal/app/project_http.go internal/database/provision.go,internal/database/watch.go internal/database/watch_store.go,internal/plugin/access_management.go internal/plugin/database_observations.go,internal/plugin/database_watch.go internal/plugin/database_watch_storage.go,internal/plugin/published_database_read.go internal/plugin/websocket_database_watch.go,internal/plugin/websocket_gateway.go internal/plugin/websocket_registry.go,internal/plugin/websocket_ticket.go plugins/database/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts tests/database/postgres_test.go,tests/database/watch_public_test.go tests/database/watch_store_postgres_test.go,tests/plugin/database_watch_websocket_postgres_test.go tests/plugin/database_watch_websocket_test.go,todo.md
- `b24da524` — 2026-12-05 21:47:20 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4788c132` — 2026-12-06 01:16:48 +0330 — feat(database): add restricted destructive and type-change migrations with recent auth, backup, suspension, and audit
  Files: docs/database-redesign.md,internal/admin/postgres_migration.go internal/database/exposure_store.go,internal/database/fingerprint.go internal/database/migration_destructive.go,internal/database/migration_plan.go internal/operator/operator.go,internal/operator/session.go tests/admin/destructive_migration_test.go,tests/database/destructive_migration_postgres_test.go tests/database/destructive_migration_test.go,tests/database/postgres_test.go tests/operator/recent_auth_test.go,tests/plugin/database_cascade_postgres_test.go tests/plugin/database_published_function_postgres_test.go,tests/plugin/database_relationships_postgres_test.go
- `0fa92725` — 2026-12-05 21:35:33 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `837333ee` — 2026-12-06 01:04:38 +0330 — feat(database): add authorized relationship traversal and relationship-aware owner writes
  Files: docs/database-redesign.md,internal/database/command.go internal/database/cursor.go,internal/database/exposure.go internal/database/exposure_store.go,internal/database/owner_write.go internal/database/owner_write_safety.go,internal/database/owner_write_store.go internal/database/relationships.go,internal/plugin/relational_storage.go plugins/database/index.ts,tests/database/plugin.test.ts tests/database/postgres_test.go,tests/database/relationships_postgres_test.go tests/database/relationships_test.go,tests/plugin/database_cascade_postgres_test.go tests/plugin/database_published_function_postgres_test.go,tests/plugin/database_relationships_postgres_test.go
- `d8590518` — 2026-12-05 21:23:22 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `53d7de90` — 2026-12-06 00:52:39 +0330 — feat(database): add composite constraints, restricted cascades, and cascade authorization
  Files: docs/database-redesign.md,internal/database/cascade.go internal/database/command.go,internal/database/migration.go internal/database/migration_plan.go,internal/database/provision.go internal/database/schema.go,internal/database/schema_inspection.go internal/database/schema_objects.go,internal/database/schema_values.go internal/database/server_credential_command.go,internal/plugin/relational_storage.go tests/database/composite_cascades_postgres_test.go,tests/database/composite_cascades_test.go tests/database/postgres_test.go,tests/plugin/database_cascade_postgres_test.go tests/plugin/database_published_function_postgres_test.go
- `92581c40` — 2026-12-05 17:16:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `88d43782` — 2026-12-05 20:42:56 +0330 — Merge verified native session management and durable audit
  Files: 
- `905c88eb` — 2026-12-05 20:42:22 +0330 — Merge verified offline PostgreSQL session authority migration
  Files: 
- `c9a5f2c4` — 2026-12-05 17:03:10 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9e178dc2` — 2026-12-05 20:32:57 +0330 — feat(database): audit native access-session restrictions through operator policy
  Files: cmd/brain/database_migration.go,cmd/brain/database_session_audit.go docs/database-redesign.md,internal/admin/postgres_policy.go internal/database/project_session.go,internal/database/project_session_audit.go internal/database/provision.go,internal/plugin/project_policy_session_management.go tests/cli/test_cli.py,tests/database/project_policy_postgres_test.go tests/database/project_session_postgres_test.go,tests/plugin/database_user_routes_postgres_test.go
- `ed42f58d` — 2026-12-05 20:31:04 +0330 — Merge verified PostgreSQL-authenticated published record routes
  Files: 
- `1a756b84` — 2026-12-05 20:29:40 +0330 — Merge verified PostgreSQL access-session authority and transaction fencing
  Files: 
- `ea746e56` — 2026-12-05 20:28:25 +0330 — test(database): grant complete Auth manifest to native user fixture
  Files: tests/plugin/database_user_routes_postgres_test.go
- `86018dc3` — 2026-12-05 20:28:19 +0330 — test(database): grant complete Auth manifest to native user fixture
  Files: tests/plugin/database_user_routes_postgres_test.go
- `f3d5f87d` — 2026-12-05 20:25:04 +0330 — feat(database): migrate legacy project access-session authority offline
  Files: cmd/brain/database_migration.go,cmd/brain/database_session_seed.go docs/database-redesign.md,internal/plugin/project_policy_session_seed.go tests/cli/test_cli.py,tests/plugin/database_user_routes_postgres_test.go
- `384ed69f` — 2026-12-05 16:53:54 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5b0de646` — 2026-12-05 20:22:47 +0330 — feat(database): bind published user record routes to PostgreSQL session authority
  Files: docs/database-redesign.md,internal/plugin/project_policy_database.go internal/plugin/published_database_read.go,internal/plugin/relational_storage.go internal/plugin/worker.go,tests/plugin/database_published_function_postgres_test.go tests/plugin/database_user_routes_postgres_test.go
- `bee82b3b` — 2026-12-05 20:20:46 +0330 — fix(database): format session seed declaration
  Files: internal/database/project_session_seed.go
- `2ac12da4` — 2026-12-05 20:20:27 +0330 — Merge verified PostgreSQL operator and public database routes
  Files: 
- `d3b086e5` — 2026-12-05 16:37:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2a62035b` — 2026-12-05 20:07:15 +0330 — Merge verified PostgreSQL declared-model seed and migration fence
  Files: 
- `80a638e0` — 2026-12-05 16:35:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `dc7aa1e5` — 2026-12-05 20:05:14 +0330 — feat(database): add PostgreSQL account and access-session transaction fencing
  Files: docs/database-redesign.md,internal/database/project_session.go internal/database/project_session_seed.go,internal/database/provision.go internal/database/transaction.go,tests/database/project_policy_postgres_test.go tests/database/project_session_postgres_test.go
- `c597c2e2` — 2026-12-05 19:59:19 +0330 — feat(database): fence native operator and public database routes with PostgreSQL policy
  Files: docs/database-redesign.md,internal/plugin/project_policy_database.go internal/plugin/relational_storage.go,tests/plugin/database_policy_routes_postgres_test.go tests/plugin/database_published_function_postgres_test.go
- `222b87c2` — 2026-12-05 19:56:36 +0330 — Merge verified PostgreSQL declared-model persistence
  Files: 
- `406ee440` — 2026-12-05 19:55:06 +0330 — feat(database): import declared model snapshots with atomic seed markers
  Files: cmd/brain/database_migration.go,cmd/brain/database_model_seed.go docs/database-redesign.md,internal/database/declared_model_seed.go internal/database/provision.go,internal/plugin/project_policy_model_seed.go internal/plugin/project_policy_models.go,tests/cli/test_cli.py tests/plugin/database_declared_model_postgres_test.go
- `832ce178` — 2026-12-05 16:21:34 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `01358bd0` — 2026-12-05 19:49:52 +0330 — Merge verified PostgreSQL lifecycle restriction and operator adapters
  Files: 
- `08d996df` — 2026-12-05 19:47:41 +0330 — feat(database): persist declared models under PostgreSQL policy fencing
  Files: docs/database-redesign.md,internal/database/declared_model.go internal/database/provision.go,internal/database/transaction.go internal/plugin/model_runtime.go,internal/plugin/project_policy_models.go tests/plugin/database_declared_model_postgres_test.go,tests/plugin/database_published_function_postgres_test.go
- `691ce9ee` — 2026-12-05 19:43:22 +0330 — feat(database): add revision-checked PostgreSQL lifecycle restrictions
  Files: docs/database-redesign.md,internal/admin/postgres_policy.go internal/plugin/project_policy_lifecycle.go,tests/plugin/database_postgres_credential_policy_test.go
- `37d4f5b1` — 2026-12-05 16:12:11 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d078dfcd` — 2026-12-05 19:41:33 +0330 — Merge verified PostgreSQL Access Management rule operations
  Files: 
- `e740455d` — 2026-12-05 13:28:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4b608d4c` — 2026-12-05 16:58:12 +0330 — test(database): assert sanitized denial and stable record identity
  Files: internal/plugin/project_policy_rules.go,tests/plugin/database_postgres_credential_policy_test.go
- `d7709f13` — 2026-12-05 16:57:24 +0330 — feat(database): execute declared access rule management against PostgreSQL policy
  Files: docs/database-redesign.md,internal/plugin/project_policy_authorization.go internal/plugin/project_policy_rules.go,tests/plugin/database_postgres_credential_policy_test.go
- `9801c6ab` — 2026-12-05 16:54:22 +0330 — Merge verified PostgreSQL policy revision audit
  Files: 
- `0b83a9ca` — 2026-12-05 13:20:14 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `114ced1e` — 2026-12-05 16:49:52 +0330 — feat(database): audit policy revisions atomically and reject revision reuse
  Files: cmd/brain/database_migration.go,cmd/brain/database_policy_audit.go docs/database-redesign.md,internal/database/project_policy_audit.go internal/database/provision.go,tests/cli/test_cli.py tests/database/project_policy_postgres_test.go
- `05a176ff` — 2026-12-05 16:42:13 +0330 — feat(database): execute trusted credentials under PostgreSQL policy authority
  Files: cmd/brain/database_credential_execute.go,docs/database-redesign.md internal/database/project_policy.go,internal/database/transaction.go internal/plugin/access_management.go,internal/plugin/project_policy_authorization.go internal/plugin/project_policy_migration.go,internal/plugin/relational_storage.go internal/plugin/server_credential_database.go,tests/cli/test_cli.py tests/plugin/database_postgres_credential_policy_test.go,tests/plugin/database_published_function_postgres_test.go
- `1fb55217` — 2026-12-05 13:09:32 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `8ecbaa44` — 2026-12-05 16:33:25 +0330 — feat(database): seed scoped PostgreSQL policy from frozen legacy storage
  Files: cmd/brain/database_migration.go,cmd/brain/database_policy_seed.go docs/database-redesign.md,internal/plugin/project_policy_migration.go tests/cli/test_cli.py,tests/plugin/database_policy_seed_postgres_test.go tests/plugin/database_published_function_postgres_test.go,todo.md
- `33c39243` — 2026-12-05 12:59:36 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
