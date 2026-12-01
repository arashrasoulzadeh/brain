# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `a37024d9` — 2026-12-01 15:42:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `d0f9ad0e` — 2026-12-01 19:12:33 +0330 — test(clients): exercise committed move history in watch deduplication
  Files: tests/android/GameWatchTest.kt,tests/flutter/game_watch_test.dart
- `6d5cb177` — 2026-12-01 15:08:36 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `3e97355e` — 2026-12-01 18:36:48 +0330 — fix(ci): correct Kotlin query test typing and hosted emulator access
  Files: .github/workflows/android-keystore.yml,tests/android/DatabaseClientTest.kt tests/native/android-keystore/README.md
- `9eb0a4fb` — 2026-12-01 15:05:36 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `99355cbb` — 2026-12-01 18:35:22 +0330 — Merge outstanding Android Keystore and native database acceptance branches
  Files: 
- `1692ca89` — 2026-12-01 18:30:59 +0330 — fix(android): reject published database responses for other tables
  Files: clients/android/src/main/kotlin/com/brain/client/DatabaseClient.kt
- `d87ddd65` — 2026-12-01 18:30:56 +0330 — test(clients): cover query option serialization and reject mismatched table responses
  Files: tests/android/DatabaseClientTest.kt,tests/flutter/database_client_test.dart tests/flutter/native_http_boundary_test.dart
- `d8831382` — 2026-12-01 18:28:32 +0330 — fix(ci): install supported Android SDK packages only
  Files: .github/workflows/android-keystore.yml
- `d9b20aa3` — 2026-12-01 14:58:17 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `1651c51a` — 2026-12-01 17:51:29 +0330 — test(ios): run production Keychain bridge on simulator
  Files: .github/workflows/ios-keychain.yml,tests/native/ios-keychain/AppDelegate.swift tests/native/ios-keychain/README.md,tests/native/ios-keychain/keychain_test.dart tests/native/ios-keychain/run.sh,tests/native/ios-keychain/verify-integration.py
- `fdc1b5a2` — 2026-12-01 17:50:27 +0330 — fix(ci): provision Android command-line SDK before instrumentation
  Files: .github/workflows/android-keystore.yml
- `f880ddd5` — 2026-12-01 17:42:36 +0330 — ci(android): require emulator Keystore instrumentation acceptance
  Files: .github/workflows/android-keystore.yml,tests/native/android-keystore/README.md tests/native/android-keystore/verify-instrumentation.py
- `130dfa45` — 2026-12-01 17:38:23 +0330 — test(android): add real Keystore instrumentation acceptance harness
  Files: tests/native/android-keystore/.gitignore,tests/native/android-keystore/README.md tests/native/android-keystore/build.gradle.kts,tests/native/android-keystore/gradle.properties tests/native/android-keystore/settings.gradle.kts,tests/native/android-keystore/src/androidTest/java/com/brain/client/keystoretest/KeystoreAcceptanceTest.kt tests/native/android-keystore/src/main/AndroidManifest.xml
- `b735deee` — 2026-12-01 14:07:18 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `1594de53` — 2026-12-01 17:37:04 +0330 — Merge verified packaged expiry and terminal draw acceptance
  Files: 
- `7ce1b3bf` — 2026-12-01 17:20:51 +0330 — fix(tests): verify draw watch requires its declared connect grant
  Files: scripts/test-runtime-api.mjs
- `04e2e602` — 2026-12-01 13:50:32 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `c41f0a89` — 2026-12-01 17:20:17 +0330 — Merge verified native worker and full host restart acceptance
  Files: 
- `2a243a61` — 2026-12-01 17:08:38 +0330 — test(runtime): verify ticket expiry and atomic terminal draw
  Files: scripts/test-runtime-api.mjs
- `56369ddf` — 2026-12-01 17:05:31 +0330 — test(clients): verify native state across full host restart
  Files: .github/workflows/test.yml,tests/android/PackagedPlayerAcceptanceTest.kt tests/flutter/packaged_player_acceptance_test.dart,tests/native/README.md
- `dc53d428` — 2026-12-01 13:32:56 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `5e7476d0` — 2026-12-01 17:02:33 +0330 — test(clients): verify native sessions and game recovery across worker interruptions
  Files: tests/android/PackagedPlayerAcceptanceTest.kt,tests/flutter/packaged_player_acceptance_test.dart tests/native/README.md,tests/native/packaged-fixture.mjs
- `86342e0d` — 2026-12-01 17:01:44 +0330 — Merge verified native live matchmaking acceptance
  Files: 
- `de2287b1` — 2026-12-01 17:01:28 +0330 — Merge verified active native watch revocation
  Files: 
- `eddbfacf` — 2026-12-01 16:55:35 +0330 — test(clients): exercise cancellation and competing live matchmaking
  Files: tests/android/PackagedPlayerAcceptanceTest.kt,tests/flutter/packaged_player_acceptance_test.dart tests/native/README.md,tests/native/packaged-fixture.mjs
- `4327e3c1` — 2026-12-01 16:47:42 +0330 — test(clients): verify live watch updates and active permission revocation
  Files: tests/android/PackagedPlayerAcceptanceTest.kt,tests/flutter/packaged_player_acceptance_test.dart tests/native/README.md
