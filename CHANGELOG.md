# Changelog

Automatically generated from commits on main.

## Unreleased
- `10c02f01` — 2026-11-28 19:51:29 +0330 — Merge pull request #67 from arashrasoulzadeh/database-redesign
  Files: 
- `9ca675cc` — 2026-11-28 19:51:25 +0330 — Fix database integration test gofmt spacing
  Files: tests/database/postgres_test.go
- `f05553cf` — 2026-11-28 16:47:47 +0330 — Add bounded, repeatable legacy SQLite snapshot import (unverified)
  Files: cmd/brain/database.go,cmd/brain/database_import.go docs/database-redesign.md,internal/database/import.go tests/database/import_test.go,tests/database/postgres_test.go
- `3322ff6e` — 2026-11-28 16:46:32 +0330 — Add native PostgreSQL integration gate and database rollout documentation
  Files: .github/workflows/database.yml,cmd/brain/main.go docs/admins.md,docs/database-redesign.md docs/developers.md,roadmap_backend.md tests/database/postgres_test.go
- `e245098d` — 2026-11-28 16:45:08 +0330 — Wire explicit PostgreSQL startup and trusted schema provisioning CLI (unverified)
  Files: cmd/brain/database.go,cmd/brain/main.go internal/app/app.go,internal/database/catalog.go internal/database/command.go,internal/plugin/relational_storage.go plugins/database/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts tests/database/scope_test.go
- `d7c90cee` — 2026-11-28 16:44:00 +0330 — Add operator-only database plugin and broker-bound relational adapter (unverified)
  Files: docs/plugin-guides/database.md,internal/plugin/legacy_table_admin.go internal/plugin/relational_storage.go,plugins/README.md plugins/database/index.ts,plugins/database/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/database/plugin.test.ts
- `5907cbb9` — 2026-11-28 16:43:22 +0330 — Add bounded relational commands with native queries and retry execution (unverified)
  Files: internal/database/command.go,tests/database/command_test.go
- `c3bfa170` — 2026-11-28 16:42:40 +0330 — Add transactional idempotency and native change outbox primitives (unverified)
  Files: internal/database/catalog.go,internal/database/journal.go internal/database/provision.go,internal/database/schema.go
- `d518f77c` — 2026-11-28 16:41:53 +0330 — Add native catalog inspection and lossless bounded SQL results (unverified)
  Files: internal/database/catalog.go,internal/database/result.go internal/database/value.go,tests/database/value_test.go
- `9538cc24` — 2026-11-28 16:41:11 +0330 — Add native managed table definitions and isolated namespace provisioning (unverified)
  Files: internal/database/provision.go,internal/database/schema.go tests/database/schema_test.go
- `55875eca` — 2026-11-28 16:40:26 +0330 — Add parameterized inserts and optimistic record mutations (unverified)
  Files: internal/database/mutation.go,tests/database/mutation_test.go
- `23683932` — 2026-11-28 16:39:20 +0330 — Vendor pinned PostgreSQL driver and bounded host pool (unverified)
  Files: go.mod,go.sum internal/database/pool.go,vendor/github.com/lib/pq/LICENSE vendor/github.com/lib/pq/README.md,vendor/github.com/lib/pq/array.go vendor/github.com/lib/pq/as.go,vendor/github.com/lib/pq/as_go126.go vendor/github.com/lib/pq/buf.go,vendor/github.com/lib/pq/conn.go vendor/github.com/lib/pq/conn_go18.go,vendor/github.com/lib/pq/connector.go vendor/github.com/lib/pq/copy.go,vendor/github.com/lib/pq/deprecated.go vendor/github.com/lib/pq/doc.go,vendor/github.com/lib/pq/encode.go vendor/github.com/lib/pq/error.go,vendor/github.com/lib/pq/internal/pgpass/pgpass.go vendor/github.com/lib/pq/internal/pgservice/pgservice.go,vendor/github.com/lib/pq/internal/pqsql/copy.go vendor/github.com/lib/pq/internal/pqtime/loc.go,vendor/github.com/lib/pq/internal/pqtime/pqtime.go vendor/github.com/lib/pq/internal/pqutil/path.go,vendor/github.com/lib/pq/internal/pqutil/perm.go vendor/github.com/lib/pq/internal/pqutil/perm_unsupported.go,vendor/github.com/lib/pq/internal/pqutil/pqutil.go vendor/github.com/lib/pq/internal/pqutil/user_other.go,vendor/github.com/lib/pq/internal/pqutil/user_posix.go vendor/github.com/lib/pq/internal/pqutil/user_windows.go,vendor/github.com/lib/pq/internal/proto/proto.go vendor/github.com/lib/pq/internal/proto/sz_32.go,vendor/github.com/lib/pq/internal/proto/sz_64.go vendor/github.com/lib/pq/krb.go,vendor/github.com/lib/pq/notice.go vendor/github.com/lib/pq/notify.go,vendor/github.com/lib/pq/oid/doc.go vendor/github.com/lib/pq/oid/types.go,vendor/github.com/lib/pq/pqerror/codes.go vendor/github.com/lib/pq/pqerror/pqerror.go,vendor/github.com/lib/pq/quote.go vendor/github.com/lib/pq/rows.go,vendor/github.com/lib/pq/scram/scram.go vendor/github.com/lib/pq/ssl.go,vendor/github.com/lib/pq/stmt.go vendor/modules.txt
