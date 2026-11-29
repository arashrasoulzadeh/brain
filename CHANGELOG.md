# Changelog

Automatically generated from commits on main.

## Unreleased
- `b0dceff0` — 2026-11-29 13:58:02 +0330 — Merge pull request #80 from arashrasoulzadeh/fix/legacy-snapshot-validation
  Files: 
- `cbfdfdfd` — 2026-11-29 13:57:57 +0330 — Merge pull request #79 from arashrasoulzadeh/fix/database-lease-expiry-fence
  Files: 
- `aebe865c` — 2026-11-29 13:57:29 +0330 — Merge pull request #78 from arashrasoulzadeh/fix/auth-session-cancellation
  Files: 
- `3b8cc388` — 2026-11-29 13:57:25 +0330 — Merge pull request #77 from arashrasoulzadeh/test/database-handoff-recovery
  Files: 
- `5b58eddc` — 2026-11-29 13:02:27 +0330 — fix(database): validate bounded legacy snapshot objects and replay
  Files: internal/database/import.go,tests/database/import_test.go tests/database/legacy_snapshot_postgres_test.go,tests/database/postgres_test.go
- `b2c937f1` — 2026-11-29 12:58:49 +0330 — fix(database): recheck delivery lease at acknowledgment commit
  Files: internal/database/outbox.go,tests/database/scoped_capture_postgres_test.go
- `98ee7f9b` — 2026-11-29 12:53:32 +0330 — fix(database): fence expired change leases after authorization
  Files: internal/database/change_handoff.go,internal/database/change_invalidation.go internal/database/outbox.go,tests/database/scoped_capture_postgres_test.go
- `4cce5a4c` — 2026-11-29 12:36:01 +0330 — fix(auth): preserve request cancellation across identity resolution
  Files: internal/admin/functions.go,internal/plugin/user_session.go internal/plugin/websocket_gateway.go
- `c1741c2c` — 2026-11-29 12:35:09 +0330 — test(auth): reproduce dropped HTTP cancellation during session resolution
  Files: tests/plugin/user_session_cancellation_test.go
- `a4193d06` — 2026-11-29 12:30:23 +0330 — test(database): exercise native HTTP watches and function write invalidations
  Files: tests/plugin/database_published_function_postgres_test.go,tests/plugin/database_published_function_runtime_test.go
- `4dfc2c00` — 2026-11-29 12:21:31 +0330 — test(database): verify receipt recovery and revoked watch delivery against PostgreSQL
  Files: tests/plugin/access_management_test.go,tests/plugin/database_watch_postgres_test.go
- `26b3727a` — 2026-11-28 22:27:04 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d5024d28` — 2026-11-29 01:56:53 +0330 — Merge pull request #75 from arashrasoulzadeh/fix/backend-release-verification
  Files: 
- `7670d21e` — 2026-11-29 01:48:35 +0330 — Exercise concurrent PostgreSQL leases and cross-host recovery
  Files: tests/plugin/database_watch_postgres_test.go
- `2c92a534` — 2026-11-29 01:48:07 +0330 — Check rendered documentation headings independently of permalink labels
  Files: tests/browser/documentation.test.mjs
- `2284ebb4` — 2026-11-29 01:44:07 +0330 — Trigger database CI for integration test changes and require native tests to execute
  Files: .github/workflows/database.yml
- `4a3fe8fd` — 2026-11-29 01:44:04 +0330 — Align browser smoke assertions with the current documentation homepage
  Files: tests/browser/documentation.test.mjs
- `bfdbfcf7` — 2026-11-28 22:10:20 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ce75ca81` — 2026-11-29 01:40:09 +0330 — Prune verified roadmap subtasks and consolidate remaining gates
  Files: roadmap.md
- `885c09df` — 2026-11-28 22:02:00 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9529c6e3` — 2026-11-29 01:27:06 +0330 — Consolidate remaining work into one active roadmap
  Files: .agents/phase-00.md,AGENTS.md implementation/00-local-foundation.md,implementation/01-project-and-plugin-host.md implementation/02-co-op-arena.md,implementation/03-app-data-and-auth.md implementation/04-go-functions-and-turns.md,implementation/05-plugin-ui-and-workflows.md implementation/06-clients-and-release.md,implementation/dynamic-runtime.md implementation/plugin-context-observations.md,phases.md roadmap.md,roadmap_admin.md roadmap_backend.md,roadmap_client.md
- `ceacebdd` — 2026-11-29 01:24:50 +0330 — Merge pull request #74 from arashrasoulzadeh/docs/brain-site-redesign
  Files: 
- `e5db9009` — 2026-11-29 01:23:15 +0330 — docs: redesign Brain landing, navigation, and documentation experience
  Files: README.md,docs/admin-pages/README.md docs/admins.html,docs/admins.md docs/assets/brain.css,docs/assets/brain.svg docs/assets/brand.css,docs/browser-quickstart.md docs/deployment-runbook.md,docs/developers.html docs/developers.md,docs/flutter-quickstart.md docs/http-api.md,docs/index.html docs/index.md,docs/phase-options.html docs/plugin-guides/index.md,docs/plugin-manifest.md docs/quality.md,docs/restore-runbook.md docs/runtime-operations.md,docs/sdk-reference.md docs/site.css,mkdocs.yml scripts/docs_navigation.py,tests/documentation/test_docs_navigation.py
- `d0756402` — 2026-11-29 01:22:14 +0330 — Prune verified roadmap tasks and reconcile duplicated backend checklist
  Files: roadmap.md,roadmap_admin.md roadmap_backend.md
- `cf757e8a` — 2026-11-28 21:50:54 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c3552aeb` — 2026-11-29 01:18:59 +0330 — Merge pull request #71 from arashrasoulzadeh/database-live-watch-integration
  Files: 
