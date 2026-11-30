# Authentication

Project accounts and sessions. [Authoritative manifest](../../plugins/auth/plugin.yaml).

## Developer

Use signup/signin with username and password, guest for a guest session, and session/identity with a session token. Durable usernames follow the project identifier grammar and may not use the reserved guest- prefix. Password hashes and session digests are persisted server-side; do not return or log them.

For first-launch clients, use `POST /{project}/auth/guest` with `{}`, then persist the returned token in application-owned protected credential storage. On restart use `POST /{project}/auth/resume` with `{"token":"<user-token>"}`. The latter returns only the verified `userId`; the project is resolved by the host. It uses the same durable identity lookup as `auth.identity`, without an operator session. Never send tokens in query strings. Both routes return no-store responses. Guest creation additionally returns `expiresAt`, `refreshToken` and `refreshExpiresAt` (Unix milliseconds for expiry fields). Keep the refresh credential separate from the gameplay bearer. POST `/{project}/auth/refresh` with `{"refreshToken":"<guest-recovery-token>"}` issues a new 24-hour access token for the same guest, invalidates the previous access tokens for that guest, and returns the fixed recovery expiry without echoing the recovery secret. The recovery credential is reusable for 30 days from issuance (not sliding), stored only as a digest server-side, and revoked with the existing administrative session revocation. Serialize refresh calls per guest; the latest successful refresh invalidates prior access tokens. Older guests without a recovery credential cannot recover after access expiry. Never silently replace a rejected guest identity.

## Administrator

Enable the declared auth operations, grant only necessary access (including public rules for auth.guest, auth.resume and auth.refresh when the access provider is installed), and use Accounts and sessions to list redacted records or revoke a username's sessions. For enrolled user invocation, grant host auth.identity and the user's target operation; do not confuse operator and user credentials.

## Example payloads

auth.signup / auth.signin: {"username":"player","password":"example-password"}; auth.guest: {}; auth.session / auth.identity: {"token":"<user-token>"}; auth.admin.accounts: {"after":""}; auth.admin.sessions.revoke: {"username":"player"}.

Payload snippets are arguments to the declared operation, not standalone HTTP routes. Use the [HTTP invocation contract](../http-api.md) and exact manifest version/capability. Host-owned context, internal snapshots and grants must not be supplied by public callers.

## Limitations

The transport SDK is not a public authentication gateway or integrated OAuth provider. Keep real credentials out of samples and logs.

The account list supports literal case-insensitive username/user-ID search, kind (registered, guest or suspended), limit 1–50 and an after cursor. Session inspection returns active-session count and earliest/latest expiry as Unix milliseconds, never credentials or session identifiers. Suspend and reactivate use the existing resource-bound `auth.admin.manage` capability; suspension atomically invalidates stored sessions and blocks new sign-ins. Reactivation does not recreate revoked sessions. Guest accounts are not suspendable; revoke their sessions instead. These operations use the durable host adapter, not the standalone SDK fixture store.
