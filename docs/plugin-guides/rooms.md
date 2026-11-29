# Rooms

Room lifecycle and membership. [Authoritative manifest](../../plugins/rooms/plugin.yaml).

## Developer

Use id for room identity, member for joining/reconnecting, and result for a result write. Reading rooms.result without result retrieves existing state. Room-connected observations contain roomId and reconnected. The host supplies durable membership and result snapshots.

### Matched-player room provisioning

After receiving a durable matchmaking `matchId`, call `POST /{project}/rooms/player/provision` with the project user bearer and `{"id":"match-..."}`. The match ID is also the new room ID. The response is `{"roomId":"match-...","memberCount":2,"created":true}`; retries return the same room with `created:false`. The caller must be in the committed match, and all matched players must have live sessions and grants for their queue tickets and this room provisioning operation. The host ignores client-supplied member lists, checks the exact matchmaking version is enabled, and commits the entire membership in one SQLite transaction. Missing permissions, expiry, suspension, collisions and stale membership fail closed. `maxPlayers` is an installation limit (1–64, default 64). Matched rooms cannot be reset by operator create or admit extra players through the legacy join/reconnect operations; operators may still remove members or close the room.

## Administrator

Use Room details and Manage rooms in Live sessions; grant room-scoped operations separately. Matchmaking and Invitations may contribute tabs. Enable the exact optional Matchmaking dependency and grant the matched users `rooms.player.provision` for their room ID (or an explicitly approved wildcard policy); normal operator routes remain separate. Inspect dependency and observation impact before stopping Rooms.

## Example payloads

rooms.create: {"id":"r1"}; rooms.join / rooms.reconnect: {"id":"r1","member":"a"}; rooms.result: {"id":"r1","result":{"score":1}} or {"id":"r1"} for a read.

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

Rooms owns generic membership, not game rules. Matched-room provisioning is client-driven and does not initialize Arena, grant game permissions or implement a realtime socket endpoint. Cross-host lifecycle/configuration fencing and packaged end-to-end verification remain release gates.

Room inventory shows stored open/closed status and member count. Confirm `rooms.admin.remove-member` with an exact room ID and member, or `rooms.admin.close` with an exact room ID. Both require the new `rooms.admin.manage` grant and applicable access rules. Closing preserves the stored result and membership for inspection but blocks joins, reconnects, result writes and recreating the closed ID. Removal edits durable membership, not a realtime socket connection or a permanent ban; the existing join operation may admit the member again while open.

Room mutations compare and swap the exact persisted snapshot. A previously planned join, result write or create cannot overwrite a committed closure, including when another host process shares the database; a conflicting operation must be retried against current state.
