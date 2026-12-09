# Changelog

Automatically generated from commits on main.

## Unreleased
- `1b74492c` — 2026-12-09 19:21:20 +0330 — docs: record latest measured coverage gaps and retain release gates
  Files: todo.md
- `ace5634a` — 2026-12-08 16:48:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c76ea45e` — 2026-12-08 20:17:00 +0330 — feat: complete Functions Studio UI and backend logic (rollback, delete, telemetry, diff, snippets, triggers, router parity)
  Files: admin-nextjs/app/components/triggers-workflows-panel.tsx,admin-nextjs/app/functions/[name]/view.tsx admin-nextjs/app/functions/function-editor.tsx,admin-nextjs/app/functions/function-publication-panel.tsx admin-nextjs/app/functions/function-runner.tsx,admin-nextjs/app/functions/new/view.tsx admin-nextjs/app/lib/function-inspection.ts,admin-nextjs/app/lib/function-studio.ts admin-nextjs/app/theme.css,docs/admin-pages/function-detail.md docs/admin-pages/function-new.md,docs/http-api.md internal/admin/functions.go,internal/app/admin_functions.go internal/router/catalog.go,internal/router/functions_studio.go internal/router/router.go,tests/admin/function-inspection.test.ts tests/admin/function_studio_lifecycle_test.go,tests/router/functions_studio_test.go
- `79b6c6f2` — 2026-12-08 16:08:29 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `40ce476e` — 2026-12-08 19:32:31 +0330 — feat: add Zarvan protocol fixture validator and Android/Zarvan quickstarts
  Files: clients/flutter/lib/protocol_fixtures.dart,docs/admins.md docs/android-quickstart.md,docs/browser-quickstart.md docs/flutter-quickstart.md,docs/zarvan-quickstart.md scripts/docs_navigation.py,tests/flutter/protocol_fixture_consumer_test.dart
- `643393ad` — 2026-12-08 19:31:54 +0330 — feat: add PostgreSQL/workflow admin management UI, router ops, and backend quota/validation hardening
  Files: admin-nextjs/app/components/admin-renderer.tsx,admin-nextjs/app/components/postgres-database-workspace.tsx admin-nextjs/app/components/triggers-workflows-panel.tsx,admin-nextjs/app/functions/view.tsx admin-nextjs/app/lib/router-api.ts,internal/admin/lifecycle.go internal/config/config.go,internal/database/admin_ops.go internal/plugin/file_binary_storage.go,internal/plugin/file_upload_limit.go internal/plugin/legacy_admin_inventory.go,internal/plugin/legacy_matchmaking_storage.go internal/plugin/legacy_storage_adapter.go,internal/plugin/relational_storage.go internal/router/catalog.go,internal/router/database_admin.go internal/router/router.go,plugins/auth/delivery.ts plugins/auth/index.ts,plugins/auth/oidc.ts plugins/auth/plugin.yaml,plugins/files/plugin.yaml plugins/invites/plugin.yaml,plugins/matchmaking/config.ts plugins/matchmaking/plugin.yaml,plugins/matchmaking/types.ts plugins/subscriptions/plugin.yaml
- `9f886733` — 2026-12-06 00:22:21 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `51907155` — 2026-12-06 03:51:52 +0330 — fix(docs,ws): document unified router/MCP HTTP routes and restore WS 401 auth order
  Files: docs/http-api.md,internal/plugin/websocket_gateway.go scripts/documentation_inventory.py
- `715bc983` — 2026-12-06 00:15:35 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2b4f0d05` — 2026-12-06 03:45:03 +0330 — feat(router): unify HTTP API, MCP, and CLI on shared operation router
  Files: cmd/brain/main.go,cmd/brain/router_cli.go docs/admins.md,docs/developers.md internal/app/admin.go,internal/app/admin_functions.go internal/app/api_response.go,internal/app/app.go internal/app/project_http.go,internal/app/router_http.go internal/cli/cli.go,internal/mcp/http.go internal/mcp/server.go,internal/mcp/stdio.go internal/router/catalog.go,internal/router/remote.go internal/router/router.go,internal/router/types.go tests/router/cross_surface_parity_test.go
- `c597eef1` — 2026-12-05 23:08:40 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `57396549` — 2026-12-06 02:38:23 +0330 — docs(todo): mark database broker, realtime watches, and durable functions sections verified on PG16
  Files: todo.md
- `e82af990` — 2026-12-05 23:05:08 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `63a31b58` — 2026-12-06 02:34:49 +0330 — test(plugin): return userId from auth.identity worker in WebSocket watch Postgres test
  Files: tests/plugin/database_watch_websocket_postgres_test.go
- `d2850153` — 2026-12-05 23:00:44 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `40e55736` — 2026-12-06 02:30:29 +0330 — fix(plugin): handle nil in relationalError, isolate writerCtx on WS unsubscribe, and isolate workflow test table
  Files: internal/plugin/relational_storage.go,internal/plugin/websocket_database_watch.go tests/plugin/durable_functions_dispatcher_postgres_test.go
- `c2f045e3` — 2026-12-05 22:56:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `48ee4f14` — 2026-12-06 02:26:39 +0330 — fix(plugin): flush closed frame before WebSocket unsubscribe close and activate policy in dispatcher test
  Files: internal/plugin/websocket_database_watch.go,tests/plugin/durable_functions_dispatcher_postgres_test.go
- `80d55784` — 2026-12-05 22:51:40 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `1899f2c8` — 2026-12-06 02:21:23 +0330 — fix(plugin): strip sha256 prefix in legacy migration and enable outbox/observation config in PG16 tests
  Files: internal/admin/function_migration.go,tests/plugin/database_watch_websocket_postgres_test.go tests/plugin/postgres_observation_dispatcher_postgres_test.go
- `6d011804` — 2026-12-05 22:45:58 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ba67d6bf` — 2026-12-06 02:15:44 +0330 — test(database): use valid UUID for upsert fixture and drain full outbox batch in trigger test
  Files: tests/database/durable_functions_workflows_postgres_test.go,tests/database/principal_pool_isolation_postgres_test.go
- `0dcb91e7` — 2026-12-05 22:41:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
