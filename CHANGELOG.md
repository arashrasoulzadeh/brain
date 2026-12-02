# Changelog

Automatically generated from commits on main.

## Unreleased
- `a0f61464` — 2026-12-02 13:01:33 +0330 — test(admin): verify project navigation state isolation and file proxy boundaries
  Files: tests/admin-ui/dom-harness.mjs,tests/admin-ui/file-proxy.test.mjs tests/admin-ui/project-boundaries.test.mjs
- `e8ec4be7` — 2026-12-02 09:24:24 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `90880340` — 2026-12-02 12:54:10 +0330 — test(plugins): cover account pagination, invocation failures and subscription capacity
  Files: tests/coverage/final-plugin-boundaries.test.ts
- `9eaed82a` — 2026-12-02 08:44:53 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `f14002ac` — 2026-12-02 12:11:31 +0330 — test(relay): synchronize shutdown with admitted pending request
  Files: tests/coverage/backend-relay.test.ts
- `7b27d0f7` — 2026-12-02 12:11:15 +0330 — test(tooling): exercise relay request limits and shutdown; fix fixture lint
  Files: tests/coverage/backend-relay.test.ts,tests/coverage/tooling.test.ts
- `13f8e80e` — 2026-12-02 08:17:02 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `169a2a73` — 2026-12-02 11:43:37 +0330 — test(tooling): cover worker dispatch boundaries and portable formatter failures
  Files: scripts/format-typescript.mjs,tests/coverage/tooling.test.ts tests/coverage/typescript-worker-boundaries.test.ts
- `de9d4597` — 2026-12-02 08:12:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b38f68e4` — 2026-12-02 11:41:12 +0330 — test(plugins): cover invitation recovery and IPv6 transport checks
  Files: plugins/files/routes.ts,tests/coverage/invite-https-boundaries.test.ts
- `76bccaf9` — 2026-12-02 11:39:34 +0330 — test(plugins): cover durable auth and dashboard page validation
  Files: tests/auth/durable-dispatch.test.ts,tests/coverage/dashboard-page-edges.test.ts
- `1c1bdd98` — 2026-12-02 11:38:48 +0330 — test(plugins): apply pending matchmaking, subscriptions and table boundary coverage
  Files: tests/coverage/matchmaking-subscription-edges.test.ts,tests/coverage/subscription-table-route-edges.test.ts
- `7e1e5805` — 2026-12-02 11:38:27 +0330 — fix(tests): correct strict TypeScript conversion in stale version fixture
  Files: tests/coverage/function-validation-edges.test.ts
- `58235a78` — 2026-12-01 22:51:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0f455c1d` — 2026-12-02 02:20:51 +0330 — test(plugins): cover database intent and function validation boundaries
  Files: tests/coverage/function-validation-edges.test.ts,tests/database/plugin.test.ts
- `5228d38d` — 2026-12-01 22:46:01 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b1361097` — 2026-12-02 02:15:48 +0330 — test(files): cover upload metadata and streaming boundaries; fix test title lint
  Files: tests/coverage/file-upload-boundaries.test.ts,tests/rooms/matched-room.test.ts
- `a4005426` — 2026-12-01 22:01:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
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
