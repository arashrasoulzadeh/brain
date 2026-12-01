# Android and Kotlin client

The [Kotlin client](src/main/kotlin/com/brain/client/BrainClient.kt) is a coroutine-based transport contract. Implement `AndroidTransport.send(operation, projectId, payload)` in your trusted application integration, then construct `BrainClient("dev", transport)`. `signIn(username, password)` invokes `auth.signin` and requires a typed `SignInResponse(token, username)`. The client validates project identifiers; it does not authenticate project membership by itself.

The current production host exposes published functions and operator HTTP routes, not a generic user RPC endpoint. See the [HTTP reference](../../docs/http-api.md). Do not put an operator session in an Android app.

App Links must resolve to `https://app.example.test/auth/callback` and include both `code` and `state`; insecure or incomplete callbacks are rejected. Refresh credentials must use Android Keystore-backed storage before production release. The package is a Kotlin/JVM client and test fixture, not a shipped Android application or an integrated OAuth provider.

Build and test using Gradle from `clients/android`; see [coverage CI](../../.github/workflows/coverage.yml) for the pinned JDK/Gradle invocation and JaCoCo gate.

The separate `AndroidDatabaseClient(projectId, AndroidDatabaseTransport)` accepts structured JSON maps, without changing the existing string-only auth transport. Use `publicTable(name)` for get/list and `userTable(name)` for authenticated get/list/insert/update/delete. Use strings for exact decimals, bigint and record versions; retain the same idempotency key for retries. The injected transport must use the explicitly published route's credential and never attach an operator session to a mobile app. The publication gates remain disabled until backend integration verification succeeds.

## First-launch guest recovery

Use `AndroidGuestAuthClient("dev", transport, protectedStorage).restoreOrCreate()` with the existing coroutine transport. Map `auth.guest`, `auth.resume` and `auth.refresh` to POST `/{project}/auth/guest`, `/auth/resume` and `/auth/refresh`, respectively. Send JSON over HTTPS (loopback HTTP for development), decode the response to a map with integer millisecond expiry values, and throw on unsuccessful HTTP responses. Supply a `GuestCredentialStorage` adapter that atomically persists the complete map for one API origin and immutable project ID. Never log the map or put it in unencrypted preferences. The client verifies the same guest identity on restart, renews near expiry, rejects overlapping calls and returns only access credentials to gameplay callers. Cross-instance serialization is the application's responsibility. An Android API 23+ adapter is available in [platform/android](platform/android/AndroidKeystoreGuestStorage.kt). Add the file to the consuming Android app source set (the SDK itself remains JVM-only) and construct `AndroidKeystoreGuestStorage(context, "https://brain.example/dev/auth")`. It uses AES-GCM with a non-exportable Android Keystore key, scope-bound authenticated encryption, and an atomic ciphertext file under noBackupFilesDir. Run storage calls off the UI thread in the app. No plaintext fallback is provided. The [Android API 35 emulator instrumentation suite](../../tests/native/android-keystore/README.md) has passed all four cases on CI (revision `3e97355`). Physical-device hardware protection and OS process-death verification remain outstanding.

## Native HTTP and player matchmaking

For a native Android app (API 23+), use the fixed-origin HTTP adapter instead of supplying a request callback:

```kotlin
val http = AndroidNativeHttpTransport(URI("https://brain.example"), "dev")
val credentials = AndroidKeystoreGuestStorage(context, http.credentialScope)
val player = AndroidPlayerClient(http, credentials)
val session = player.restoreOrCreate()
// Persist an unpredictable UUID as ticketId before the queue request.
val ticket = player.queue(ticketId, "casual")
// After process restart, reconstruct player with the same scope and ticket ID:
val recovered = player.status(ticketId)
```

The app needs the Android INTERNET permission and OkHttp/coroutines runtime dependencies. Android supplies org.json; a standalone JVM consumer must supply org.json itself. The adapter runs network and storage work on the IO dispatcher, uses normal TLS validation, allows cleartext only on loopback, rejects redirects, bounds response size and request time, and sends only the recovered access token in the matchmaking Authorization header. Guest credentials are sent only to the declared auth routes. Keep one player client per scope; do not share its credential record with another process or independent refresh client. Call match(ticketId) while queued and cancel(ticketId) to cancel. A conflict or interrupted mutation has an unknown outcome: call status with the same persisted ticket ID before deciding whether to queue again. Do not retry with a new ID automatically. Revoked or expired recovery credentials require explicit application recovery; never silently create a replacement. Room provisioning and socket reconnect are separate operations. Native device and packaged backend acceptance remain outstanding.

### Matched room and Arena recovery

After matchmaking returns an assigned ticket with a match ID, call `player.provisionRoom(matchId)` and `player.startArena(matchId)`. Both are server-idempotent for an open, active match; no player list is supplied by the app. Persist the match ID before provisioning. On restart call `player.arenaSnapshot(matchId)` to read the existing state, roster, own lastSequence and public terminal result. Do not start a terminal arena again. If a provisioning or start response is lost, retry the same ID; a conflict or denial must be surfaced, not bypassed. All calls renew or resume the same guest and use only its access bearer. Socket ticket acquisition and game-state reconnect are separate operations.

### Native Tic-Tac-Toe commands

After provisioning and starting the Arena, call `player.startGame(matchId)`. Use `player.moveGame(matchId, cell, expectedRevision)` for a single move and `player.gameSnapshot(matchId)` to read the current board after process restart or a conflict. Persist only the match identifier and use the recovered revision for the next command. The response includes the public board, players, turn, result and bounded committed command history; a nonzero fromRevision indicates a legacy history baseline. Never automatically replay a failed move, assume a lost response means failure, or send a client-controlled roster. A denied or stale command is reconciled by an authorized snapshot. Realtime watch reconnection is separate.

### Realtime game recovery

Collect `player.watchGame(matchId)` as a coroutine Flow and cancel collection when the app leaves the game. Each connection obtains a fresh project-user ticket from POST `/{project}/ws`, upgrades using the `brain.v1` and `ticket.<ticket>` subprotocols, and receives only authorized snapshots. Duplicate revisions are suppressed; regressed or changed same-revision snapshots and plugin/roster changes fail closed. Retry transient disconnects with up to five consecutive reconnect attempts; permission/protocol errors are terminal. No gameplay commands are sent over the watch socket. Use `moveGame` separately and recover uncertain moves with `gameSnapshot`. Recreate the stream using the persisted match ID after process restart. Real device and packaged backend verification remain required.