- `b172ecf4` — 2026-11-28 16:36:53 +0330 — Add bounded parameterized relational select builder (unverified)
  Files: internal/database/query.go,internal/database/value.go tests/database/query_test.go
- `b8c8f162` — 2026-11-28 16:36:31 +0330 — Add scoped PostgreSQL transaction primitives and boundary tests (unverified)
  Files: internal/database/scope.go,internal/database/transaction.go tests/database/scope_test.go
- `14065c09` — 2026-11-28 13:04:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `19317bed` — 2026-11-28 16:34:34 +0330 — Cover concurrent table appends and exact numeric persistence
  Files: admin-nextjs/app/components/database-panel.tsx,internal/plugin/legacy_table_admin_test.go
- `728103e9` — 2026-11-28 13:04:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `da787b4a` — 2026-11-28 16:34:08 +0330 — Rebuild database workspace around revision-safe row and schema editing
  Files: admin-nextjs/app/components/admin-renderer.tsx,admin-nextjs/app/components/database-panel.tsx admin-nextjs/app/lib/admin-sdk.ts,docs/admin-pages/database.md internal/plugin/legacy_storage_adapter.go,internal/plugin/sqlite_storage.go
- `fab6ddb0` — 2026-11-28 13:02:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e18fc1b5` — 2026-11-28 16:32:44 +0330 — Default local macOS warm pools; atomically append table rows and classify revision conflicts
  Files: cmd/brain/dev_neurons.go,cmd/brain/neuron.go docs/functions-runtime.md,internal/app/admin.go internal/app/project_http.go,internal/plugin/sqlite_storage.go
- `fd836913` — 2026-11-28 13:01:59 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `bf40682a` — 2026-11-28 16:30:55 +0330 — Benchmark exact local warm and cold stage percentiles without metrics credentials
  Files: docs/functions-runtime.md,scripts/benchmark-functions.py
- `200aba3d` — 2026-11-28 13:00:45 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2505d647` — 2026-11-28 16:30:35 +0330 — Test SQLite migration and concurrent logs; correct nested timing precision
  Files: admin-nextjs/app/functions/[name]/view.tsx,admin-nextjs/app/lib/function-inspection.ts docs/functions-runtime.md,internal/admin/function_logs_test.go internal/admin/functions.go,internal/cortex/scheduler.go
- `72a8ab87` — 2026-11-28 13:00:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `33bfd122` — 2026-11-28 16:30:02 +0330 — Bound shared warm startup contention and expose exact Cortex assignment and wait timings
  Files: cmd/brain/dev_neurons.go,internal/admin/functions.go internal/cortex/function_histograms.go,internal/cortex/scheduler.go internal/cortex/telemetry.go,internal/execution/function_profile.go internal/neuron/function_runtime.go,internal/neuron/function_warm_pool.go internal/neuron/warm_start_gate_darwin.go,internal/neuron/warm_start_gate_other.go
