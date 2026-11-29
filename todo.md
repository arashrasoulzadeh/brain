# Brain TODO

The single active TODO list for backend, admin, clients and release. Contains only unfinished acceptance criteria; completed work and verification evidence are retained in Git history. [Product plan](plan.md) · [Engineering rules](AGENTS.md) · [Historical phase guides](phases.md).

Backend implementation and verification take priority. Admin/client release work follows the backend gates unless explicitly reprioritized; cross-surface tests needed for backend verification are part of backend work. Reuse existing code and contracts, not parallel implementations. Remove a TODO only after its remaining acceptance criteria are verified and the change is committed and pushed directly to `main`. Do not create pull requests unless the owner explicitly requests one. Historical guides are reference material, not separate task queues.

## Backend

### Verification and hardening (implemented features)

- [ ] Fix the documentation browser smoke failure (homepage heading/navigation/theme) and the Go, TypeScript, Flutter and Kotlin coverage failures. Go statement coverage was 76.6% (3,495 uncovered statements) at `9529c6e`; do not lower the existing thresholds. Fix the observation queue permanent-failure rollback regression reported by the merged PostgreSQL claims change. Expand race/security regression coverage where still missing, and require all CI gates to pass on the final release revision.
- [ ] Make changes under `tests/plugin/database_*` trigger database CI on main and run the real PostgreSQL watch handoff together with the native published-function runtime on the combined revision. Verify remaining transport/multi-host revocation and receipt-reclaim cases; ensure the integration tests execute rather than skip. Reuse the already-passing native CRUD, query, migration and broker suites as regression gates.
- [ ] Close distributed integration gaps: concurrent multi-host caller/grant/lease fencing, replay, ownership transfer, queue ordering, backpressure, retries, crash recovery and atomic effect/outbox commits. Verify packaged Rooms-to-Analytics/Subscriptions delivery, real transport and credential-bound external workers. Cover project isolation, event schema validation, bounded fanout and recursion prevention at these remaining boundaries.
- [ ] Finish PostgreSQL-backed declared-model persistence/version migration, remaining legacy route migration and authorized effectful dependency calls where required. Verify unresolved sandboxed UI/workflow extensions and deployment-plugin privilege separation in the packaged runtime; reuse existing model, helper, lifecycle, optional-dependency and manifest mechanisms.

### Remaining implementation

