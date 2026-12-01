# Changelog

Automatically generated from commits on main.

## Unreleased
- `224f06a5` — 2026-12-02 01:30:57 +0330 — test(plugins): cover dashboard authorization and function scheduling rejection paths
  Files: tests/coverage/dashboard-scheduling-edges.test.ts
- `4d413c26` — 2026-12-02 01:30:01 +0330 — test(plugins): cover arena, matched game, room, compiler and table admission edges
  Files: tests/arena/arena-routes.test.ts,tests/coverage/remaining-plugin-edges.test.ts tests/games/matched-tic-tac-toe.test.ts,tests/rooms/matched-room.test.ts
- `a2b5796a` — 2026-12-01 21:58:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `76cd8a26` — 2026-12-02 01:28:25 +0330 — test(database): verify operator function transaction commit and retry against PostgreSQL
  Files: tests/plugin/database_published_function_postgres_test.go
- `fe8e84f2` — 2026-12-01 21:56:59 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b898db47` — 2026-12-02 01:26:46 +0330 — test(sdk): exercise guest credential rejection and renewal boundaries
  Files: tests/client/guest-auth-client.test.ts
- `56e670d3` — 2026-12-01 21:52:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `07cb3ac9` — 2026-12-02 01:22:05 +0330 — test(sdk): close remaining game watch transport and cancellation coverage
  Files: clients/javascript/src/game.ts,tests/client/game-client.test.ts
- `e16061f7` — 2026-12-01 19:22:21 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `6eaa4a58` — 2026-12-01 22:52:07 +0330 — fix(sdk): bound game watch frames by bytes and cover decoding and retry boundaries
  Files: clients/javascript/src/game.ts,tests/client/game-client.test.ts
- `2b071118` — 2026-12-01 18:53:24 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f9d86e5c` — 2026-12-01 22:23:10 +0330 — test(sdk): cover database operations, query isolation and table identifier boundaries
  Files: clients/javascript/src/database.ts,tests/client/database-boundary-coverage.test.ts
- `be24178c` — 2026-12-01 18:45:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `7d4e0ea8` — 2026-12-01 22:13:40 +0330 — test(functions): assert exact malformed bridge error and missing transaction routes
  Files: tests/coverage/function-worker.test.ts,tests/plugin/database_function_transaction_test.go
- `f94b807f` — 2026-12-01 22:13:08 +0330 — test(functions): cover worker deadline and persisted transaction authorization
  Files: internal/admin/function_database_intent_coverage_test.go,tests/coverage/function-worker.test.ts
- `c138c5c8` — 2026-12-01 17:17:47 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b0e8f7b3` — 2026-12-01 20:45:27 +0330 — test(go): use a write-bearing staged transaction fixture
  Files: internal/admin/function_database_intent_coverage_test.go
- `5f35e37d` — 2026-12-01 20:45:12 +0330 — test(go): verify staged function intent lifecycle and execution error redaction
  Files: internal/admin/function_database_intent_coverage_test.go
- `f56f25f7` — 2026-12-01 17:14:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2185b065` — 2026-12-01 20:44:18 +0330 — test(functions): exercise real sandbox worker and bound raw invocation before parsing
  Files: scripts/function-worker.mjs,tests/coverage/function-worker.test.ts