- `6044ab8e` — 2026-11-28 12:59:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `947ce27b` — 2026-11-28 16:29:16 +0330 — Replace quadratic function log rewrites with indexed SQLite inserts and atomic migration
  Files: docs/functions-runtime.md,internal/admin/function_logs.go internal/admin/functions.go
- `325ea134` — 2026-11-28 12:55:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `65c539af` — 2026-11-28 16:24:32 +0330 — Support authenticated draft benchmarks and document comparable cold/warm runs
  Files: docs/functions-runtime.md,scripts/benchmark-functions.py
- `567eda89` — 2026-11-28 16:24:02 +0330 — Add local HTTP function benchmark with latency percentiles and warm hit metrics
  Files: scripts/benchmark-functions.py
- `1a9a8c4a` — 2026-11-28 12:51:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `47cf3dcd` — 2026-11-28 16:21:04 +0330 — Allow explicit local-only prewarming of operator draft tests
  Files: cmd/brain/dev_neurons.go,cmd/brain/neuron.go docs/functions-runtime.md,internal/neuron/function_runtime.go internal/neuron/function_warm_pool.go
- `97e5653b` — 2026-11-28 16:20:36 +0330 — Add opt-in real Seatbelt warm sandbox isolation smoke test
  Files: tests/neuron/function_warm_macos_test.go
- `5e4e4707` — 2026-11-28 16:20:15 +0330 — Scope warm pool lifetime to Synapse sessions and document local benchmarks
  Files: cmd/brain/neuron.go,docs/functions-runtime.md internal/neuron/function_warm_pool.go
- `57be20cc` — 2026-11-28 12:50:03 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `350a81b7` — 2026-11-28 16:19:49 +0330 — Key warm pools by stable verified identity and test single-use lifecycle
  Files: internal/cortex/function_histograms.go,internal/neuron/function_runtime.go internal/neuron/function_warm_pool.go,internal/neuron/function_warm_pool_test.go tests/execution/function_profile_test.go
- `dac53628` — 2026-11-28 12:49:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9f610ec9` — 2026-11-28 16:19:11 +0330 — Profile trusted macOS shell boundary and post-launcher readiness remainder
  Files: internal/admin/functions.go,internal/cortex/function_histograms.go internal/execution/function_profile.go,internal/neuron/function_runtime.go internal/plugin/macos_worker.go,internal/plugin/typescript_worker.go scripts/run-macos-typescript-worker.sh
- `65cfaa82` — 2026-11-28 16:18:38 +0330 — Add opt-in artifact-bound single-use macOS function sandbox prewarming
  Files: cmd/brain/dev_neurons.go,cmd/brain/neuron.go internal/admin/functions.go,internal/cortex/function_histograms.go internal/execution/function_profile.go,internal/neuron/function_runtime.go internal/neuron/function_warm_pool.go
- `f12f2f88` — 2026-11-28 12:45:35 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a93140fb` — 2026-11-28 16:15:15 +0330 — Eliminate external uname and basename processes from macOS sandbox startup
  Files: scripts/run-macos-typescript-worker.sh
- `e2a4af57` — 2026-11-28 12:43:30 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a9605805` — 2026-11-28 16:12:49 +0330 — Test profiling bounds, compatibility and user payload preservation
  Files: tests/execution/function_profile_test.go
- `1467fe7e` — 2026-11-28 16:12:39 +0330 — Expose Node startup measurements in execution logs and Prometheus histograms
  Files: internal/cortex/telemetry.go
- `4c03760d` — 2026-11-28 16:12:37 +0330 — Expose Node startup measurements in execution logs and Prometheus histograms
  Files: internal/cortex/function_histograms.go
- `33b4a000` — 2026-11-28 16:12:34 +0330 — Expose Node startup measurements in execution logs and Prometheus histograms
  Files: internal/admin/functions.go
- `c7a7a1fb` — 2026-11-28 16:12:21 +0330 — Decode bounded optional Node startup stage measurements
  Files: internal/execution/function_profile.go
- `a97e1ba7` — 2026-11-28 12:40:45 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d481e6ff` — 2026-11-28 16:10:28 +0330 — Measure Node initialization, descriptor loading and VM setup
  Files: scripts/function-worker.mjs