- [ ] Complete the authenticated player-to-player game flow using the existing Auth, Matchmaking, Rooms, Arena, Games and PvP plugins: restore or create a guest account on first launch, bind ticket ownership and room membership to verified project users, expose scoped player queue/status/cancel operations, automatically pair compatible players and assign a room exactly once, start the match, support authorized state snapshots, moves/input, reconnect and result delivery. Verify with two independent real clients from sign-in through automatic matchmaking to a completed arena and Tic-Tac-Toe game; cover cancellation, duplicate requests, competing assignments, disconnects, hidden state and permission revocation. Keep operator-only mutation routes separate and reuse existing ticket, membership, game and socket primitives.
- [ ] Integrate the merged host-only database server credential storage ([commit 49e3e67](https://github.com/arashrasoulzadeh/brain/commit/49e3e6787096396265c3fc3a1815df659ac96045)) into the existing permission broker and runtime; complete atomic effect fencing, audit, delivery/replay and cross-host commit coordination. Test all principal types at admission, execution, commit, subscription delivery and receipt replay; include direct-writer and pool identity leakage.
- [ ] Complete authorized relationship traversal and relationship-aware owner writes, composite constraints, restricted cascades and cross-table authorization; prevent hidden-row inference before relaxing current owner restrictions.
- [ ] Complete database WebSocket watches using the existing transport and durable watch handoff: subscribe/fetch ordering, reconnect/resnapshot, renewal, cancellation, bounded queues, public/user/owner authorization, session/account/policy revocation and missed-event recovery. Preserve current polling compatibility.
- [ ] Complete durable filtered scheduled and record-change function triggers, production observation dispatcher integration, cross-store watch atomicity, distributed effects, retention/reclaim, legacy migration, retry/dead-letter fencing, recursion and resource budgets, lease-bound effects, and multi-host permission coordination through existing Cortex/Synapse/Neuron and the merged PostgreSQL observation claim/recovery primitives. Verify direct/scheduled/change invocations and workflow approvals/replays, including async writes and scoped subscription delivery; reuse the existing published-function host calls.
- [ ] Complete restricted destructive/advanced schema migrations and type changes with dependency validation, recent operator authentication, backup prerequisites, exposure suspension, rollback, reviewed republishing and audit.
- [ ] Verify production identity-provider configuration and rejection of test-only email/SMS delivery; exercise real private object storage, quota/reconciliation, authoritative room/match recovery and Eye delivery. Fix only demonstrated gaps in existing plugins. Native client callbacks are tracked under Clients.

### Production readiness

- [ ] Rehearse legacy SQLite-to-PostgreSQL cutover with frozen writers, malformed/duplicate/large inputs, interruption/resume, repeat imports, source/target checksums, rollback and verified backups. Use the existing resumable importer; retain originals until recovery is proven.
- [ ] Run the existing `database-scale` benchmark at 1K/100K/1M rows with reproducible hardware/configuration. Publish throughput, p50/p95/p99, CPU, RSS, pool waits, plans, concurrency, version conflicts, outbox lag, subscription/function/SDK latency and artifacts; do not treat test durations as capacity measurements.
- [ ] Rehearse production-like provisioning, TLS, separate credentials, health, shutdown, monitoring, migration and compatibility, digest-pinned multi-architecture GHCR release/Compose deployment and rollback. Verify release gating and coordinated PostgreSQL/object-version off-host backup/restore, alerting and recovery targets; record measured recovery time.
- [ ] Measure mixed app/game workload on the reference 4-vCPU/8-GB profile, including eight-player rooms, latency/loss, tick and input-to-snapshot delays, compiler/runtime queues, CPU, RAM and traffic; publish a conservative capacity limit.
- [ ] Complete production security, integration and recovery acceptance on one release revision before enabling published database reads/writes, function writes, observation delivery, published subscriptions or native outbox delivery. Keep all existing default-denied gates in place until then. Retire legacy Tables only after verified migration, backup, rollback and release gates.

## Admin

- [ ] Finish the missing PostgreSQL management UI for credentials, advanced migrations, triggers, subscriptions, imports and health; extend existing record/schema/policy screens only where needed. Verify the complete workspace against real PostgreSQL with audited confirmations and the shared design system.
- [ ] Extend manifest-driven inventory coverage to alternative storage adapters and remaining plugins.
- [ ] Verify the remaining admin paths end to end in a packaged deployment, including cross-project isolation, permission revocation, lifecycle and custom view boundaries; complete browser screenshots and deployed visual verification.

## Clients

- [ ] Complete cross-platform SDK and app-flow verification: run shared versioned HTTP/socket fixtures on browser JS/TS, Flutter native/web and Android targets; verify lossless wire types, generated contracts, query/transaction/realtime parity, browser cookies/CSRF, invalidation during fetch and safe retries. Exercise a complete arena/Tic-tac-toe match, permission revocation, hidden-state views and connection/deployment recovery. Retain all client coverage gates.
- [ ] Verify Flutter native system-browser callback, Flutter Web cookies and real platform secure token storage (memory adapter tests alone are insufficient).
- [ ] Complete Android production transport integration and verify the App Link callback, background reconnect and expired access-token recovery using the existing coroutine-based Kotlin client.
- [ ] Implement Android Keystore-backed refresh credential storage and test it on a supported emulator/device.
- [ ] Complete and validate Zarvan transport-neutral protocol fixtures with a Dart consumer; document compatibility/error behavior and publish the Kotlin/Android and Zarvan quickstarts. Update existing browser and Flutter quickstarts for the verified flows.
