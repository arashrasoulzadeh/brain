# Games

Game-specific rules. [Authoritative manifest](../../plugins/games/plugin.yaml).

## Developer

Import the Tic-Tac-Toe initialization, move validation, winner/draw, recovery and replay helpers from Games. Reuse the shared PvP primitives instead of copying turn machinery. Game-specific logic does not belong in Rooms.

### Authenticated matched-room Tic-Tac-Toe

After provisioning and starting an Arena for two matched users, use a project-user bearer token and these POST routes:

- `/{project}/games/tic-tac-toe/{roomId}/start`: empty JSON object; initializes the board or returns the existing game.
- `/{project}/games/tic-tac-toe/{roomId}/move`: `{"cell":0,"expectedRevision":0}`.
- `/{project}/games/tic-tac-toe/{roomId}/snapshot`: empty JSON object; recovers the board, turn, revision, terminal outcome and committed command history.

- `/{project}/games/tic-tac-toe/{roomId}/connect`: empty JSON object; returns only `{"admitted":true}` after a fenced authorization and existing-game check.

After start, request a single-use ticket from `POST /{project}/ws` with the project-relative `/games/tic-tac-toe/{roomId}/move` or `/snapshot` path. Connect using the existing `brain.v1` and `ticket.<ticket>` subprotocols. Send a move body or `{}` for a snapshot; do not send room or project identity in socket frames. Each message uses the same durable HTTP handler and rechecks authorization. A new ticket and snapshot recover the latest state after disconnect.

For automatic updates, request a separate ticket for `/games/tic-tac-toe/{roomId}/watch`. The read-only socket sends an initial snapshot and subsequent newer revisions without client application messages; sending data closes it. Accepted moves wake local watchers after commit, and every watcher fetches its own authorized snapshot. Revisions may coalesce under load; the durable command history supports recovery. Authorization and missed updates are rechecked every five seconds. Reconnect with a fresh ticket to receive the latest snapshot.

The start, move and snapshot responses include the host-owned `history: {fromRevision, moves}` envelope. Each move contains `revision` (the revision before the command), `playerId` and `cell`. New games have `fromRevision: 0` and at most nine commands in the same durable record as the board. A nonzero baseline indicates an older game whose earlier command order was not recorded; use its current board as the authoritative snapshot rather than fabricating a full replay. Clients never supply history. Duplicate, rejected or rolled-back moves do not append a command.

The first matched member plays X, the second O. The server derives the roster and caller, validates turns and vacant cells, and computes winners/draws using the existing TypeScript rules. Each committed move increments the revision. Retry stale requests by fetching the snapshot; restarting does not erase the board. The durable record is bound to the exact Games plugin version. Room closure, membership changes and permission revocation fence commits. Moves require active Arena state. The final move atomically persists the terminal board and marks Arena finished with the server-assigned completion timestamp. A draw has an empty winner list and explicit `draw:true`; a win names the admitted winner. The game owns the Arena result after startup, so operator result submissions and generic Arena inputs cannot bypass the rules.

## Administrator

Install and grant games.modes to list available modes. The discovery call is read-only and has no game session side effect. Enable the exact optional Rooms and Arena dependencies for gameplay. Grant each participant the `games.play` capability with separate room-scoped access rules for `games.player.start`, `games.player.move`, `games.player.snapshot`, `games.player.connect` and `games.player.watch`. Do not grant operator credentials to clients. Retain the pinned Games version until active matches are resolved.

## Example payloads

games.modes: {} returns projectId and modes including tic-tac-toe. For rules and replay see [playable arena](../playable-arena.md).

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

Mode discovery remains metadata-only. The authenticated matched-game routes use the SQLite compatibility store. Moves and requested snapshots support the existing WebSocket request/response transport; the separate read-only watch socket pushes authorized newer snapshots using bounded local notifications and periodic recovery. The terminal board and Arena result share one transaction. The terminal move emits the manifest-declared `games.finished` observation (`roomId`, `revision`, `winnerCount`, `draw`); authorized installed observers are queued in the same transaction as the final board and Arena result. Duplicate or rejected moves and read-only snapshots do not emit it. Subscriber execution, retained receipts and retries use the existing observation queue; Analytics subscribes to this event when its new capability and Access Management rule are granted. Packaged two-player verification, automatic client reconnection, other consumers and distributed realtime performance remain outstanding. The bounded command history is available through the existing authenticated snapshot operation; legacy games cannot recover moves that were never recorded. Previously stored terminal games from before this change are not automatically reconciled. No game-specific UI or real two-client packaged verification is included.

The Game modes workspace also exposes read-only `games.mode.describe` with `{"mode":"tic-tac-toe"}` for the built-in rules, board dimensions, player count and move contract. It uses the existing games.modes capability; it is not a persisted game-instance manager.
