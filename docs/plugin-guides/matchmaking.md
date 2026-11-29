# Matchmaking

Queue and ticket assignment. [Authoritative manifest](../../plugins/matchmaking/plugin.yaml).

## Developer

Use id as the actual ticket resource. Queue creates a new ticket, assign and cancel transition a queued ticket to a terminal state, and status reads the host-owned snapshot. Ticket IDs are single-use: duplicate queue requests and changes to terminal tickets conflict. Use a new ID to queue again. A competing write that commits first wins; a stale plan cannot overwrite it, even across host processes. After a conflict, read status instead of blindly retrying the mutation. Never treat ticket metadata supplied by the caller as durable state.

## Administrator

Install and enable with the declared grants. Rooms is optional. The Matchmaking tab in Live sessions supports inventory, status, queue, assignment and cancellation. Restrict mutation capabilities to operators who need them.

## Example payloads

matchmaking.queue / matchmaking.status / matchmaking.assign / matchmaking.cancel: {"id":"ticket-1"} (create before changing status).

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

This is a basic ticket state adapter, not a distributed matchmaking scheduler or automatic room allocation service.

The authorized ticket inventory now shows each stored ticket status without needing to open every ticket. The list does not claim to report live queue depth, expiry or automatic assignment.