- `2b784d36` — 2026-11-29 01:18:44 +0330 — Merge main into database watch integration and reconcile verification roadmap
  Files: roadmap_backend.md
- `a1983cd9` — 2026-11-29 01:17:34 +0330 — Merge pull request #73 from arashrasoulzadeh/published-function-database
  Files: 
- `e3c6facb` — 2026-11-29 01:14:25 +0330 — Verify GET mutation rejection and revocation between staging and database commit
  Files: tests/plugin/database_published_function_postgres_test.go,tests/plugin/database_published_function_runtime_test.go
- `e711f136` — 2026-11-29 01:13:21 +0330 — Show pinned, revoked and republish-required database scopes in function settings
  Files: admin-nextjs/app/functions/[name]/view.tsx,admin-nextjs/app/lib/function-studio.ts docs/functions-runtime.md,tests/admin/function-inspection.test.ts
- `318efda0` — 2026-11-29 01:12:03 +0330 — Expose sanitized operator database denial diagnostics without leaking public details
  Files: internal/admin/functions.go,internal/admin/published_function_database.go roadmap_backend.md,tests/plugin/database_published_function_postgres_test.go
- `275bdecc` — 2026-11-29 01:09:29 +0330 — Recheck authorization before staging, enforce host call budget, record verified PostgreSQL evidence
  Files: internal/admin/published_function_database.go,roadmap_backend.md tests/neuron/function_database_macos_test.go
- `4290c47f` — 2026-11-29 01:08:00 +0330 — Exercise function get/update/delete, independent flags, projection and cross-project denial against PostgreSQL
  Files: tests/plugin/database_published_function_postgres_test.go
- `a2614926` — 2026-11-29 01:07:02 +0330 — Repair workflow YAML and preserve exact native test selectors
  Files: .github/workflows/database.yml
- `aa7ac0ae` — 2026-11-29 01:06:59 +0330 — Repair workflow YAML and preserve exact native test selectors
  Files: .github/workflows/test.yml
- `8e484d3b` — 2026-11-29 01:06:02 +0330 — Use a verified project resolver and bounded native host-call wall time
  Files: internal/neuron/function_warm_pool.go,tests/plugin/database_published_function_postgres_test.go tests/plugin/database_published_function_runtime_test.go
- `8d19cdce` — 2026-11-29 01:04:37 +0330 — Run combined native published database integration in isolated PostgreSQL CI
  Files: .github/workflows/database.yml
- `1ea62fba` — 2026-11-29 01:04:10 +0330 — Complete real HTTP, Cortex, Synapse, Neuron and PostgreSQL publication integration fixture
  Files: tests/plugin/database_published_function_runtime_test.go
- `705285fd` — 2026-11-28 23:27:46 +0330 — Reuse real PostgreSQL fixture for opt-in combined native runtime test
  Files: tests/plugin/database_published_function_postgres_test.go
- `f2a6edcc` — 2026-11-28 23:21:18 +0330 — Run focused publication and transport checks in database CI and record release gates
  Files: .github/workflows/database.yml,docs/database-redesign.md roadmap_backend.md
- `3739d3cf` — 2026-11-28 23:20:34 +0330 — Repair confirmed baseline failures in native restart, workspace inventory and enrollment status
  Files: internal/synapse/grpc_client.go,tests/development/test_dev_neurons.py tests/plugin/all_manifests_test.go
- `c1ae5ede` — 2026-11-28 23:19:38 +0330 — Run native published function sandbox regression in macOS CI
  Files: .github/workflows/test.yml
- `0d8e83d6` — 2026-11-28 23:19:29 +0330 — Verify published database calls in the actual native function sandbox
  Files: tests/neuron/function_database_macos_test.go
- `9b4e388a` — 2026-11-28 23:19:18 +0330 — Exercise actual gRPC nested published database dispatch with original caller identity
  Files: tests/synapse/grpc_nested_test.go
- `39ce6103` — 2026-11-28 23:18:41 +0330 — Share the strict function transport boundary and retain local rejection for forbidden calls
  Files: docs/functions-runtime.md,internal/execution/host_call.go internal/synapse/grpc_host_client.go,internal/synapse/host_calls.go
- `7517049b` — 2026-11-28 23:18:07 +0330 — Exercise final-response revocation and use POST for staged writes
  Files: tests/plugin/database_published_function_postgres_test.go
- `9cc52cc4` — 2026-11-28 23:17:44 +0330 — Fence published reads before returning results and forbid mutations from GET functions
  Files: internal/admin/published_function_database.go
- `1f222ac5` — 2026-11-28 23:17:34 +0330 — Recheck published database caller and table authorization before function result release
  Files: internal/plugin/published_function_database.go
- `c776f889` — 2026-11-28 23:17:15 +0330 — Exercise published function grants, PostgreSQL owner isolation, staged rollback and replay
  Files: tests/plugin/database_published_function_postgres_test.go
- `3d3483b6` — 2026-11-28 23:16:17 +0330 — Test public lease boundary and document published database permissions and write staging
  Files: docs/database-redesign.md,docs/functions-runtime.md tests/synapse/host_calls_test.go
