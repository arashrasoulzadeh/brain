# Browser and JavaScript client

Before connecting a browser, start the [local development stack](developers.md#quickstart). The example below covers the SDK transport boundary, not a fully hosted end-user gateway.

The [JavaScript client](../clients/javascript/src/client.ts) takes an application-supplied, generic `ClientTransport`. It is a transport contract, not a built-in browser gateway. The production Go HTTP server does not expose generic user RPC URLs; see [HTTP API](http-api.md).

```ts
import { JavaScriptClient, type ClientTransport } from "./clients/javascript/src/index.js";

// Supply a real, trusted project-aware transport from your application.
// Do not implement it by embedding an operator token.
function createClient(transport: ClientTransport) {
  return new JavaScriptClient("dev", transport);
}
```

The client validates project IDs and exposes `signIn(username, password)` (returns token and username) and `session(token)` (returns username). The durable auth adapter requires a username in the host identifier grammar, not an arbitrary email address. The host checks the project and user independently. Treat returned tokens as credentials; secure cookie storage and CSRF protection must be integrated at the actual application gateway.

For a published Function, send the method and URL returned by publication with the appropriate JSON input; optionally send a verified project-user bearer. See [function runtime](functions-runtime.md).

The separate [admin client](../clients/javascript/src/admin.ts) provides `adminLogin(apiOrigin, username, secret)` and `adminAction(apiOrigin, session, action)`. It is for trusted operator tooling; the latter resolves to void, not the returned plugin payload. The full HTTP API describes result handling. Never bundle operator credentials into a user-facing browser.

Run the JavaScript and plugin tests from the root with `npm ci`, `npm run typecheck` and `npm run test:ts`.

## First-launch guest and restart recovery

`GuestAuthClient` uses the declared public HTTP guest, resume and refresh routes. Supply a protected, persistent `GuestCredentialStorage` adapter whose read/write keys are the provided origin/project scope, and use the immutable project ID. Do not store bearer credentials in browser localStorage or embed operator credentials. The SDK does not implement a production browser secure-storage or HttpOnly cookie gateway.

```ts
import { GuestAuthClient, type GuestCredentialStorage } from "./clients/javascript/src/index.js";

function createGuestAuth(storage: GuestCredentialStorage) {
  return new GuestAuthClient(location.origin, "dev", storage);
}
// At launch: const session = await auth.restoreOrCreate();
// GameClient session provider: async () => (await auth.restoreOrCreate()).token
```

A saved token is verified before use. Concurrent launch calls on one client share a request. Network errors, denied recovery, malformed responses and failed storage writes are surfaced, not silently replaced by another player. New guests receive a 24-hour access credential and a separate fixed 30-day recovery credential. The SDK atomically persists the complete record, renews access near expiry, validates that the user ID is unchanged, and returns only the gameplay access credential. The recovery secret is reusable until its fixed expiry or administrator revocation; it is not extended by refreshing. A previously saved access-only token remains supported until it expires. Multiple tabs/processes require application-level coordination because refreshing invalidates prior access credentials. Storage failures are surfaced and an expired access token can be renewed again using the unchanged recovery credential.

## Authenticated Tic-Tac-Toe and reconnect

Once the authenticated matchmaking, room and Arena flow has assigned a room, use the browser SDK's dedicated HTTP and socket client. It talks to the actual declared routes, not generic RPC. Serve the app from the API origin (HTTPS, or loopback HTTP for development). Each player needs room-scoped start, move, snapshot, connect and watch access rules.

```ts
import { GameClient } from "./clients/javascript/src/index.js";

// getCurrentUserToken is your application's existing authenticated session provider.
const game = new GameClient(location.origin, "dev", roomId, getCurrentUserToken);
const controller = new AbortController();
const initial = await game.start(controller.signal);
// Keep the newest revision from initial, move responses and watch snapshots.
const watching = game.watch(renderLatestSnapshot, controller.signal);
// On a legal local turn: await game.move(cell, latestRevision, controller.signal);
// On logout, account switch or leaving the room: controller.abort();
// Handle watching rejection (authorization denied, invalid response, retry exhaustion).
```

The watch opens a fresh single-use ticket with the current bearer on each reconnect, sends no application frames, suppresses duplicate revisions and rejects rollback or cross-project snapshots. Transient reconnect failures use bounded exponential backoff; policy denials stop the watch. Moves are never automatically retried: after an ambiguous failure, fetch a snapshot and check its revision/history before deciding whether to submit another move. The session provider owns secure storage and renewal; the game SDK does not itself create guest accounts, refresh credentials, or perform matchmaking.

See also the [Flutter quickstart](flutter-quickstart.md), [Android and Kotlin quickstart](android-quickstart.md), and [Zarvan protocol quickstart](zarvan-quickstart.md).
