# Brain roadmap

The single active TODO list for backend, admin, clients and release. [Product plan](plan.md) · [Engineering rules](AGENTS.md) · [Historical phase guides](phases.md).

Backend implementation and verification take priority. Admin/client release work follows the backend gates unless explicitly reprioritized; cross-surface tests needed for backend verification are part of backend work. Reuse existing code and contracts, not parallel implementations. Remove a TODO only after its remaining acceptance criteria are verified and the change is committed and pushed. Historical guides are reference material, not separate task queues.

## Backend

### Verification and hardening (implemented features)

- [ ] Resolve outstanding main-branch CI failures and run all required gates on one current revision: Go formatting/build/test/vet/race, TypeScript lint/typecheck/tests, sandbox/macOS, admin/browser, documentation inventory, security, production-runtime and coverage. Include project-scoped HTTP routing and cross-surface permission regressions; do not lower coverage thresholds. Use the repository-pinned Go/Node and platform toolchains.
- [ ] Re-run the combined PostgreSQL database and broker integration suites on disposable PostgreSQL 16+: `go test -count=1 -v ./tests/database` and the database workflow's plugin/admin/Synapse tests with `BRAIN_TEST_POSTGRES_DSN`. Ensure watch-test changes trigger database CI and that native tests actually execute. Cover existing public/user/owner exposure, migration metadata and drift, role/session identity and pooled reuse, CRUD and atomic/versioned transactions, owner-write and receipt revocation, terminal receipt reclaim, and the published-function runtime and watch handoff together. Repair regressions rather than rebuild these features.
- [ ] Extend existing auth/broker/observation/worker integration to real transport and concurrent multi-host cases: trusted project context across invocation modes, project and scope isolation, grant/lease rechecks, replay, ownership transfer, queue ordering, backpressure, retries, crash recovery, atomic effect/outbox commits, event schema validation, bounded fanout and recursion prevention. Exercise packaged Rooms-to-Analytics/Subscriptions delivery and credential-bound external workers.
- [ ] Verify remaining dynamic-runtime and plugin lifecycle contracts end to end using the existing manifest, model, state transition, optional dependency, helper registry, SDK and dashboard mechanisms. Cover model persistence/version migration, project-scoped configuration, grant revocation during promotion/drain/rollback/uninstall, sandboxed UI/workflow extensions and deployment-plugin privilege separation. Fix only demonstrated gaps.

### Remaining implementation

- [ ] Add hashed, rotating, expiring, project/resource/operation/column-scoped database server credentials using the existing permission broker. Test all principal types at admission, execution, commit, subscription delivery and receipt replay; include direct-writer and pool identity leakage.
- [ ] Complete authorized relationship traversal and relationship-aware owner writes, composite constraints, restricted cascades and cross-table authorization; prevent hidden-row inference before relaxing current owner restrictions.
- [ ] Complete database WebSocket watches using the existing transport and durable watch handoff: subscribe/fetch ordering, reconnect/resnapshot, renewal, cancellation, bounded queues, public/user/owner authorization, session/account/policy revocation and missed-event recovery. Preserve current polling compatibility.
- [ ] Complete durable filtered scheduled and record-change function triggers, retry/dead-letter fencing, recursion and resource budgets, lease-bound effects, and multi-host permission coordination through existing Cortex/Synapse/Neuron and observations. Verify direct/scheduled/change invocations and workflow approvals/replays, including async writes and scoped subscription delivery; reuse the existing published-function host calls.
- [ ] Complete restricted destructive/advanced schema migrations and type changes with dependency validation, recent operator authentication, backup prerequisites, exposure suspension, rollback, reviewed republishing and audit.
- [ ] Close remaining production auth/files and gameplay integration gaps identified by actual tests: native auth callbacks and real-provider configuration, test-only email/SMS delivery rejection, private object storage/quota/reconciliation, authoritative room/match recovery and Eye delivery. Preserve existing plugin-first boundaries and do not rebuild implemented flows.

### Production readiness

