# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `140228d3` — 2026-12-01 13:17:08 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `ecadf4d6` — 2026-12-01 16:46:33 +0330 — Merge verified live native SDK acceptance
  Files: 
- `e90f38bb` — 2026-12-01 16:18:45 +0330 — ci(clients): execute native SDK acceptance against isolated macOS host
  Files: .github/workflows/test.yml,tests/native/README.md tests/native/verify-acceptance.py
- `6ca6ee3f` — 2026-12-01 12:47:55 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b22fde81` — 2026-12-01 16:12:56 +0330 — test(clients): validate move acknowledgements and active watch lifecycle
  Files: tests/android/GameWatchTest.kt,tests/flutter/game_watch_test.dart
- `894d5038` — 2026-12-01 12:28:54 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `28fc21bb` — 2026-12-01 15:58:41 +0330 — Merge native watch retry and cancellation regression coverage
  Files: 
- `4fbd6c2f` — 2026-12-01 15:58:36 +0330 — fix(tests): omit Dart protocol selector for unnegotiated upgrade
  Files: tests/flutter/game_watch_test.dart
- `35b70f55` — 2026-12-01 15:30:06 +0330 — test(clients): exercise native watch retry budgets and cancellation
  Files: tests/android/GameWatchTest.kt,tests/flutter/game_watch_test.dart
- `f81948bd` — 2026-12-01 11:59:09 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `2a9f4d34` — 2026-12-01 15:28:56 +0330 — Merge native HTTP boundary regression coverage
  Files: 
- `b88286fd` — 2026-12-01 15:28:50 +0330 — fix(tests): type Flutter guest request fixture explicitly
  Files: tests/flutter/native_http_boundary_test.dart
- `959fd4f9` — 2026-12-01 13:56:17 +0330 — test(clients): exercise native HTTP request and response boundaries
  Files: tests/android/NativeHttpBoundaryTest.kt,tests/flutter/native_http_boundary_test.dart
- `9f0a2799` — 2026-12-01 10:25:38 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `faf3b444` — 2026-12-01 13:55:24 +0330 — Merge shared native guest session recovery contract coverage
  Files: 
- `68fb59c8` — 2026-12-01 13:53:51 +0330 — test(clients): share guest credential and session recovery contracts
  Files: tests/android/GuestAuthContractTest.kt,tests/flutter/guest_auth_contract_test.dart tests/native/guest-credentials.json
