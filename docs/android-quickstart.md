# Android and Kotlin quickstart

Connect a native Android or JVM Kotlin application to Brain using the coroutine-based client in `clients/android/`. Start the [local development stack](developers.md#quickstart) before testing against a live host.

## Prerequisites and build

Build and run the unit tests and JaCoCo coverage check from `clients/android`:

```sh
cd clients/android
gradle check
```

The SDK targets JVM 17 with OkHttp and Kotlin Coroutines. Android apps must declare the `INTERNET` permission and keep platform TLS validation enabled. Never embed operator sessions or secrets in a mobile app.

## First-launch guest recovery and native HTTP

Use `AndroidNativeHttpTransport` with `AndroidKeystoreGuestStorage` (API 23+) and `AndroidPlayerClient`:

```kotlin
val http = AndroidNativeHttpTransport(URI("https://brain.example"), "dev")
val credentials = AndroidKeystoreGuestStorage(context, http.credentialScope)
val player = AndroidPlayerClient(http, credentials)

val session = player.restoreOrCreate()
```

- `AndroidNativeHttpTransport` enforces HTTPS (loopback HTTP allowed only for local development), disables redirects, bounds response sizes to 64 KiB, and sets a 15-second call timeout.
- `AndroidKeystoreGuestStorage` encrypts the credential record using a non-exportable Android Keystore AES-GCM key bound to the origin/project scope and stores ciphertext atomically under `noBackupFilesDir`.
- **Expired access-token recovery:** Before every authenticated request, `AndroidPlayerClient` calls `AndroidGuestAuthClient.restoreOrCreate()`. When the saved access token is expired or within 30 seconds of expiry, the client automatically exchanges the 30-day recovery secret at `POST /{project}/auth/refresh`, validates that `userId` is unchanged, atomically stores the renewed access token, and attaches only the fresh access bearer to gameplay requests. Revoked or expired recovery credentials fail closed without creating a replacement player.

## App Link callback validation

Validate incoming Android App Link OAuth/OIDC callbacks before exchanging authorization codes:

```kotlin
val callback = parseAuthCallback(intent.dataString ?: "")
// callback.code and callback.state are guaranteed non-empty on HTTPS https://app.example.test/auth/callback
```

Non-HTTPS URIs, unexpected hosts/paths, and missing `code` or `state` query parameters are rejected immediately with `IllegalArgumentException`.

## Matchmaking, Arena, Tic-Tac-Toe, and background reconnect

```kotlin
// 1. Persist an unpredictable ticket ID before queueing.
val ticket = player.queue(ticketId, "casual")
val matched = player.match(ticketId) // or player.status(ticketId) after restart

// 2. Provision room, start Arena, and start Tic-Tac-Toe (server-idempotent).
val matchId = requireNotNull(matched.matchId)
player.provisionRoom(matchId)
player.startArena(matchId)
val initial = player.startGame(matchId)

// 3. Collect realtime snapshots in a lifecycle-bound coroutine scope.
val job = scope.launch {
    player.watchGame(matchId).collect { snapshot ->
        renderBoard(snapshot)
    }
}

// 4. Submit moves over HTTP; never send gameplay commands over the watch socket.
val next = player.moveGame(matchId, cell = 0, expectedRevision = initial.revision)
```

- **Background reconnect:** Cancel `job` when the activity or screen backgrounds, and re-collect `player.watchGame(matchId)` when foregrounded using the persisted `matchId`. Each connection acquires a fresh single-use ticket from `POST /{project}/ws` (automatically renewing an expired access token via `restoreOrCreate()`), connects using the `brain.v1` and `ticket.<ticket>` subprotocols, suppresses duplicate revisions, and fails closed on revision regressions or roster changes. Transient disconnects retry up to five consecutive times with exponential backoff; authorization and protocol errors stop immediately.
- **Ambiguous mutations:** Never automatically replay a failed `moveGame`. Call `player.gameSnapshot(matchId)` to reconcile the authoritative board and revision.

## Published database client

Use `AndroidDatabaseClient(projectId, databaseTransport)` for structured JSON record queries (`publicTable(name)` and `userTable(name)`). Pass exact decimal, `bigint`, and record-version values as strings and reuse the same idempotency key when retrying a write.

## Related guides

- [Android package README](../clients/android/README.md)
- [Flutter quickstart](flutter-quickstart.md)
- [Browser quickstart](browser-quickstart.md)
- [Zarvan protocol quickstart](zarvan-quickstart.md)
- [HTTP API reference](http-api.md)
