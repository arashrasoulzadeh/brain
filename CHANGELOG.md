# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `3f115dcb` — 2026-11-28 16:09:44 +0330 — Display hierarchical function latency with fractional milliseconds
  Files: admin-nextjs/app/functions/[name]/view.tsx
- `579ea3fb` — 2026-11-28 16:09:37 +0330 — Add hierarchical latency rows and fractional millisecond helpers
  Files: admin-nextjs/app/lib/function-inspection.ts
- `c9761434` — 2026-11-28 16:09:30 +0330 — Expose cumulative lifecycle histograms through authenticated Prometheus endpoint
  Files: internal/app/neuron_metrics.go
- `cddeb7b9` — 2026-11-28 16:09:27 +0330 — Expose cumulative lifecycle histograms through authenticated Prometheus endpoint
  Files: internal/cortex/scheduler.go
- `385300ad` — 2026-11-28 12:39:05 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `6b457b5f` — 2026-11-28 16:08:08 +0330 — Add bounded cumulative function lifecycle histograms
  Files: internal/cortex/function_histograms.go
- `d99990f8` — 2026-11-28 16:08:01 +0330 — Collect successful function lifecycle timing histograms
  Files: internal/cortex/telemetry.go
- `3afe03b0` — 2026-11-28 12:37:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ced6b1e6` — 2026-11-28 16:05:15 +0330 — Skip unnecessary tsx loader for isolated JavaScript function worker
  Files: scripts/run-sandboxed-typescript-worker.sh
- `f1c0c78a` — 2026-11-28 16:05:12 +0330 — Skip unnecessary tsx loader for isolated JavaScript function worker
  Files: scripts/run-macos-typescript-worker.sh
- `663d29ed` — 2026-11-28 12:33:01 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `8646f062` — 2026-11-28 16:02:41 +0330 — Instrument function execution lifecycle timings (#66)
  Files: internal/admin/functions.go,internal/execution/function_profile.go internal/neuron/engine.go,internal/neuron/function_runtime.go internal/plugin/typescript_worker.go
- `868d30e4` — 2026-11-28 12:22:19 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `00ab96e7` — 2026-11-28 15:50:38 +0330 — Cover ten-Neuron rotation, operator pause and weighted load preference
  Files: tests/cortex/scheduler_test.go
- `996e5f05` — 2026-11-28 15:50:29 +0330 — Rotate equally loaded Neurons in Cortex placement
  Files: internal/cortex/scheduler.go
- `71019c57` — 2026-11-28 15:49:55 +0330 — Update Neuron refresh action regression tests
  Files: tests/admin-ui/neuron-console.test.mjs
- `23e03bf3` — 2026-11-28 15:49:46 +0330 — Surface Neuron performance report above inventory and rename refresh action
  Files: admin-nextjs/app/workers/view.tsx
- `59a9847e` — 2026-11-28 12:18:36 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `706e350f` — 2026-11-28 15:46:51 +0330 — Add Neuron performance reports and authenticated Prometheus metrics (#65)
  Files: admin-nextjs/app/lib/neuron-dashboard.ts,admin-nextjs/app/workers/view.tsx cmd/brain/main.go,docs/admin-pages/workers.md internal/app/api_response.go,internal/app/app.go internal/app/neuron_metrics.go,internal/app/neuron_status.go internal/cortex/performance.go,tests/admin-ui/neuron-console.test.mjs tests/app/neuron_metrics_test.go,tests/cortex/performance_test.go
- `c092877e` — 2026-11-28 12:09:42 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0b7f3ec5` — 2026-11-28 15:39:31 +0330 — Fix managed Neuron drain calls to target the selected identity
  Files: cmd/brain/dev_neuron_management.go
- `fae344ae` — 2026-11-28 11:52:59 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `714c4281` — 2026-11-28 15:21:16 +0330 — Classify Core placement and reject host-only manifest operations before Neuron dispatch
  Files: docs/unified-execution-architecture.md,internal/plugin/execution_boundary.go internal/plugin/manifest.go,internal/plugin/scheduled_execution.go tests/plugin/execution_boundary_test.go
- `a4701f3d` — 2026-11-28 11:50:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `93bfcf4b` — 2026-11-28 15:20:08 +0330 — Persist operator Neuron placement pauses across Brain restarts
  Files: admin-nextjs/app/lib/neuron-dashboard.ts,admin-nextjs/app/workers/view.tsx cmd/brain/dev_neuron_management.go,cmd/brain/main.go docs/admins.md,docs/unified-execution-architecture.md internal/app/neuron_control.go,internal/cortex/drain_store.go internal/cortex/management.go,internal/cortex/scheduler.go internal/plugin/operator_drains.go,tests/cortex/drain_store_test.go
