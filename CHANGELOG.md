# Changelog

Automatically generated from commits on main.

## Unreleased
- `46a7d0d7` — 2026-11-30 16:42:18 +0330 — Recover JavaScript guest sessions across access expiry
  Files: clients/javascript/src/guest-auth.ts,docs/browser-quickstart.md tests/client/guest-auth-client.test.ts
- `7e1b207e` — 2026-11-30 13:11:20 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `7ce268a6` — 2026-11-30 16:41:09 +0330 — Persist fixed-lifetime guest recovery credentials
  Files: docs/plugin-guides/auth.md,internal/app/project_http.go internal/plugin/legacy_auth_storage.go,internal/plugin/legacy_auth_storage_test.go plugins/auth/plugin.yaml,plugins/auth/service.ts plugins/sdk-typescript/src/manifest-operations.generated.d.ts,scripts/test-runtime-api.mjs tests/auth/durable-dispatch.test.ts
- `0e489b37` — 2026-11-30 13:03:12 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `424ef047` — 2026-11-30 16:33:00 +0330 — Add guest bootstrap and durable session resume endpoint
  Files: clients/javascript/src/guest-auth.ts,clients/javascript/src/index.ts docs/browser-quickstart.md,docs/plugin-guides/auth.md internal/app/project_http.go,internal/plugin/legacy_auth_storage.go internal/plugin/legacy_auth_storage_test.go,plugins/auth/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,scripts/test-runtime-api.mjs tests/client/guest-auth-client.test.ts
- `91cb06e9` — 2026-11-30 12:56:36 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ed359a4b` — 2026-11-30 16:26:23 +0330 — fix(client): constrain game bearer transport and track remaining verification
  Files: clients/javascript/src/game.ts,tests/client/game-client.test.ts todo.md
- `4560bf7d` — 2026-11-30 12:55:21 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `8b5ef013` — 2026-11-30 16:25:09 +0330 — feat(client): add browser game watch reconnect and revision recovery
  Files: clients/javascript/src/game.ts,clients/javascript/src/index.ts docs/browser-quickstart.md,docs/sdk-reference.md tests/client/game-client.test.ts
- `6fdb6a22` — 2026-11-30 12:33:10 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `36e5201f` — 2026-11-30 16:02:32 +0330 — test(games): verify two-session socket broadcasts and revocation
  Files: tests/plugin/matched_game_watch_test.go
- `5e14d47e` — 2026-11-30 12:31:35 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `05bebe56` — 2026-11-30 16:01:21 +0330 — feat(games): push authorized committed snapshots to game watch sockets
  Files: docs/http-api.md,docs/plugin-guides/games.md internal/plugin/legacy_matched_game_storage.go,internal/plugin/registry_workers.go internal/plugin/websocket_gateway.go,internal/plugin/websocket_registry.go plugins/games/index.ts,plugins/games/matched-game.ts plugins/games/plugin.yaml,plugins/sdk-typescript/src/manifest-operations.generated.d.ts tests/games/matched-tic-tac-toe.test.ts,tests/plugin/matched_game_test.go
- `d8e0ae70` — 2026-11-30 11:54:11 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `decf95e3` — 2026-11-30 15:23:57 +0330 — feat(games): admit authenticated game moves and snapshots on WebSocket gateway
  Files: docs/http-api.md,docs/plugin-guides/games.md internal/plugin/legacy_matched_game_storage.go,plugins/games/index.ts plugins/games/matched-game.ts,plugins/games/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/games/matched-tic-tac-toe.test.ts tests/plugin/matched_game_test.go
- `12239831` — 2026-11-30 11:52:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `a307d9c6` — 2026-11-30 15:22:27 +0330 — style(tests): format matched-game replay fixture
  Files: tests/plugin/matched_game_test.go
- `43b1d0c5` — 2026-11-30 09:14:07 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `bd7b8c8c` — 2026-11-30 12:43:52 +0330 — feat(games): persist authenticated move replay history with board state
  Files: docs/http-api.md,docs/plugin-guides/games.md internal/plugin/legacy_matched_game_storage.go,tests/plugin/matched_game_test.go
- `6d2c1a09` — 2026-11-30 09:11:14 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `621b5ed2` — 2026-11-30 12:41:04 +0330 — test(observations): preserve valid queue identity in rollback fixture
  Files: internal/plugin/observation_failure_matrix_test.go
- `52b6a2c0` — 2026-11-30 09:10:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d943f8b9` — 2026-11-30 12:40:44 +0330 — feat(analytics): capture durable game completion observations
  Files: docs/plugin-guides/analytics.md,docs/plugin-guides/games.md internal/plugin/legacy_storage_adapter.go,plugins/analytics/index.ts plugins/analytics/plugin.yaml,tests/analytics/coverage-edges.test.ts tests/plugin/matched_game_test.go
