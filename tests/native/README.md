# Native packaged acceptance

These opt-in tests exercise the production Kotlin and Flutter SDKs against a real, disposable packaged Brain server. They require a fresh SQLite database, a loopback HTTP endpoint and the existing packaged runtime test operator fixture. Never point them at a shared or production server.

With the isolated packaged server already listening on a loopback port, from the repository root:

```sh
export BRAIN_NATIVE_TEST_ORIGIN=http://127.0.0.1:18083
(cd clients/android && gradle test --tests 'com.brain.client.PackagedPlayerAcceptanceTest' --rerun-tasks)
(cd clients/flutter && flutter pub get && flutter test ../../tests/flutter/packaged_player_acceptance_test.dart)
```

Use a fresh backend for a repeated run. Each SDK creates its own dedicated test project. The Node fixture performs explicit operator-only setup and revocation; the SDK itself receives only player credentials. Tests check first launch, disk-backed client re-creation, forced refresh, scoped ticket ownership, matching, provisioning, Arena startup, real read-only socket snapshots, stale command rejection, watch permission revocation and terminal game recovery. The tests skip without the explicit environment variable.

The disk storage adapters are intentionally test-only. They exercise serialization and restoration across new client and storage instances, not OS process termination, Android Keystore or iOS Keychain security. Those require real device or emulator acceptance. The ordinary packaged runtime smoke suite independently verifies the HTTP and socket-ticket contracts.

The existing macOS development CI job also runs both opt-in SDK acceptance cases against its disposable loopback native server, with separate SDK projects and a non-skip report check. This validates the production SDK transport against the native host and real sandboxed plugins, including WebSocket upgrades. It is not a packaged-container or real-device acceptance run; the packaged runtime and platform secure storage gates remain separate.

The live acceptance holds a read-only watch connection across a committed move and rule revocation. It requires the updated snapshot on the existing stream, terminal authorization denial, rejection of a subsequent ticket request, and continued watch access for the other authorized player through terminal game recovery. Each stream wait is bounded to 20 seconds.

The two live SDK tests also exercise single-use ticket IDs, the single-active-ticket quota across scopes, cancellation and status recovery from a new SDK instance, concurrent assignment requests from separate authenticated players, and convergence on the same durable match ID. Conflict responses must be HTTP 409; a losing request is reconciled through read-only status, not a replayed queue mutation.

Worker interruption acceptance uses the existing confirmed operator stop, recover and worker-start operations for Auth, Matchmaking and Games in each dedicated test project. While stopped, authenticated calls must fail closed; on recovery, both SDKs must retain the original credentials, assigned and cancelled tickets, committed game revision, history and revoked watch permissions. The rejected move during downtime must not appear in the recovered snapshot. This is plugin-worker recovery, not a full host restart, deployment rollback or device process termination test.

Full native-host restart acceptance in macOS CI adds a second phase. The first SDK run uses `BRAIN_NATIVE_TEST_PHASE=play` and an explicitly supplied private temporary `BRAIN_NATIVE_TEST_CHECKPOINT_DIR`, retaining separate SDK credential files and a public terminal-state checkpoint. The workflow stops and waits for the old host, starts a new process on the same loopback address and SQLite database, and invokes the same selected SDK tests with `BRAIN_NATIVE_TEST_PHASE=recover`. Recovery does not invoke setup or issue new tickets or guests. It verifies both original identities, assigned and cancelled ticket state, exact public game projection/history, Arena result identity and completion timestamp, authorized terminal watch, persisted watch denial, rejection of a terminal move and unchanged credentials. Both phase reports must be non-skipped. Test-only credential files remain in the private runner directory and are removed by the workflow cleanup trap; never upload them as CI artifacts. This tests a native host restart, not an abrupt power loss, container replacement, deployment rollback or platform Keystore/Keychain.
