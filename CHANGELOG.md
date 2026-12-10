# Changelog

Automatically generated from commits on main.

## Unreleased
- `74d54085` — 2026-12-10 13:55:05 +0330 — fix(database): validate watch ticket digest using SHA-256 byte length
  Files: internal/database/admin_ops.go,tests/database/router_watch_postgres_test.go
- `09c484b6` — 2026-12-10 13:53:37 +0330 — fix(mcp): preserve exact structured response numbers and reject invalid results
  Files: internal/mcp/server.go,tests/router/mcp_response_test.go
- `99b790b8` — 2026-12-10 13:51:04 +0330 — test(router): verify dual credential parity across HTTP CLI and MCP
  Files: tests/router/dual_auth_parity_test.go
- `fcfa4c1a` — 2026-12-10 13:49:54 +0330 — fix(router): preserve dual credentials and block cross-origin credential redirects
  Files: internal/router/remote.go,tests/router/remote_dual_auth_test.go
- `fa51298e` — 2026-12-10 13:24:43 +0330 — test(router): cover response error and project identity contracts
  Files: tests/router/contracts_test.go
- `86505320` — 2026-12-10 13:23:12 +0330 — fix(router): enforce raw JSON payload limit before trimming
  Files: internal/router/types.go,tests/router/json_object_test.go
- `b20a9e2e` — 2026-12-10 13:19:00 +0330 — docs: record verified December 10 coverage and platform results [skip ci]
  Files: todo.md
- `173ee385` — 2026-12-10 13:17:40 +0330 — test(database): exercise malformed typed input across admin dispatcher
  Files: tests/database/router_admin_malformed_postgres_test.go,tests/database/router_admin_postgres_test.go
- `7be0eb59` — 2026-12-10 13:16:23 +0330 — fix(database): fence migration metadata reads and default audit pagination
  Files: internal/database/admin_ops.go,internal/router/database_admin.go tests/database/router_admin_postgres_test.go,tests/database/router_migration_postgres_test.go
- `54111752` — 2026-12-10 13:14:01 +0330 — fix(database): count project health under correct host principals
  Files: internal/database/admin_ops.go,tests/database/router_admin_postgres_test.go tests/database/router_health_postgres_test.go
- `ad6e8ccc` — 2026-12-10 13:12:22 +0330 — test(database): align migration auth fixture with wall clock
  Files: tests/database/router_admin_postgres_test.go
- `faa7b9a6` — 2026-12-10 13:11:41 +0330 — fix(database): recheck migration authorization before commit and bind operator identity
  Files: internal/database/migration_destructive.go,internal/router/database_admin.go tests/database/destructive_migration_postgres_test.go,tests/database/router_admin_postgres_test.go tests/database/router_migration_postgres_test.go
- `803e3af4` — 2026-12-10 13:10:15 +0330 — fix(database): suppress denied watch and deletion results
  Files: internal/database/admin_ops.go,tests/database/router_admin_postgres_test.go tests/database/router_watch_postgres_test.go
- `25dbf118` — 2026-12-10 13:08:42 +0330 — test(database): cover router schedule and trigger CRUD isolation
  Files: tests/database/router_admin_postgres_test.go,tests/database/router_trigger_postgres_test.go
- `9305b6c5` — 2026-12-10 13:07:28 +0330 — fix(database): keep completed workflow step replay immutable
  Files: internal/database/workflows.go,tests/database/durable_functions_workflows_postgres_test.go
- `cee4e10c` — 2026-12-10 13:06:20 +0330 — fix(database): prevent terminal approval replay and suppress denied workflow results
  Files: internal/database/workflows.go,tests/database/router_admin_postgres_test.go tests/database/router_workflow_approval_postgres_test.go
- `dfccf014` — 2026-12-10 09:32:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `91fb5ab1` — 2026-12-10 13:01:58 +0330 — fix(database): validate workflow object inputs and suppress uncommitted runs
  Files: internal/database/workflows.go,tests/database/router_workflow_postgres_test.go
- `b0452985` — 2026-12-10 09:31:02 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c9fbf733` — 2026-12-10 13:00:33 +0330 — style: format workflow replay regression test
  Files: tests/database/router_workflow_postgres_test.go
- `bfa5e4dc` — 2026-12-10 08:49:52 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5054a3ba` — 2026-12-10 12:17:49 +0330 — docs: record verified router and PostgreSQL coverage progress [skip ci]
  Files: todo.md
- `140d030b` — 2026-12-10 12:17:12 +0330 — fix(database): bind workflow idempotency keys to original request identity
  Files: internal/database/workflows.go,tests/database/router_admin_postgres_test.go tests/database/router_workflow_postgres_test.go
- `c90423de` — 2026-12-10 08:47:04 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `86b2ae0d` — 2026-12-10 12:15:51 +0330 — fix(router): default dead-letter inventory pagination and preserve empty arrays
  Files: internal/router/database_admin.go,tests/database/router_admin_postgres_test.go tests/database/router_dead_letter_postgres_test.go
- `2f4e7aad` — 2026-12-09 16:40:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d74ce7fc` — 2026-12-09 20:10:08 +0330 — test(database): verify router credential rollback after session revocation
  Files: tests/database/postgres_test.go,tests/database/router_admin_postgres_test.go
- `e609f15d` — 2026-12-09 16:39:07 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c82f924a` — 2026-12-09 20:08:46 +0330 — fix(database): validate credential lifetime before duration conversion
  Files: internal/router/database_admin.go,tests/database/router_admin_postgres_test.go
- `ddd3bff8` — 2026-12-09 16:30:15 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `09b6490d` — 2026-12-09 19:54:37 +0330 — fix(database): fence router admin transactions with operator and project authorization
  Files: internal/database/admin_ops.go,internal/router/database_admin.go tests/database/postgres_test.go,tests/database/router_admin_postgres_test.go
- `e44e772a` — 2026-12-09 16:17:54 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f9345f73` — 2026-12-09 19:39:19 +0330 — test(router): cover database admin authorization and unavailable storage boundaries
  Files: tests/router/database_admin_boundary_test.go
- `18d1847c` — 2026-12-09 19:38:45 +0330 — fix(router): reject ambiguous HTTP dispatch envelope fields
  Files: internal/app/router_http.go,tests/router/http_dispatch_envelope_test.go
- `4bc7b063` — 2026-12-09 16:06:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f1d1ff6e` — 2026-12-09 19:36:20 +0330 — fix(router): reject malformed remote dispatch responses
  Files: internal/router/remote.go,tests/router/remote_json_test.go
- `9af6c94d` — 2026-12-09 19:35:04 +0330 — fix(router): reject ambiguous remote URLs and unknown scopes
  Files: internal/router/remote.go,tests/router/remote_namespace_test.go
- `a38d4f1d` — 2026-12-09 15:57:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `10d52464` — 2026-12-09 19:25:56 +0330 — fix(router): normalize remote URL and exercise transport boundaries
  Files: internal/router/remote.go,tests/router/remote_transport_test.go
- `0597c116` — 2026-12-09 19:24:29 +0330 — fix(router): reject oversized discovery responses and test remote errors
  Files: internal/router/remote.go,tests/router/remote_response_test.go
- `83fddc0e` — 2026-12-09 15:52:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
