# Arena

Cooperative match runtime. [Authoritative manifest](../../plugins/arena/plugin.yaml).

## Developer

Start with roomId and distinct player IDs; send playerId, monotonically increasing sequence and optional payload. Read the snapshot and finish with winner IDs and a parseable completion timestamp. The host supplies durable state and rejects forged snapshots.

### Matched room startup

After authenticated matchmaking and room provisioning, call `POST /{project}/arena/{roomId}/start` with the project user bearer. No client player list is needed; any supplied list is ignored. The durable open matched-room roster supplies the Arena players. All members need current sessions and the room-scoped `arena.player.start` grant. The Rooms dependency must be enabled and the Arena `maxPlayers` limit (default 64) must permit the roster. A retry returns the existing active match with `created:false` without clearing input sequences; terminal matches cannot restart. An operator cannot initialize a matched room with a different roster.

Matched Arena connection and input operations also fence the current room snapshot, session and exact grant in the same SQLite transaction. Closing the room or changing its roster blocks further player inputs and connection admissions until the match is resolved. Existing standalone operator-created arenas retain their previous behavior.

## Administrator

Enable Arena and grant the declared capabilities at the intended room scope. Use its Live sessions extension where available; optional Rooms and Matchmaking dependencies are not automatic authorization. Check active state, player membership and audit on failures.

## Example payloads

arena.start: {"roomId":"r1","players":["a","b"]}; arena.input: {"roomId":"r1","playerId":"a","sequence":1,"payload":{}}; arena.snapshot: {"roomId":"r1"}; arena.result: {"roomId":"r1","winnerIds":["a"],"completedAt":"2026-01-01T12:00:00Z"}.

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

The host gateway supports authenticated player input, not a broadcast simulation protocol. Start an arena with the exact project-qualified user IDs (for example `alpha:alice` and `alpha:bob`). Grant each user `arena.connect` (`arena.snapshot` capability) and `arena.player.input` (`arena.input` capability) for that room. Obtain a ticket by POSTing `{"path":"/arena/r1/input"}` to `/alpha/ws`, then connect with the `brain.v1` and `ticket.<token>` subprotocols. Send `{"sequence":1,"payload":{}}`. The worker checks active membership and sequence on every input; the host derives the player from the verified session and persists the sequence. Reconnect requires a fresh ticket. Broadcasts and high-frequency simulation remain separate features. Matched-room startup is client-triggered; it does not run game-specific rules.

The match inventory includes stored state and player count. An operator with the room-scoped `arena.admin.manage` grant can explicitly interrupt an active match with a reason (up to 256 bytes). The host records the interruption time and commits the transition atomically with observations; no winners are awarded. Interrupted matches remain inspectable and reject new inputs and results. Existing installations require the new grant. This does not forcibly disconnect network sockets.
