# Changelog

Automatically generated from commits on main.

## Unreleased
- `0b92e3d1` — 2026-11-29 14:31:03 +0330 — Merge pull request #83 from arashrasoulzadeh/fix/atomic-analytics-outbox-conflict
  Files: 
- `e1f5cd70` — 2026-11-29 14:30:58 +0330 — Merge pull request #82 from arashrasoulzadeh/fix/synapse-credential-lease-bound-host-calls
  Files: 
- `c9ef242c` — 2026-11-29 14:30:53 +0330 — Merge pull request #81 from arashrasoulzadeh/fix/critical-outbox-claim-fencing
  Files: 
- `f97e8270` — 2026-11-29 14:13:21 +0330 — fix(analytics): fence cross-host stale effects in atomic outbox transaction
  Files: internal/plugin/legacy_storage_adapter.go
- `16965435` — 2026-11-29 14:13:19 +0330 — refactor(storage): share exact persisted state snapshot for fenced updates
  Files: internal/plugin/sqlite_storage.go
- `94c4a860` — 2026-11-29 14:12:44 +0330 — test(analytics): reproduce stale cross-host effect and outbox conflict
  Files: tests/plugin/observation_queue_test.go
- `44f6b237` — 2026-11-29 14:09:00 +0330 — fix(synapse): bind mTLS credential lifetime to dispatched work
  Files: internal/synapse/grpc_server.go
- `9480e7d8` — 2026-11-29 14:08:58 +0330 — fix(synapse): revoke nested call contexts when leases terminate
  Files: internal/synapse/host_calls.go
- `13e2a480` — 2026-11-29 14:08:56 +0330 — fix(synapse): cap assignment deadlines at worker credential expiry
  Files: internal/synapse/session.go
- `703e580f` — 2026-11-29 14:08:13 +0330 — test(synapse): fence real mTLS assignments by authenticated certificate expiry
  Files: tests/synapse/grpc_nested_test.go
- `5fa8f291` — 2026-11-29 14:08:10 +0330 — test(synapse): allow controlled certificate expiry in TLS fixtures
  Files: tests/synapse/tls_test.go
- `c4898e2d` — 2026-11-29 14:07:48 +0330 — test(synapse): require immediate revocation of nested host call contexts
  Files: tests/synapse/host_calls_test.go
- `1a17b4ec` — 2026-11-29 14:04:45 +0330 — fix(database): fence expired outbox claims at commit authorization
  Files: internal/database/outbox.go
- `aee3f8a6` — 2026-11-29 14:04:29 +0330 — test(database): reject claims expired during commit authorization
  Files: tests/database/scoped_capture_postgres_test.go
- `7b1d159c` — 2026-11-29 10:30:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
