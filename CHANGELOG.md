# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `969e60f8` — 2026-12-11 21:52:19 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `26634530` — 2026-12-12 01:19:45 +0330 — docs: record CLI regression verification and latest CI [skip ci]
  Files: todo.md
- `9749968c` — 2026-12-12 01:19:25 +0330 — test(cli): exercise admission, scope and credential precedence
  Files: tests/cli/admission_test.go
- `dda08b45` — 2026-12-11 21:48:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e6221a69` — 2026-12-12 01:18:26 +0330 — fix(cli): report response output failures without repeating dispatch
  Files: internal/cli/cli.go,tests/cli/call_output_test.go
- `51d0c21c` — 2026-12-11 18:26:20 +0330 — docs: record legacy import boundary verification and latest CI [skip ci]
  Files: todo.md
- `c042a976` — 2026-12-11 14:55:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9f339bd9` — 2026-12-11 18:25:23 +0330 — test(database): cover legacy stream limits and failure propagation
  Files: tests/database/legacy_stream_boundaries_test.go
- `3834645f` — 2026-12-11 14:25:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `35b890ae` — 2026-12-11 17:54:33 +0330 — docs: record verified builder and query coverage evidence [skip ci]
  Files: todo.md
- `4cd413df` — 2026-12-11 17:54:18 +0330 — test(database): cover query filter and composite cursor admission
  Files: tests/database/query_admission_boundaries_test.go
- `4e58f236` — 2026-12-11 13:33:40 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5fe2ebfe` — 2026-12-11 17:03:37 +0330 — docs: record database builder coverage and verification [skip ci]
  Files: todo.md
- `933390ce` — 2026-12-11 17:03:20 +0330 — test(database): cover mutation metadata and upsert permissions
  Files: tests/database/mutation_metadata_boundaries_test.go
- `97b7f4f4` — 2026-12-11 13:33:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `eef81b20` — 2026-12-11 17:01:58 +0330 — test(database): cover wire normalization and scalar binding boundaries
  Files: tests/database/value_boundaries_test.go
- `3fcd3067` — 2026-12-11 13:23:25 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b85d88b8` — 2026-12-11 16:53:08 +0330 — docs: record exact coverage blocks and bulk admission verification [skip ci]
  Files: todo.md
- `161f4a5f` — 2026-12-11 16:52:31 +0330 — test(database): exercise uncovered bulk mutation admission blocks
  Files: tests/database/bulk_admission_boundaries_test.go
- `bcf5e4a3` — 2026-12-11 13:19:10 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2e12b0df` — 2026-12-11 16:48:53 +0330 — test(project): verify configuration rollback and invalid settings
  Files: tests/project/configure_persistence_test.go
- `75cbc72a` — 2026-12-11 16:47:23 +0330 — docs: record MCP and project boundary coverage evidence [skip ci]
  Files: todo.md
- `2d6afb30` — 2026-12-11 13:17:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4bc23675` — 2026-12-11 16:47:00 +0330 — test(project): cover URL identity admission boundaries
  Files: tests/project/url_admission_boundaries_test.go
- `f7008aa9` — 2026-12-11 13:14:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b305e31a` — 2026-12-11 16:44:13 +0330 — test(mcp): exercise JSON-RPC dispatch and confirmation boundaries
  Files: tests/router/mcp_dispatch_boundaries_test.go
- `c73bbf11` — 2026-12-11 13:04:26 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `512142c4` — 2026-12-11 16:33:26 +0330 — docs: record completed CI and MCP transport verification [skip ci]
  Files: todo.md
- `b9264568` — 2026-12-11 16:33:10 +0330 — test(mcp): exercise HTTP admission and stdio transport failures
  Files: tests/router/mcp_transport_boundaries_test.go
- `cfeaf9ad` — 2026-12-11 10:46:58 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `005f6ea6` — 2026-12-11 14:14:53 +0330 — docs: record operator and scoped query regression verification [skip ci]
  Files: todo.md
- `f4f6a5d8` — 2026-12-11 14:14:26 +0330 — fix(project): reject malformed queries before scoped HTTP dispatch
  Files: internal/project/url_middleware.go,tests/project/url_query_boundary_test.go