- `bf41361e` — 2026-11-30 09:08:14 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9971e3e7` — 2026-11-30 12:37:55 +0330 — feat(games): enqueue terminal match observations atomically
  Files: docs/plugin-guides/games.md,internal/plugin/legacy_matched_game_storage.go plugins/games/matched-game.ts,plugins/games/plugin.yaml tests/games/matched-tic-tac-toe.test.ts,tests/plugin/matched_game_test.go
- `21d06a19` — 2026-11-29 23:29:59 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `753d269f` — 2026-11-30 02:59:45 +0330 — fix(games): commit final board and Arena win or draw atomically
  Files: docs/http-api.md,docs/plugin-guides/arena.md docs/plugin-guides/games.md,internal/plugin/legacy_arena_storage.go internal/plugin/legacy_matched_game_storage.go,plugins/arena/match-results.ts plugins/arena/state-machine.ts,plugins/arena/types.ts plugins/games/matched-game.ts,tests/arena/arena-routes.test.ts tests/plugin/matched_game_test.go,todo.md
- `0364d656` — 2026-11-29 23:17:13 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `84e6ecdb` — 2026-11-30 02:47:00 +0330 — feat(games): persist authenticated matched-room tic-tac-toe gameplay
  Files: docs/http-api.md,docs/plugin-guides/games.md internal/plugin/legacy_matched_game_storage.go,internal/plugin/legacy_storage_adapter.go internal/plugin/legacy_table_admin.go,internal/plugin/registry_workers.go internal/plugin/user_session.go,plugins/games/index.ts plugins/games/matched-game.ts,plugins/games/plugin.yaml plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/games/matched-tic-tac-toe.test.ts tests/plugin/matched_game_test.go,todo.md
- `db5c1dd6` — 2026-11-29 22:52:23 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `48e75e84` — 2026-11-30 02:22:11 +0330 — feat(arena): expose authorized player snapshots and sequence recovery
  Files: docs/http-api.md,docs/plugin-guides/arena.md internal/plugin/legacy_arena_storage.go,internal/plugin/legacy_matched_arena_storage.go internal/plugin/legacy_storage_adapter.go,internal/plugin/legacy_table_admin.go internal/plugin/user_session.go,plugins/arena/index.ts plugins/arena/plugin.yaml,plugins/arena/state-machine.ts plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/arena/arena-routes.test.ts tests/plugin/matchmaking_pair_test.go,todo.md
- `e697a64a` — 2026-11-29 22:49:19 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9cc0fc99` — 2026-11-30 02:19:07 +0330 — feat(arena): start matched rooms with authorized durable rosters
  Files: docs/http-api.md,docs/plugin-guides/arena.md internal/plugin/legacy_arena_storage.go,internal/plugin/legacy_matched_arena_storage.go internal/plugin/legacy_matchmaking_authorization.go,internal/plugin/legacy_storage_adapter.go internal/plugin/legacy_table_admin.go,internal/plugin/registry_workers.go internal/plugin/user_session.go,plugins/arena/index.ts plugins/arena/plugin.yaml,plugins/arena/state-machine.ts plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/arena/arena-routes.test.ts tests/plugin/matchmaking_pair_test.go,todo.md
