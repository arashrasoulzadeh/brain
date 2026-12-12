# Changelog

Automatically generated from commits on main.

## Unreleased
- `4829788c` — 2026-12-12 14:04:58 +0330 — fix(cortex): preserve combined result budget when adding profiling
  Files: internal/cortex/scheduler.go,tests/cortex/function_profile_budget_test.go
- `f5acc748` — 2026-12-12 14:00:49 +0330 — fix(docs): restore unique checklist after verification note insertion [skip ci]
  Files: todo.md
- `612ea913` — 2026-12-12 14:00:11 +0330 — docs: record Cortex histogram and full test verification [skip ci]
  Files: todo.md
- `c2487913` — 2026-12-12 10:29:46 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `91354f3b` — 2026-12-12 13:59:23 +0330 — test(cortex): verify complete warm and cold stage histogram inventory
  Files: tests/cortex/function_histogram_observations_test.go
- `93ddcb3c` — 2026-12-12 10:28:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `6498ee8f` — 2026-12-12 13:57:10 +0330 — docs: record Cortex management and ancestry coverage [skip ci]
  Files: todo.md
- `f6d41cd4` — 2026-12-12 13:56:47 +0330 — test(cortex): fence nested ancestry and detached child lifetime
  Files: tests/cortex/nested_ancestry_boundaries_test.go
- `88a74c6b` — 2026-12-12 10:25:28 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e680566a` — 2026-12-12 13:55:17 +0330 — test(cortex): verify operator drain cancellation and capacity boundaries
  Files: tests/cortex/management_boundaries_test.go
- `d8e7f459` — 2026-12-12 13:47:52 +0330 — docs: record Cortex restore verification and CI build correction [skip ci]
  Files: todo.md
- `70cec98c` — 2026-12-12 10:17:28 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a998339a` — 2026-12-12 13:47:17 +0330 — fix(test): disambiguate Synapse registration handshake import
  Files: tests/synapse/registration_exchange_test.go
- `80b88f43` — 2026-12-12 10:16:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `15635ee7` — 2026-12-12 13:46:20 +0330 — test(cortex): verify atomic persistence restore failure boundaries
  Files: tests/cortex/persistence_restore_boundaries_test.go
- `dab9e1b0` — 2026-12-12 13:37:13 +0330 — docs: record deterministic registration verification [skip ci]
  Files: todo.md
- `b6374b40` — 2026-12-12 10:06:51 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `1d486c7e` — 2026-12-12 13:36:37 +0330 — refactor(synapse): make registration exchange error paths deterministic
  Files: internal/synapse/grpc_client.go,internal/synapse/handshake/exchange.go tests/synapse/registration_exchange_test.go
- `983cfd20` — 2026-12-12 13:22:34 +0330 — docs: record Synapse coverage and host handler isolation [skip ci]
  Files: todo.md
- `c86842ad` — 2026-12-12 09:52:04 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `24e34722` — 2026-12-12 13:21:46 +0330 — test(synapse): fence host handlers to accepted project leases
  Files: tests/synapse/host_handler_boundary_test.go
- `e4c1916d` — 2026-12-12 13:14:34 +0330 — docs: record focused Synapse enrollment verification [skip ci]
  Files: todo.md
- `043b0a66` — 2026-12-12 09:44:24 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a9927c89` — 2026-12-12 13:14:13 +0330 — test(synapse): verify enrollment identity and rollover boundaries
  Files: tests/synapse/enrollment_boundaries_test.go
- `b0787e20` — 2026-12-12 13:07:58 +0330 — docs: identify exact Synapse coverage variance [skip ci]
  Files: todo.md
- `247e5679` — 2026-12-12 13:04:24 +0330 — docs: record completed Cortex verification and coverage [skip ci]
  Files: todo.md
- `1cb365a8` — 2026-12-12 12:32:38 +0330 — docs: record focused Cortex histogram contract verification [skip ci]
  Files: todo.md
- `cf1fce0c` — 2026-12-12 09:02:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4c9818da` — 2026-12-12 12:32:13 +0330 — test(cortex): verify histogram bucket units and copy isolation
  Files: tests/cortex/function_histogram_buckets_test.go
- `ce098863` — 2026-12-12 12:30:41 +0330 — docs: record completed deployment verification and coverage [skip ci]
  Files: todo.md
- `8ce57b57` — 2026-12-12 11:59:02 +0330 — docs: record deployment test isolation and latest coverage [skip ci]
  Files: todo.md
- `86586cf1` — 2026-12-12 08:28:43 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2d65e61b` — 2026-12-12 11:58:30 +0330 — fix(test): isolate deployment write fault and retain subprocess coverage
  Files: .github/workflows/coverage.yml,tests/deploy/record_write_limit_linux_test.go
- `37886f22` — 2026-12-12 11:35:46 +0330 — docs: record MCP CI and filesystem failure verification [skip ci]
  Files: todo.md
- `de105129` — 2026-12-12 08:05:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `7824bb0a` — 2026-12-12 11:35:15 +0330 — test(execution): verify runtime digest filesystem failures
  Files: tests/execution/runtime_identity_filesystem_linux_test.go
- `812b9295` — 2026-12-12 08:02:16 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `fb425bb6` — 2026-12-12 11:31:58 +0330 — test(deploy): verify atomic release records survive write failure
  Files: tests/deploy/record_write_limit_linux_test.go
- `d370db3c` — 2026-12-12 01:53:05 +0330 — docs: record MCP protocol and short-write regression verification [skip ci]
  Files: todo.md
- `d34830fd` — 2026-12-11 22:22:52 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `7b1388fd` — 2026-12-12 01:52:32 +0330 — fix(mcp): stop stdio dispatch after truncated response
  Files: internal/mcp/stdio.go,tests/router/mcp_stdio_short_write_test.go
- `95d2e89a` — 2026-12-12 01:51:46 +0330 — fix(mcp): reject ambiguous envelope and tool parameter fields
  Files: internal/mcp/server.go,tests/router/mcp_envelope_admission_test.go
- `f41ccac9` — 2026-12-11 22:20:35 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `531d973a` — 2026-12-12 01:49:24 +0330 — docs: record CLI CI and MCP regression verification [skip ci]
  Files: todo.md
- `a602ed0e` — 2026-12-12 01:48:44 +0330 — fix(mcp): suppress error responses to notifications
  Files: internal/mcp/server.go,tests/router/mcp_notification_errors_test.go
- `d68c1caf` — 2026-12-12 01:47:43 +0330 — fix(mcp): validate arguments before discovery and preserve confirmation
  Files: internal/mcp/server.go,tests/router/mcp_argument_admission_test.go
- `839e4e7c` — 2026-12-11 21:59:51 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `589b60d5` — 2026-12-12 01:27:36 +0330 — docs: record CLI transport and argument admission verification [skip ci]
  Files: todo.md
- `87466772` — 2026-12-12 01:27:05 +0330 — fix(cli): reject unparsed arguments before dispatch
  Files: internal/cli/cli.go,tests/cli/argument_boundaries_test.go
- `38447c4c` — 2026-12-12 01:25:06 +0330 — test(cli): exercise MCP remote transport and default streams
  Files: tests/cli/default_streams_test.go,tests/cli/mcp_execution_test.go
