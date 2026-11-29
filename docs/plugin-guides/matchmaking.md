# Matchmaking

Queue and ticket assignment. [Authoritative manifest](../../plugins/matchmaking/plugin.yaml).

## Developer

Use id as the actual ticket resource. Queue creates a new ticket, assign and cancel transition a queued ticket to a terminal state, and status reads the host-owned snapshot. Ticket IDs are single-use: duplicate queue requests and changes to terminal tickets conflict. Use a new ID to queue again. A competing write that commits first wins; a stale plan cannot overwrite it, even across host processes. After a conflict, read status instead of blindly retrying the mutation. Never treat ticket metadata supplied by the caller as durable state.

### Player API

Use a verified project-user bearer token, not an operator credential. All paths are POST:

- `/{project}/matchmaking/player/queue`: `{"id":"ticket-1","scope":"casual"}`.
- `/{project}/matchmaking/player/status`: `{"id":"ticket-1"}`.
- `/{project}/matchmaking/player/cancel`: `{"id":"ticket-1"}`.
- `/{project}/matchmaking/player/match`: `{"id":"ticket-1"}`. Poll this operation while queued to attempt durable FIFO pairing; status remains read-only.

Use an unpredictable unique ticket ID (for example a UUID) and retain it across retries. The response is the ticket's ID, scope, status and expiry (`expiresAt`, Unix milliseconds). A queued ticket becomes effectively `expired` at its deadline; status and operator inventory report that value without rewriting the stored snapshot. Expired tickets cannot be assigned or cancelled, even if a worker planned the mutation before expiry. Ownership is derived from the session by the host; other players' tickets and legacy operator-created tickets cannot be read or changed through these routes. The host ignores client-supplied ticket snapshots and rejects mismatched player IDs. A duplicate request conflicts; use status to recover the result. Only one unexpired queued ticket per player per project is permitted, regardless of scope or plugin version. A fresh ID can be queued after cancellation, assignment or expiry. Duplicate active-ticket checks and insertion share a single SQLite write statement, including across hosts. Player ticket lifetime uses the trusted installation `ticketTtlSeconds` setting (1–3600 seconds, default 60); older player tickets without `expiresAt` use their original creation time plus 60 seconds. Operator-created unowned tickets keep their original behavior. The match operation pairs the oldest eligible tickets of the same project, scope and plugin version, using `matchSize` (default 2; 2–64). Only a member of the oldest complete group can trigger that group. The response includes a shared opaque `matchId` when assigned; both tickets and the match record commit together, with stale snapshots rejected. Use the match ID with the separate authorized Rooms provisioning endpoint to create its room; it is not a connection credential. Retry a conflict by polling status or match; the same assigned ticket returns the original match ID. Room provisioning is a separate idempotent client step; game startup, retention and broader queue quotas remain separate work. Pairing is client-driven; there is no background scheduler. At assignment commit the polling caller must still hold the exact session and match grant. Every candidate must have a current project session, an unsuspended valid account (or guest identity), and a current queue grant for that ticket. An explicit deny overrides an allow. These checks use the same SQLite transaction as the assignment; a revoked or expired peer blocks that FIFO group until its ticket expires or is cancelled. The Rooms provisioning operation rechecks these members and their room grants again.

## Administrator

Install and enable with the declared grants. Rooms is optional. The Matchmaking tab in Live sessions supports inventory, status, queue, assignment and cancellation. Restrict mutation capabilities to operators who need them. For authenticated players, enable Access Management, grant host auth.identity and separately grant the four matchmaking.player capabilities and operations to the intended user principals and ticket resource scopes. Never grant matchmaking.assign or legacy operator operations to players.

## Example payloads

matchmaking.queue / matchmaking.status / matchmaking.assign / matchmaking.cancel: {"id":"ticket-1"} (create before changing status).

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

The SQLite compatibility store supports transactional FIFO pairing, not a distributed matchmaking scheduler. The client must call the Rooms provisioning endpoint after assignment. Player matching requires a valid grant for the caller ticket. It does not grant room or Arena permissions.

The authorized ticket inventory shows effective ticket status, including expired player tickets. The list does not claim to report live queue depth or automatic room allocation.
