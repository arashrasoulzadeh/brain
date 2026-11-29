# Brain roadmap

The single active TODO list for backend, admin, clients and release. [Product plan](plan.md) · [Engineering rules](AGENTS.md) · [Historical phase guides](phases.md).

Backend implementation and verification take priority. Admin/client release work follows the backend gates unless explicitly reprioritized; cross-surface tests needed for backend verification are part of backend work. Reuse existing code and contracts, not parallel implementations. Remove a TODO only after its remaining acceptance criteria are verified and the change is committed and pushed. Historical guides are reference material, not separate task queues.

## Backend

### Verification and hardening (implemented features)

- [ ] Fix the documentation browser smoke failure (homepage heading/navigation/theme) and the Go, TypeScript, Flutter and Kotlin coverage failures. Go statement coverage was 76.6% (3,495 uncovered statements) at `9529c6e`; do not lower the existing thresholds. Expand race/security regression coverage where still missing, and require all CI gates to pass on the final release revision.
- [ ] Verify remaining real PostgreSQL transport/multi-host revocation and receipt-reclaim cases; ensure the integration tests execute rather than skip. Reuse the already-passing native CRUD, query, migration, broker, watch handoff and published-function runtime suites as regression gates.
- [ ] Close distributed integration gaps: concurrent multi-host caller/grant/lease fencing, replay, ownership transfer, queue ordering, backpressure, retries, crash recovery and atomic effect/outbox commits. Verify packaged Rooms-to-Analytics/Subscriptions delivery, real transport and credential-bound external workers. Cover project isolation, event schema validation, bounded fanout and recursion prevention at these remaining boundaries.
- [ ] Finish PostgreSQL-backed declared-model persistence/version migration, remaining legacy route migration and authorized effectful dependency calls where required. Verify unresolved sandboxed UI/workflow extensions and deployment-plugin privilege separation in the packaged runtime; reuse existing model, helper, lifecycle, optional-dependency and manifest mechanisms.

### Remaining implementation

- [ ] Add hashed, rotating, expiring, project/resource/operation/column-scoped database server credentials using the existing permission broker. Test all principal types at admission, execution, commit, subscription delivery and receipt replay; include direct-writer and pool identity leakage.
- [ ] Complete authorized relationship traversal and relationship-aware owner writes, composite constraints, restricted cascades and cross-table authorization; prevent hidden-row inference before relaxing current owner restrictions.
- [ ] Complete database WebSocket watches using the existing transport and durable watch handoff: subscribe/fetch ordering, reconnect/resnapshot, renewal, cancellation, bounded queues, public/user/owner authorization, session/account/policy revocation and missed-event recovery. Preserve current polling compatibility.
- [ ] Complete durable filtered scheduled and record-change function triggers, retry/dead-letter fencing, recursion and resource budgets, lease-bound effects, and multi-host permission coordination through existing Cortex/Synapse/Neuron and observations. Verify direct/scheduled/change invocations and workflow approvals/replays, including async writes and scoped subscription delivery; reuse the existing published-function host calls.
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

## Verification evidence and boundaries

Completed general checks are not separate implementation TODOs. [Merged main test workflow at c3552ae](https://github.com/arashrasoulzadeh/brain/actions/runs/46193496517) passed Go formatting/test/vet, the configured distributed race suite, TypeScript, admin, macOS and production-runtime jobs. At `9529c6e`, documentation, TypeScript, admin, macOS and production-runtime passed again; [browser verification](https://github.com/arashrasoulzadeh/brain/actions/runs/46194165781) failed waiting for the documentation homepage heading and [coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46194165815) failed Go, TypeScript, Flutter and Kotlin thresholds. The general Go job on that revision was still running at review. All required checks remain mandatory regression gates for the final release.

[Merged PR #75 database CI at d5024d2](https://github.com/arashrasoulzadeh/brain/actions/runs/46196700103) passed all three jobs; the PostgreSQL logs explicitly report PASS for `TestDatabaseWatchPostgresHandoff` and `TestDatabasePublishedFunctionPostgres`, and the packaged native-runtime job reports PASS for `TestDatabasePublishedFunctionRuntime`. The main database workflow now includes `tests/plugin/**` in its push paths and requires these PASS markers. [General tests](https://github.com/arashrasoulzadeh/brain/actions/runs/46196700085) and [documentation](https://github.com/arashrasoulzadeh/brain/actions/runs/46196700129) passed on the same revision; [browser verification](https://github.com/arashrasoulzadeh/brain/actions/runs/46196700060) failed at the developer-guide heading selector and [coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46196700498) still failed the four language gates. Real transport/multi-host revocation, receipt reclamation and production-scale benchmarks are not certified by these results.

Earlier merged work is not a request to implement it again. Native PostgreSQL queries (membership/ranges/literal text, nested AND/OR, multi-column ordering, composite cursors, counts/aggregations), homogeneous bulk mutations and creation-time native indexes/unique constraints/foreign keys have passed focused real PostgreSQL tests. Existing native CRUD, resumable import, watch handoff, durable observation queue and published-function grants/host calls remain the implementation baseline.

- [Database CI at a2b3946](https://github.com/arashrasoulzadeh/brain/actions/runs/46180416599/job/141088474398): real native database tests passed.
- [PR #71 database CI](https://github.com/arashrasoulzadeh/brain/actions/runs/46179998338/job/141087161624): real watch handoff passed with fixture worker replies; general tests/coverage failed on that head.
- [Merged PR #73 database CI](https://github.com/arashrasoulzadeh/brain/actions/runs/46193379755): PostgreSQL, TypeScript and native function runtime jobs passed, including actual HTTP/Cortex/Synapse/Neuron/PostgreSQL integration. Local publication locking is not multi-host coordination.
- [PR #38 coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46029148869) and [merged #73 coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46193379794) failed. Full green release CI is still outstanding; merge status alone is not release readiness.

Keep implementation evidence and historic completed checklists in Git history. Do not waive security, migration, client or release requirements because older individual tests passed.