- [ ] Rehearse legacy SQLite-to-PostgreSQL cutover with frozen writers, malformed/duplicate/large inputs, interruption/resume, repeat imports, source/target checksums, rollback and verified backups. Use the existing resumable importer; retain originals until recovery is proven.
- [ ] Run the existing `database-scale` benchmark at 1K/100K/1M rows with reproducible hardware/configuration. Publish throughput, p50/p95/p99, CPU, RSS, pool waits, plans, concurrency, version conflicts, outbox lag, subscription/function/SDK latency and artifacts; do not treat test durations as capacity measurements.
- [ ] Rehearse production-like provisioning, TLS, separate credentials, health, shutdown, monitoring, migration and compatibility, digest-pinned multi-architecture GHCR release/Compose deployment and rollback. Verify release gating and coordinated PostgreSQL/object-version off-host backup/restore, alerting and recovery targets; record measured recovery time.
- [ ] Measure mixed app/game workload on the reference 4-vCPU/8-GB profile, including eight-player rooms, latency/loss, tick and input-to-snapshot delays, compiler/runtime queues, CPU, RAM and traffic; publish a conservative capacity limit.
- [ ] Pass production security, integration and recovery acceptance criteria before enabling published database reads/writes, function writes, observation delivery, published subscriptions or native outbox delivery. Keep all existing default-denied gates in place until then.
- [ ] Retire legacy Tables only after verified migration, backup, rollback and release gates.

## Admin

- [ ] Complete the existing PostgreSQL admin workspace with the shared design system: records, schema, policy, credentials, migrations, triggers, subscriptions, imports and health. Verify real PostgreSQL/browser interactions and audited confirmations, reusing existing metadata, schema description and migration audit actions.
- [ ] Extend manifest-driven inventory coverage to alternative storage adapters and remaining plugins.
- [ ] Verify new admin paths end to end in a packaged deployment, including cross-project isolation, permission revocation, plugin lifecycle and custom view boundaries.
- [ ] Complete browser screenshots and deployed visual verification.

## Clients

- [ ] Verify browser JS/TS, Flutter native/web and Android against shared versioned HTTP/socket fixtures, generated contracts, lossless wire types, query/transaction/realtime parity and coverage. Test browser cookies/CSRF, invalidation during fetch and safe retries.
- [ ] Verify Flutter native system-browser callback, Flutter Web cookies and real platform secure token storage (memory adapter tests alone are insufficient).
- [ ] Complete Android production transport integration and verify the App Link callback, background reconnect and expired access-token recovery using the existing coroutine-based Kotlin client.
- [ ] Implement Android Keystore-backed refresh credential storage and test it on a supported emulator/device.
- [ ] Run shared fixtures on native targets; verify browser, Flutter and Android app flows, a complete arena/Tic-tac-toe match, permission revocation, hidden-state views and recovery after connection/deployment failures.
- [ ] Complete and validate Zarvan transport-neutral protocol fixtures with a Dart consumer; document compatibility/error behavior and publish the Kotlin/Android and Zarvan quickstarts. Update existing browser and Flutter quickstarts for the verified flows.

## Verification evidence and boundaries

Earlier merged work is not a request to implement it again. Native PostgreSQL queries (membership/ranges/literal text, nested AND/OR, multi-column ordering, composite cursors, counts/aggregations), homogeneous bulk mutations and creation-time native indexes/unique constraints/foreign keys have passed focused real PostgreSQL tests. Existing native CRUD, resumable import, watch handoff, durable observation queue and published-function grants/host calls remain the implementation baseline.

- [Database CI at a2b3946](https://github.com/arashrasoulzadeh/brain/actions/runs/46180416599/job/141088474398): real native database tests passed.
- [PR #71 database CI](https://github.com/arashrasoulzadeh/brain/actions/runs/46179998338/job/141087161624): real watch handoff passed with fixture worker replies; general tests/coverage failed on that head.
- [Merged PR #73 database CI](https://github.com/arashrasoulzadeh/brain/actions/runs/46193379755): PostgreSQL, TypeScript and native function runtime jobs passed, including actual HTTP/Cortex/Synapse/Neuron/PostgreSQL integration. Local publication locking is not multi-host coordination.
- [PR #38 coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46029148869) and [merged #73 coverage](https://github.com/arashrasoulzadeh/brain/actions/runs/46193379794) failed. Combined-head verification is still outstanding; merge status alone is not release readiness.

Keep implementation evidence and historic completed checklists in Git history. Do not waive security, migration, client or release requirements because older individual tests passed.
