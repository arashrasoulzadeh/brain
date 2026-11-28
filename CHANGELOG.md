# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `445ab4e0` — 2026-11-28 23:15:39 +0330 — Expose exact published database grant syntax in the function editor
  Files: admin-nextjs/app/functions/[name]/view.tsx
- `b1c30792` — 2026-11-28 23:15:02 +0330 — Permit published database bridge frames in the enrolled Neuron client
  Files: internal/synapse/grpc_host_client.go
- `e603ff59` — 2026-11-28 23:14:24 +0330 — Bind published host handlers to durable grants and stage owner mutations until valid results
  Files: internal/admin/functions.go,internal/admin/published_function_database.go internal/plugin/typescript_worker.go
- `b52ddf3e` — 2026-11-28 23:13:51 +0330 — Admit only scoped published database host calls through Neuron and Synapse
  Files: internal/neuron/function_runtime.go,internal/plugin/scheduled_execution.go internal/synapse/host_calls.go,scripts/function-worker.mjs
- `06e7921b` — 2026-11-28 23:13:18 +0330 — Route published function database calls through original caller RLS and broker checks
  Files: internal/plugin/access_management.go,internal/plugin/published_function_database.go internal/plugin/registry_workers.go,internal/plugin/worker.go
- `8ae8e2af` — 2026-11-28 23:12:55 +0330 — Pin exact published database table permissions alongside source and method
  Files: internal/admin/function_publication.go
- `ffba94fe` — 2026-11-28 23:12:42 +0330 — Test immutable published database permissions and explicit republishing
  Files: tests/admin/scheduled_function_test.go
- `c17dd05e` — 2026-11-28 19:21:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a2b39461` — 2026-11-28 22:47:44 +0330 — Merge pull request #72 from arashrasoulzadeh/fix-local-plugin-reload
  Files: 
- `264adc48` — 2026-11-28 22:46:55 +0330 — Exercise actual native dev restart with a stale shared artifact pin
  Files: tests/development/test_dev_neurons.py
- `f799d27f` — 2026-11-28 22:45:54 +0330 — Document safe opt-in local plugin reload and immutable release boundaries
  Files: docs/developers.md
- `a6d99b8f` — 2026-11-28 22:45:41 +0330 — Gate checkout plugin reload behind explicit managed loopback development mode
  Files: cmd/brain/dev_neurons.go,cmd/brain/main.go cmd/brain/production_neurons.go
- `817e27f8` — 2026-11-28 22:45:27 +0330 — Keep shared checkout pins generation-local only in explicit development mode
  Files: internal/plugin/artifact_pins.go
- `86951be4` — 2026-11-28 22:45:16 +0330 — Test checkout-only artifact reload across generations without replacing durable pins
  Files: tests/plugin/artifact_pins_test.go
- `478e3d70` — 2026-11-28 22:42:46 +0330 — Record verified PR 70 integration results and live watch test acceptance gate
  Files: roadmap_backend.md
- `c2b3be30` — 2026-11-28 22:42:36 +0330 — Cover live watch read-policy revocation in the PostgreSQL fixture
  Files: tests/plugin/database_watch_postgres_test.go
- `0d25329d` — 2026-11-28 22:42:12 +0330 — Exercise live PostgreSQL watch handoff, owner isolation, retries and expiry
  Files: tests/plugin/database_watch_postgres_test.go
- `86e7f743` — 2026-11-28 19:11:12 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f331790b` — 2026-11-28 22:40:44 +0330 — Merge pull request #70 from arashrasoulzadeh/database-production-verification
  Files: 
- `cc0d90e9` — 2026-11-28 22:33:42 +0330 — Record PR 69 verification failures and expanded database CI gate
  Files: roadmap_backend.md
