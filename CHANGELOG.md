# Changelog

Automatically generated from commits on main.

## Unreleased
- `54c5970c` — 2026-12-12 14:39:23 +0330 — fix(storage): serialize direct SQLite appends per handle
  Files: internal/plugin/sqlite_storage.go
- `530efd23` — 2026-12-12 11:04:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `3cc3b819` — 2026-12-12 14:34:31 +0330 — fix(database): reject unsupported credential relationship reads
  Files: internal/database/server_credential_command.go,tests/database/server_credential_command_test.go
- `fe6a691e` — 2026-12-12 14:32:34 +0330 — docs: record relationship JSON correction and CI evidence [skip ci]
  Files: todo.md
- `972b74a5` — 2026-12-12 11:01:39 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `67ec15f3` — 2026-12-12 14:31:25 +0330 — fix(database): reject ambiguous relationship include JSON members
  Files: internal/database/command_json.go,tests/database/relationship_include_json_test.go
- `acb285c8` — 2026-12-12 14:23:21 +0330 — docs: record execution UTF-8 correction and coverage [skip ci]
  Files: todo.md
- `d6d0c8d3` — 2026-12-12 10:53:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b460b68d` — 2026-12-12 14:22:45 +0330 — fix(execution): reject malformed UTF-8 in JSON contract payloads
  Files: internal/execution/contract.go,tests/execution/contract_utf8_test.go
- `7cd3e725` — 2026-12-12 14:20:03 +0330 — docs: record nested admission regression and latest CI evidence [skip ci]
  Files: todo.md
- `515b4de1` — 2026-12-12 10:47:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `87f39b09` — 2026-12-12 14:16:59 +0330 — test(cortex): verify nested parent admission and revocation matrix
  Files: tests/cortex/parent_admission_matrix_test.go
- `4f61efaa` — 2026-12-12 14:11:08 +0330 — docs: record parent assignment lifetime fix and CI evidence [skip ci]
  Files: todo.md
- `0d520e5f` — 2026-12-12 10:40:44 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `4f1c55f5` — 2026-12-12 14:10:25 +0330 — fix(cortex): fence child results to original parent assignment
  Files: internal/cortex/scheduler.go,tests/cortex/parent_reuse_fence_test.go
- `d571e253` — 2026-12-12 14:05:45 +0330 — docs: record combined result budget fix and latest CI coverage [skip ci]
  Files: todo.md
- `16705a10` — 2026-12-12 10:35:16 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