- `5e243a69` — 2026-11-29 22:36:31 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c1fe2cc1` — 2026-11-30 02:06:20 +0330 — feat(rooms): provision matched player memberships atomically
  Files: docs/http-api.md,docs/plugin-guides/matchmaking.md docs/plugin-guides/rooms.md,internal/plugin/invocation_context.go internal/plugin/legacy_matched_room_storage.go,internal/plugin/legacy_storage_adapter.go internal/plugin/legacy_table_admin.go,internal/plugin/registry_workers.go internal/plugin/user_session.go,plugins/rooms/index.ts plugins/rooms/plugin.yaml,plugins/rooms/routes.ts plugins/sdk-typescript/src/manifest-operations.generated.d.ts,tests/plugin/matchmaking_pair_test.go tests/rooms/matched-room.test.ts,todo.md
- `82296946` — 2026-11-29 22:31:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `e958b41e` — 2026-11-30 02:01:43 +0330 — fix(matchmaking): revalidate every matched player's session and grant at commit
  Files: docs/plugin-guides/matchmaking.md,internal/plugin/access_management.go internal/plugin/legacy_matchmaking_authorization.go,internal/plugin/legacy_matchmaking_pair.go internal/plugin/user_session.go,tests/plugin/matchmaking_pair_test.go todo.md
- `b79e1c71` — 2026-11-29 22:25:37 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `9b2fceef` — 2026-11-30 01:55:25 +0330 — feat(matchmaking): commit durable FIFO player pairing atomically
  Files: docs/http-api.md,docs/plugin-guides/matchmaking.md internal/plugin/legacy_admin_inventory.go,internal/plugin/legacy_matchmaking_pair.go internal/plugin/legacy_storage_adapter.go,internal/plugin/registry_workers.go plugins/matchmaking/index.ts,plugins/matchmaking/plugin.yaml plugins/matchmaking/routes.ts,plugins/sdk-typescript/src/manifest-operations.generated.d.ts tests/matchmaking/player-match.test.ts,tests/plugin/matchmaking_pair_test.go todo.md
- `1282f34b` — 2026-11-29 22:18:43 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `34deca04` — 2026-11-30 01:48:30 +0330 — feat(matchmaking): enforce ticket expiry and single active player ticket
  Files: docs/http-api.md,docs/plugin-guides/matchmaking.md internal/plugin/legacy_admin_inventory.go,internal/plugin/legacy_matchmaking_storage.go internal/plugin/legacy_storage_adapter.go,internal/plugin/registry_workers.go internal/plugin/storage_boundary_test.go,plugins/matchmaking/routes.ts plugins/sdk-typescript/src/manifest-operations.generated.d.ts,scripts/build-docs.py scripts/docs_navigation.py,tests/documentation/test_docs_navigation.py tests/matchmaking/player-routes.test.ts,tests/plugin/matchmaking_player_routes_test.go tests/plugin/storage_failure_coverage_test.go,todo.md
- `e6bdac1f` — 2026-11-29 22:12:11 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `dab98643` — 2026-11-30 01:42:00 +0330 — feat(matchmaking): expose authenticated player-owned ticket routes
  Files: docs/http-api.md,docs/plugin-guides/matchmaking.md internal/plugin/legacy_storage_adapter.go,internal/plugin/legacy_table_admin.go plugins/matchmaking/index.ts,plugins/matchmaking/plugin.yaml plugins/matchmaking/routes.ts,tests/matchmaking/player-routes.test.ts tests/plugin/matchmaking_player_routes_test.go,todo.md
- `2f996ccd` — 2026-11-29 22:08:10 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `31fba5ef` — 2026-11-30 01:37:55 +0330 — fix(matchmaking): fence durable ticket transitions against concurrent writers
  Files: docs/plugin-guides/matchmaking.md,internal/plugin/legacy_storage_adapter.go tests/plugin/matchmaking_ticket_fencing_test.go,todo.md
- `b3e904f4` — 2026-11-29 21:57:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `df321252` — 2026-11-30 01:27:45 +0330 — docs: consolidate outstanding work into todo.md
  Files: .agents/phase-00.md,AGENTS.md README.md,docs/index.md docs/unified-execution-architecture.md,implementation/00-local-foundation.md implementation/01-project-and-plugin-host.md,implementation/02-co-op-arena.md implementation/03-app-data-and-auth.md,implementation/04-go-functions-and-turns.md implementation/05-plugin-ui-and-workflows.md,implementation/06-clients-and-release.md implementation/dynamic-runtime.md,implementation/plugin-context-observations.md phases.md,roadmap_admin.md roadmap_backend.md,roadmap_client.md todo.md
- `985f151b` — 2026-11-29 21:50:54 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `49e3e678` — 2026-11-30 01:20:42 +0330 — Merge pull request #95 from arashrasoulzadeh/feat/database-server-credential-foundation
  Files: 
- `7673d5c8` — 2026-11-29 22:47:42 +0330 — feat(database): add host-only scoped server credential storage
  Files: docs/database-redesign.md,internal/database/provision.go internal/database/server_credential.go,tests/database/postgres_test.go tests/database/server_credential_postgres_test.go
