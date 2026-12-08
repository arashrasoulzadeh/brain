# Flutter quickstart

Start the [local development stack](developers.md#quickstart) if testing against a Brain installation. The transport callback is application-owned; this guide does not assume a generic RPC gateway.

Install the Flutter SDK and run:

```sh
cd clients/flutter
flutter pub get
flutter test ../../tests/flutter
```

`NativeTransport` wraps a request callback receiving operation, project ID and payload; `WebTransport` additionally supplies JSON and client headers. Both validate the project identifier and reject empty operations. Connect either to your trusted app transport, not a nonexistent generic Brain HTTP route.

```dart
final transport = NativeTransport(myTrustedRequest, 'dev');
final auth = FlutterAuthClient(transport.send);
final session = await auth.signIn('player', 'example-password');
final account = await auth.session(session['token'] as String);
```

Import the transport and auth client from the package's lib directory. `myTrustedRequest` is your application implementation; see [HTTP API](http-api.md) for mounted endpoints. `FlutterAuthClient` validates token/username response shapes. `SecureTokenStorage` is an interface; the included `MemoryTokenStorage` is volatile and not secure persistent storage. Supply an OS-backed implementation for production. Do not log tokens. Web-cookie and callback validators are utilities, not an integrated browser auth server.

The Dart tests and coverage gate are in the repository's [quality workflow](../.github/workflows/coverage.yml).

## Native first-launch guest recovery

```dart
final guest = FlutterGuestAuthClient(transport, protectedStorage);
final player = await guest.restoreOrCreate();
```

Import `guest_auth_client.dart` and use the existing native transport. Map `auth.guest`, `auth.resume` and `auth.refresh` to POST `/{project}/auth/guest`, `/auth/resume` and `/auth/refresh` respectively, passing JSON in the body over HTTPS (loopback HTTP for development). Return decoded JSON or throw on unsuccessful HTTP responses. The protected storage must atomically replace a single JSON record dedicated to the origin and immutable project ID; use a platform-backed implementation, not the memory fixture. The client shares concurrent launch calls, verifies identity on restart, renews near expiry and never silently replaces rejected credentials. Multiple instances must be serialized by the app. The 30-day recovery credential is not returned to gameplay callers. Web cookie integration and real device secure storage tests remain outstanding.

### Native secure storage bridge

Use `PlatformSecureTokenStorage(Uri.parse('https://brain.example'), 'dev')` from `platform_secure_token_storage.dart` as the protected storage. It uses a single origin/project-scoped record and refuses web use. A missing native handler or provider error is surfaced instead of creating another player.

For Android API 23+, include [AndroidKeystoreGuestStorage.kt](../clients/android/platform/android/AndroidKeystoreGuestStorage.kt), the Kotlin guest SDK storage interface, and [BrainSecureCredentialsChannel.kt](../clients/flutter/platform/android/BrainSecureCredentialsChannel.kt) in the app's Android source set. Call `registerBrainSecureCredentials(applicationContext, flutterEngine.dartExecutor.binaryMessenger)` once from `configureFlutterEngine`. For iOS, include [BrainSecureCredentialsChannel.swift](../clients/flutter/platform/ios/BrainSecureCredentialsChannel.swift) in Runner and call `registerBrainSecureCredentials(controller.binaryMessenger)` once using its Flutter view controller (or the engine messenger). The Keychain item is device-only and accessible when unlocked. Android writes only authenticated ciphertext in the app's no-backup directory. These app-side handlers are not automatically registered by this contract package; device integration and instrumentation tests remain required. Clearing local storage explicitly discards the recovery credential; it is not server-side revocation.

## Native HTTP guest and matchmaking

Use the native-only adapter on Android/iOS with the existing secure credentials channel registered by the app:

```dart
final origin = Uri.parse('https://brain.example');
final http = NativeHttpTransport(origin, 'dev');
final storage = PlatformSecureTokenStorage(origin, 'dev');
final player = NativePlayerClient(http, storage);
final session = await player.restoreOrCreate();
// Persist an unpredictable ticket ID before queueing.
final ticket = await player.queue(ticketId, 'casual');
// On application restart, construct the same client and recover by ticket ID.
final recovered = await player.status(ticketId);
```

Import native_http_transport.dart and platform_secure_token_storage.dart from brain_flutter_client. This adapter uses dart:io, not Flutter Web. The Android app requires INTERNET permission; keep the platform TLS defaults. Use one client per origin/project credential scope and await each operation before starting the next. Matchmaking automatically restores or renews the guest session before sending the player bearer. Poll match(ticketId) while queued; use cancel(ticketId) to cancel. Keep the ticket ID in application-owned durable storage, including across ambiguous queue responses. Use status(ticketId) to reconcile conflicts or interrupted mutations rather than replaying automatically. No refresh credential is attached to matchmaking. Expired/revoked recovery, missing secure storage handlers, malformed responses, HTTP errors and offline failures fail closed. Matched-room provisioning and socket reconnect are separate tasks. Native device and packaged server verification remain outstanding.

### Matched room and Arena recovery

After a matchmaking ticket is assigned, persist its match ID and call `await player.provisionRoom(matchId)` and `await player.startArena(matchId)`. The host alone supplies the roster. After application restart, call `await player.arenaSnapshot(matchId)` to recover active/interrupted/finished state, your own last acknowledged sequence and any public terminal result. Provisioning and active startup can be retried with the identical match ID; do not restart a terminal arena or treat authorization errors as missing state. These calls use the same protected guest recovery flow and fixed-origin transport. WebSocket and game-state recovery are still separate tasks.

### Native Tic-Tac-Toe commands

Use `await player.startGame(matchId)` after Arena startup, `await player.moveGame(matchId, cell, expectedRevision)` to submit a move, and `await player.gameSnapshot(matchId)` after process restart or an ambiguous command result. The host owns the board, revision, turn, terminal result and history. Treat fromRevision as the earliest recorded command revision; do not reconstruct missing legacy moves. Persist the match ID and obtain the latest snapshot before the next move. HTTP errors are surfaced without automatically replaying a mutation. Realtime watch reconnection remains separate.

### Native realtime game recovery

Listen to `player.watchGame(matchId)` and cancel the subscription on screen disposal or app suspension. The read-only stream acquires a fresh one-use ticket for each connection, uses the `brain.v1` subprotocol, suppresses duplicate revisions and rejects regressions, changed same-revision snapshots and changed version/roster. Transient disconnects have five consecutive reconnect attempts; authorization and protocol errors terminate the stream. Submit moves through `moveGame`, never through the watch socket. Recreate the stream with the saved match ID after restart. Real device and packaged backend verification remain required.

See also the [Android and Kotlin quickstart](android-quickstart.md), [Browser quickstart](browser-quickstart.md), and [Zarvan protocol quickstart](zarvan-quickstart.md).
