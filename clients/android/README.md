# Android and Kotlin client

The [Kotlin client](src/main/kotlin/com/brain/client/BrainClient.kt) is a coroutine-based transport contract. Implement `AndroidTransport.send(operation, projectId, payload)` in your trusted application integration, then construct `BrainClient("dev", transport)`. `signIn(username, password)` invokes `auth.signin` and requires a typed `SignInResponse(token, username)`. The client validates project identifiers; it does not authenticate project membership by itself.

The current production host exposes published functions and operator HTTP routes, not a generic user RPC endpoint. See the [HTTP reference](../../docs/http-api.md). Do not put an operator session in an Android app.

App Links must resolve to `https://app.example.test/auth/callback` and include both `code` and `state`; insecure or incomplete callbacks are rejected. Refresh credentials must be implemented behind Android Keystore-backed storage before production release. The package is a Kotlin/JVM client and test fixture, not a shipped Android application or an integrated OAuth provider.

Build and test using Gradle from `clients/android`; see [coverage CI](../../.github/workflows/coverage.yml) for the pinned JDK/Gradle invocation and JaCoCo gate.

The separate `AndroidDatabaseClient(projectId, AndroidDatabaseTransport)` accepts structured JSON maps, without changing the existing string-only auth transport. Use `publicTable(name)` for get/list and `userTable(name)` for authenticated get/list/insert/update/delete. Use strings for exact decimals, bigint and record versions; retain the same idempotency key for retries. The injected transport must use the explicitly published route's credential and never attach an operator session to a mobile app. The publication gates remain disabled until backend integration verification succeeds.

## First-launch guest recovery

Use `AndroidGuestAuthClient("dev", transport, protectedStorage).restoreOrCreate()` with the existing coroutine transport. Map `auth.guest`, `auth.resume` and `auth.refresh` to POST `/{project}/auth/guest`, `/auth/resume` and `/auth/refresh`, respectively. Send JSON over HTTPS (loopback HTTP for development), decode the response to a map with integer millisecond expiry values, and throw on unsuccessful HTTP responses. Supply a `GuestCredentialStorage` adapter that atomically persists the complete map for one API origin and immutable project ID. Never log the map or put it in unencrypted preferences. The client verifies the same guest identity on restart, renews near expiry, rejects overlapping calls and returns only access credentials to gameplay callers. Cross-instance serialization is the application's responsibility. A real Keystore-backed adapter and device verification remain outstanding.
