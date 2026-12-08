# Zarvan protocol quickstart

Zarvan defines transport-neutral, versioned JSON protocol fixtures under `protocol/fixtures/` so Dart/Flutter, Kotlin/Android, browser TypeScript, and Go host integrations share identical wire semantics independent of HTTP or WebSocket framing.

## Protocol fixtures (`protocol: 1`)

| Fixture | Purpose | Required fields |
| --- | --- | --- |
| `login.json` | Project-scoped authentication envelope | `protocol`, `fixture`, `projectId`, `username`, `password` |
| `room-admission.json` | Authorized room entry with one-use connection ticket | `protocol`, `fixture`, `projectId`, `roomId`, `playerId`, `connectionTicket` |
| `assignment.json` | Matchmaking assignment binding match, room, and roster | `protocol`, `fixture`, `projectId`, `matchId`, `roomId`, `players` (non-empty list of strings) |
| `player-input.json` | Client turn/action submission fenced by expected revision | `protocol`, `fixture`, `projectId`, `roomId`, `playerId`, `revision` (>= 0), `input.type` |
| `authorized-snapshot.json` | Viewer-projected state snapshot at a monotonic revision | `protocol`, `fixture`, `projectId`, `roomId`, `viewerId`, `revision` (>= 0), `state` |
| `reconnect.json` | Session resume with deterministic event replay cursor | `protocol`, `fixture`, `projectId`, `roomId`, `sessionId`, `lastEventSequence` (>= 0), `replayFrom` (`lastEventSequence + 1`) |

See [protocol/README.md](../protocol/README.md) for the canonical wire rules.

## Dart consumer usage

Use `validateProtocolFixture` or `isSupportedProtocolFixture` from `clients/flutter/lib/protocol_fixtures.dart`:

```dart
import 'package:brain_flutter_client/protocol_fixtures.dart';

final result = validateProtocolFixture(decodedJson, 'reconnect');
if (!result.valid) {
  // Preserve the error category (e.g., invalid_replay_sequence) and do not retry malformed payloads.
  throw StateError('Protocol error: ${result.errorCategory}');
}
```

Run the Dart fixture test suite from `clients/flutter`:

```sh
cd clients/flutter
flutter pub get
flutter test ../../tests/flutter/protocol_fixture_consumer_test.dart
```

## Compatibility and error behavior

- **Forward compatibility:** Clients ignore unknown extension fields so additive protocol fields do not break older consumers.
- **Strict identity grammar:** `projectId` must match `^[a-zA-Z0-9][a-zA-Z0-9_-]*$` over the entire string without trimming or normalization. Clients reject invalid IDs before transport; the Brain host still enforces authoritative project isolation.
- **Preserved error categories (non-retryable):**
  - `unsupported_protocol`: `protocol` is not `1`.
  - `fixture_mismatch`: `fixture` does not match the expected operation name.
  - `invalid_project_id`: `projectId` is absent or violates the identifier grammar.
  - `missing_field`: one or more required room, player, session, credential, or roster fields are missing or empty.
  - `invalid_revision`: `revision` is missing, non-integer, or negative.
  - `invalid_input`: `player-input` lacks a valid `input` map with a non-empty `type`.
  - `invalid_replay_sequence`: `reconnect` lacks valid non-negative integer cursors or `replayFrom != lastEventSequence + 1`.
  - `unsupported_fixture`: unknown fixture name.
- **No blind retries:** Clients must never retry malformed protocol envelopes (`retryable == false`). On reconnect, replay events starting strictly at `lastEventSequence + 1`.

## Related guides

- [Flutter quickstart](flutter-quickstart.md)
- [Android and Kotlin quickstart](android-quickstart.md)
- [Browser quickstart](browser-quickstart.md)
- [Playable Arena](playable-arena.md)
