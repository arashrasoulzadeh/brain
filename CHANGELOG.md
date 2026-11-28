# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `3ddacd34` — 2026-11-28 15:19:13 +0330 — Use trusted project resolvers in scheduled cancellation, credential and observation fixtures
  Files: tests/plugin/scheduled_cancellation_test.go,tests/plugin/scheduled_credential_test.go tests/plugin/scheduled_observation_test.go
- `5aedd02b` — 2026-11-28 15:17:53 +0330 — Merge pull request #64 from arashrasoulzadeh/architecture/durable-execution-history
  Files: 
- `748921e8` — 2026-11-28 15:17:46 +0330 — Integrate persistent history with nested execution and Neuron management
  Files: admin-nextjs/app/lib/neuron-dashboard.ts,admin-nextjs/app/workers/view.tsx cmd/brain/main.go,docs/unified-execution-architecture.md internal/cortex/scheduler.go,tests/admin-ui/neuron-console.test.mjs
- `57df4201` — 2026-11-28 11:47:29 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `15410b6f` — 2026-11-28 15:16:59 +0330 — Merge pull request #63 from arashrasoulzadeh/architecture/neuron-management
  Files: 
- `cad89382` — 2026-11-28 15:16:52 +0330 — Merge main into Neuron management and preserve nested execution
  Files: docs/unified-execution-architecture.md,internal/cortex/scheduler.go
- `470d264e` — 2026-11-28 11:46:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `368de351` — 2026-11-28 15:16:16 +0330 — Merge pull request #62 from arashrasoulzadeh/architecture/nested-draft-execution
  Files: 
- `13e24737` — 2026-11-28 11:44:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `00f9888e` — 2026-11-28 15:06:51 +0330 — Fix Go formatting of execution trace fields
  Files: internal/cortex/telemetry.go
- `e52a7401` — 2026-11-28 15:06:45 +0330 — Fix Go formatting of execution trace fields
  Files: internal/cortex/telemetry.go
- `152c4528` — 2026-11-28 15:06:38 +0330 — Fix Go formatting of execution trace fields
  Files: internal/cortex/telemetry.go
- `e48918b3` — 2026-11-28 15:06:31 +0330 — Fix Go formatting of execution trace fields
  Files: internal/cortex/telemetry.go
- `b6c972d0` — 2026-11-28 15:05:09 +0330 — Verify durable history diagnostics in the operator console
  Files: internal/cortex/scheduler.go,internal/cortex/telemetry.go tests/admin-ui/neuron-console.test.mjs
- `fa6237fb` — 2026-11-28 15:04:36 +0330 — Retain bounded redacted Cortex execution history across Brain restarts
  Files: admin-nextjs/app/lib/neuron-dashboard.ts,admin-nextjs/app/workers/view.tsx cmd/brain/main.go,docs/unified-execution-architecture.md internal/cortex/history.go,internal/cortex/scheduler.go internal/cortex/telemetry.go,internal/plugin/execution_history.go tests/cortex/history_test.go
- `f708a410` — 2026-11-28 15:03:10 +0330 — Test authenticated Neuron controls and managed process recovery
  Files: admin-nextjs/app/workers/view.tsx,tests/admin-ui/neuron-console.test.mjs tests/app/neuron_status_test.go,tests/cortex/management_test.go tests/development/test_dev_neurons.py
- `87772afb` — 2026-11-28 15:01:35 +0330 — Add operator Neuron drain/resume and managed local process controls
  Files: admin-nextjs/app/lib/neuron-dashboard.ts,admin-nextjs/app/workers/view.tsx cmd/brain/dev_neuron_management.go,cmd/brain/dev_neurons.go cmd/brain/main.go,docs/admins.md docs/http-api.md,docs/unified-execution-architecture.md internal/app/app.go,internal/app/neuron_control.go internal/app/neuron_status.go,internal/cortex/management.go internal/cortex/scheduler.go,tests/cortex/management_test.go
- `3bb5d66a` — 2026-11-28 14:58:14 +0330 — Fence nested call responses and add same-session transport and runtime regressions
  Files: docs/developers.md,docs/functions-runtime.md internal/cortex/scheduler.go,internal/synapse/grpc_client.go internal/synapse/grpc_host_client.go,internal/synapse/host_calls.go scripts/function-worker.mjs,scripts/test-runtime-api.mjs tests/admin/scheduled_function_test.go,tests/synapse/grpc_nested_test.go tests/synapse/host_calls_test.go
- `e1ef66a8` — 2026-11-28 11:27:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5a9f8440` — 2026-11-28 14:56:44 +0330 — Run operator drafts on Neurons with bounded read-only host bridge
  Files: docs/functions-runtime.md,docs/unified-execution-architecture.md internal/admin/function_execution.go,internal/admin/functions.go internal/cortex/scheduler.go,internal/neuron/function_runtime.go internal/plugin/typescript_worker.go,internal/plugin/worker_host_call.go internal/synapse/grpc_client.go,scripts/function-worker.mjs tests/admin/scheduled_function_test.go
- `21a41b2d` — 2026-11-28 14:55:32 +0330 — Enable lease-bound host calls and nonqueueing child execution admission
  Files: internal/admin/function_plugin_bridge.go,internal/cortex/scheduler.go internal/execution/host_call.go,internal/plugin/function_read.go internal/plugin/scheduled_execution.go,internal/synapse/grpc_client.go internal/synapse/grpc_host_client.go,internal/synapse/grpc_server.go internal/synapse/host_calls.go,internal/synapse/session.go tests/cortex/nested_test.go,tests/synapse/host_calls_test.go
- `40d72486` — 2026-11-28 14:45:50 +0330 — Ignore generated Next.js environment declarations during development watching
  Files: scripts/dev-stack.py,tests/development/test_dev_stack.py
- `033e839f` — 2026-11-28 14:45:24 +0330 — Watch source changes and restart the entire native development stack
  Files: Makefile,docs/developers.md scripts/dev-stack.py,tests/development/test_dev_stack.py
- `0fd05f02` — 2026-11-28 14:43:45 +0330 — Wait for Brain HTTP liveness before launching development admin
  Files: docs/developers.md,scripts/dev-stack.py tests/development/test_dev_stack.py