- `c62ec580` — 2026-12-01 16:41:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5ab960a1` — 2026-12-01 20:10:55 +0330 — fix(android): dispatch blocking HTTP directly and verify remaining coverage boundaries
  Files: clients/android/src/main/kotlin/com/brain/client/NativeHttpTransport.kt,tests/android/GameWatchTest.kt tests/android/NativeHttpTransportTest.kt
- `d37e531a` — 2026-12-01 16:38:08 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `fc054a98` — 2026-12-01 20:07:54 +0330 — fix(android): reject malformed HTTP decoding and cover transport retry boundaries
  Files: clients/android/src/main/kotlin/com/brain/client/NativeHttpTransport.kt,tests/android/GameWatchTest.kt tests/android/NativeHttpBoundaryTest.kt
- `b14b1c5d` — 2026-12-01 16:30:42 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `82666ca3` — 2026-12-01 20:00:08 +0330 — test(android): verify initial snapshot timeout and admission retry policy
  Files: clients/android/src/main/kotlin/com/brain/client/GameWatch.kt,tests/android/GameWatchTest.kt
- `cbfa5f91` — 2026-12-01 16:28:19 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `807991de` — 2026-12-01 19:57:56 +0330 — test(android): verify bounded socket callbacks and failure classification
  Files: clients/android/src/main/kotlin/com/brain/client/GameWatch.kt,tests/android/WatchFrameListenerTest.kt
- `8624221c` — 2026-12-01 16:25:58 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `71ed6ad1` — 2026-12-01 19:54:41 +0330 — test(android): verify canonical origins and reject malformed watch admission tickets
  Files: tests/android/NativeHttpBoundaryTest.kt
- `0c759e10` — 2026-12-01 16:23:39 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c6c22a32` — 2026-12-01 19:52:56 +0330 — test(clients): verify arena roster limits and explicit recovery sequence validation
  Files: clients/android/src/main/kotlin/com/brain/client/MatchedArena.kt,tests/native/arena-responses.json
- `9092cdd6` — 2026-12-01 16:17:42 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `01deb4c6` — 2026-12-01 19:47:27 +0330 — test(clients): extend malformed game fixtures and simplify explicit parser rejection
  Files: clients/android/src/main/kotlin/com/brain/client/GameSnapshot.kt,tests/native/game-snapshots.json
- `14409d61` — 2026-12-01 16:13:27 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `dc0aff8d` — 2026-12-01 19:43:08 +0330 — test(android): exercise WebSocket upgrade retry and strict frame parsing
  Files: tests/android/GameWatchTest.kt
- `d3017828` — 2026-12-01 16:08:33 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `540bf2f5` — 2026-12-01 19:36:44 +0330 — test(android): verify player argument and session rejection before side effects
  Files: tests/android/NativeHttpBoundaryTest.kt
- `9f45c5a6` — 2026-12-01 16:04:58 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a9675901` — 2026-12-01 19:34:41 +0330 — fix(ci): run Flutter Chrome acceptance from conventional test root
  Files: .github/workflows/coverage.yml
- `b1928276` — 2026-12-01 16:04:16 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `041aaf0f` — 2026-12-01 19:33:18 +0330 — test(android): verify complete game and arena projections and integral bounds
  Files: tests/android/ArenaResponseContractTest.kt,tests/android/GameSnapshotContractTest.kt
- `c1e2b7e8` — 2026-12-01 16:02:34 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c6f9ff6f` — 2026-12-01 19:32:19 +0330 — fix(ci): stage Flutter browser test within package root
  Files: .github/workflows/coverage.yml
- `101953c3` — 2026-12-01 15:57:22 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `773989c5` — 2026-12-01 19:26:19 +0330 — test(flutter): enforce native credential storage policy in VM and browser
  Files: .github/workflows/coverage.yml,clients/flutter/lib/platform_secure_token_storage.dart clients/flutter/lib/src/native_storage_policy.dart,tests/flutter-web/native_storage_policy_test.dart tests/flutter/native_storage_policy_test.dart
- `2b370b99` — 2026-12-01 15:50:20 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d4359379` — 2026-12-01 19:18:56 +0330 — test(flutter): verify abandoned WebSocket upgrade cleanup and record Android acceptance
  Files: clients/android/README.md,clients/flutter/lib/game_watch.dart clients/flutter/lib/native_http_transport.dart,clients/flutter/lib/src/watch_upgrade.dart tests/flutter/watch_upgrade_test.dart,todo.md
- `9e063bde` — 2026-12-01 15:45:50 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `96a48061` — 2026-12-01 19:14:58 +0330 — test(flutter): verify exact WebSocket upgrade destination boundary
  Files: clients/flutter/lib/game_watch.dart,clients/flutter/lib/native_http_transport.dart clients/flutter/lib/src/watch_http_client.dart,tests/flutter/watch_http_client_test.dart
