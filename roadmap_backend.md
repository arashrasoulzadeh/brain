# Backend roadmap

Backend infrastructure, release, deployment, backup, capacity, and security work. This is the active roadmap.

## Backend laws

- [x] Keep the core host limited to shared infrastructure and contracts. Verified with `go test ./...`, `go vet ./...`, and the plugin-first source layout: product capabilities remain under `plugins/`; Go host packages provide transport, isolation, lifecycle, permissions, storage primitives, worker supervision, and contracts.
- [x] Enforce project isolation at every request, job, socket, worker, and commit boundary. Verified by Go project middleware/SQL/plugin/worker/WebSocket/WASM tests, packaged isolation tests, and TypeScript isolation gates across dashboard, files, tables, auth, functions, rooms, matchmaking, subscriptions, and arena.
- [x] Require host-authenticated execution context for every production plugin handler. Verified by project middleware trust checks, broker authorization, worker invocation binding, credential tamper/replay tests, and publish-credential boundary tests.
- [x] Bind every production commit to a single-use host-issued invocation credential. Verified by credential project/operation binding, tamper rejection, replay rejection, concurrent single-use, and revoked-grant recheck tests; raw host-call commits remain test-only.
- [x] Complete a deep security audit across every plugin and add regression tests for every finding. Verified across analytics, arena, auth, dashboard, files, functions, invites, matchmaking, rooms, subscriptions, tables, and SDK/host boundaries, including project binding, authorization, replay/idempotency, input/path validation, network targets, secret handling, and manifest boundaries.
- [x] Keep operator access separate from end-user access. Verified by isolated operator/end-user token stores, cross-use rejection tests, and operator revocation coverage in `tests/auth/auth.test.ts`.
- [x] Treat destructive actions, migrations, releases, and permission changes as audited operations. Verified by the audited `LifecycleService` wrapper, denied/failure/success audit tests, and admin HTTP boundary tests in `tests/admin/` and `tests/app/`.

## Backup and restore


## Final backend gates

- [x] Project isolation holds across APIs, SQL, workers, jobs, sockets, and WASM. Verified by the full Go suite, race suite, TypeScript isolation gates, and the plugin project-boundary audit commits.
- [x] Recovery works after connection, worker, and deployment failures. Verified by connection/reconnect tests, bounded worker restart tests, idempotent invocation recovery, release rollback compatibility tests, and deployment recovery-record/runbook checks.
- [x] Multi-architecture images are digest-pinned. Verified by release-manifest validation requiring immutable SHA-256 references for backend, compiler, and runner images.
- [x] Compose deployment and rollback are rehearsed in CI. Verified by the `test.yml` clean-environment and full deploy/rollback/restore rehearsal jobs, with local development explicitly remaining Docker-free.
- [x] Production limits are based on measured capacity. Verified by bounded memory/capacity validation and the eight-player capacity gate.

## Project-first HTTP migration (PR #38)

- [ ] Finish all required Go, macOS, TypeScript, admin-browser, security, deployment, documentation and race checks; merge the breaking URL and plugin manifest migration only after all checks pass.

## Relational database redesign (release candidate)

### Baseline verification — 2026-11-28

Baseline `e4ccae4d434553a347fb8b25be853ae89170b516` (PR #69). PR #68 PostgreSQL job [141057459204](https://github.com/arashrasoulzadeh/brain/actions/runs/46170458941/job/141057459204) ran `TestPostgresNativeRecords` successfully (1.43s test duration, not a benchmark); its database TypeScript and admin-browser workflows also passed. General test, documentation and browser workflows failed. The Go job stopped at formatting before the full suite; the admin test used an obsolete refresh-button label; documentation inventory omitted two mounted routes and the database guide lacked required headings. PR #69 subsequently reported failures in database ([run 46175182303](https://github.com/arashrasoulzadeh/brain/actions/runs/46175182303)), general tests, documentation and browser verification; admin-browser passed and coverage was queued. The database job stopped at its formatting gate, before PostgreSQL execution. Its TypeScript job passed. The general Go job supplied six additional formatting patches, now applied on the verification branch. PR #70 browser verification identified a missing database guide index entry, also corrected. The database workflow now prints formatting diffs and executes existing broker/observation contract tests in addition to the native PostgreSQL tests; those contracts do not constitute a real end-to-end subscription test. Latest-head CI is pending. None of the previous passes verifies the #69 merge.

- [ ] Obtain a complete checkout and pinned Go 1.26.11, Node 22, PostgreSQL 16+, browser, Flutter/Dart and Android toolchains. Current audit container has Go 1.23.2, Node 22.16.0, no PostgreSQL/Flutter/Dart or Docker executable, and GitHub DNS resolution fails. GitHub API source access is available but is not a build environment.
- [ ] Verify CI-reported formatting corrections and repair any additional #69 formatting, compile, manifest or runtime errors. Run `go test ./...`, `go vet ./...`, `go test -race ./...`, `npm run lint:ts`, `npm run typecheck`, `npm run test:ts` and every repository release gate.
- [ ] Re-run documentation inventory, admin rendering, browser verification and coverage without bypassing assertions. Run `python -m unittest discover -s tests/documentation` and the repository-defined browser/admin workflows.
- [ ] Run `BRAIN_TEST_POSTGRES_DSN=... go test -count=1 -v ./tests/database` only with a disposable PostgreSQL instance; confirm integration cases execute, not skip. Extend full broker/auth/observation/transport and concurrent multi-host tests for active revocation, replay, ownership transfer, out-of-order commit and crash recovery.
- [ ] Implement and test hashed, rotating, expiring, project/resource/operation/column-scoped server credentials in the existing broker. Verify all principal types at admission, execution, commit, subscription delivery and receipt replay; include direct-writer and pool identity leakage cases.
- [ ] Implement and test authorized relationship traversal, relationship-aware owner writes, composite constraints, restricted cascades, cross-table operations and hidden-row inference resistance before relaxing current owner restrictions.
- [ ] Implement and test WebSocket watch lifecycle, reconnect/resnapshot, renewal, cancellation, bounded backpressure, public/user/owner policy, session and account revocation through the existing transport; verify durable handoff and retention ordering.
- [ ] Implement and test typed function host calls, durable filtered scheduled/change triggers, retry/dead-letter fencing, recursion/resource budgets and scoped function permissions using Cortex, Synapse, Neuron and existing observations.
- [ ] Implement and test restricted destructive/advanced schema migrations with dependency validation, recent operator auth, backup prerequisites, exposure suspension, migration rollback and reviewed republishing.
- [ ] Complete shared-design-system PostgreSQL admin workspace and browser interaction tests; cover records, schema, policy, credentials, migrations, triggers, subscriptions, imports and health.
- [ ] Run full browser JS/TS, Flutter/Dart and Android suites; verify generated contracts, lossless wire types, query/transaction/realtime parity and coverage.
- [ ] Rehearse PostgreSQL/SQLite migration with frozen writers, malformed/duplicate/large sources, interruption and repeat imports, checksums, rollback and verified backups before retiring legacy Tables.
- [ ] Run `database-scale` on 1K/100K/1M rows with reproducible hardware/configuration and measured throughput, p50/p95/p99, CPU, RSS, pool waits, plans, concurrency, outbox, subscription, function and SDK latency; publish actual artifacts.
- [ ] Rehearse production-like provisioning, TLS, credentials, health, shutdown, monitoring, migration and compatibility, coordinated backup/restore and rollback. Close no acceptance criterion without evidence.

Keep published reads/writes, function writes, observation delivery, published subscriptions and native outbox delivery default-denied. Do not remove legacy application storage or enable destructive migrations before verified cutover/recovery.

### PR #70 and #71 integration verification

PR #70 was merged as `f331790be4b9baed993038455bdedf0d3390f393`. Its [database workflow](https://github.com/arashrasoulzadeh/brain/actions/runs/46179172384) passed real PostgreSQL, broker and durable observation tests, host compile, generated manifest SDK, and TypeScript checks. Documentation and browser verification passed.

PR #71 adds `TestDatabaseWatchPostgresHandoff` for real PostgreSQL capture and lease draining, the existing permission broker, and SQLite watch/receipt storage, including owner isolation, initial snapshot, retry, ownership transfer, cancellation, session expiry and policy revocation. Its [database workflow](https://github.com/arashrasoulzadeh/brain/actions/runs/46179998338) passed; general tests and coverage failed. Worker replies are fixtures; actual HTTP/WebSocket client transport and production worker execution remain separate end-to-end gates.

- [ ] Re-run `BRAIN_TEST_POSTGRES_DSN=... go test -count=1 -v ./tests/plugin -run '^TestDatabaseWatchPostgresHandoff

- [ ] Verify native PostgreSQL pool, project roles, RLS, transaction lifecycle and integration suite.
- [ ] Verify operator-only database plugin, broker binding, schema inspection, CRUD, idempotency and change history.
- [ ] Verify guided versioned migrations, transactional dry runs, native indexes/constraints and structural drift fingerprints (implemented; PostgreSQL execution pending); verify typed constant defaults, native CHECK constraints and guided nullability/default changes (implemented; focused planner tests pass); finish destructive DDL, type changes, full dependency validation and restore/review.
- [ ] Verify gated public/authenticated/owner read exposure, migration metadata, native SELECT RLS, column/filter/sort allowlists, broker grants and session rechecks (implemented; real PostgreSQL and full broker CI pending); verify owner-only writes, write-column allowlists and authorization-aware retry receipts (implemented behind a separate default-denied gate); complete relationship-aware user writes and server credentials; verify versioned old/new scoped capture and lease-bound table invalidation preparation (implemented); integrate existing subscriptions/functions consumers and realtime authorization.
- [ ] Verify legacy snapshot and resumable import integrity, interruption/resume, duplicate detection and rollback; rehearse cutover/recovery (streaming parser unit tests pass; PostgreSQL/SQLite integration pending).
- [ ] Complete dedicated admin workspace (native schema description and paginated migration audit action implemented; real PostgreSQL/browser verification pending), client subscription integration and SDK parity; JavaScript/TypeScript operator and published public/user contracts implemented and isolated tests passed. Kotlin published public/user structured transport implemented and focused test body passed; Flutter equivalent implemented, execution pending. Full client and browser gates pending.
- [ ] Verify bounded membership, range and literal text filters (unit and real PostgreSQL CI; implementation merged in PR #68).
- [ ] Verify nested AND/OR filters, multi-column sorting, stable composite cursors, counts and bounded aggregations in full CI and real PostgreSQL (implemented; focused unit tests pass).
- [ ] Verify bounded homogeneous bulk operations in full CI and real PostgreSQL (implemented; focused unit tests pass).
- [ ] Verify version-checked upsert and broker-authorized mixed-operation/cross-table transactions (implemented; focused tests pass; broker and PostgreSQL integration pending).
- [ ] Verify PostgreSQL 16 role memberships, session identity, permission revocation, idempotency races, and connection reuse (role admission/commit checks implemented; integration pending).
- [ ] Verify creation-time native indexes, unique constraints and same-project foreign keys (implemented; focused plan tests pass).
- [ ] Verify durable outbox claims, leases, retries, dead letters, retention and backpressure without sequence-watermark loss (storage and bounded host lease-draining contract implemented; stable project-scoped event IDs, revocation and stale-lease tests pass in isolated harness; generic atomic durable observation-queue handoff and manifest-scoped observer authorization implemented (restart, retry, rollback and resource revocation tests added); leased PostgreSQL handoff and a scoped control-plane subscriptions observer implemented behind default-denied gate; verify broker/PostgreSQL integration, verify terminal-event identity-checked receipt reclamation and metadata upgrade (implemented; PostgreSQL execution pending), authenticated session-bound watch polling and lease-scoped revision relay implemented behind default-denied gates; verify end-to-end, verify SDK watch polling methods (JS and Kotlin focused tests passed; Flutter unexecuted); add automatic reconnect and WebSocket support; complete function consumers; delivery remains disabled).
- [ ] Verify operator function reads through existing function bridge; verify staged scheduled operator function transactions through the existing Neuron bridge (implemented behind default-denied gate; focused intent tests pass, broker/host/PostgreSQL integration pending); complete change/scheduled triggers, multi-host function permission coordination and scoped subscription delivery with existing Cortex, Neuron, Synapse and observations.
- [ ] Verify resumable SQLite inventory, explicit mapping, durable checkpoints and source/target integrity checks (implemented); exercise large snapshots and rehearse safe cutover/rollback with original snapshots retained.
- [ ] Measure 1K, 100K and 1M record workloads; verify pool limits, concurrent writes, outbox lag and function overhead (legacy invocation serialization bypassed only for native relational planner; measurement pending).
- [ ] Rehearse production provisioning, TLS, separate credentials, backups, restore, monitoring and release rollback.
- [ ] Retire legacy Tables only after all migration and release gates pass.

- [ ] Execute opt-in PostgreSQL scale benchmark at 1K/100K/1M rows (harness and manual workflow added); publish measured latency, throughput, memory, query plans, pool waits, concurrent version checks and outbox lag; complete CPU, end-to-end and function overhead measurements.


### Published function database bridge — implementation under review

PR #73 adds exact `database.published.<capability>:<table>` grants pinned with immutable publication source/method, immediate settings revocation checks, original-caller public/user get/list routing, staged authenticated owner insert/update/delete (non-GET only), and bounded Cortex/Synapse/Neuron host calls. Production flags remain unchanged. The local publication metadata lock spans host database commit; this is not multi-host coordination.

- [x] Verify the initial real PostgreSQL published function integration regression (fixture worker replies), durable permission snapshot test, and authenticated insert rollback/idempotency and revocation tests. [Database CI at 1ea62fba](https://github.com/arashrasoulzadeh/brain/actions/runs/46192261300) executed TestDatabasePublishedFunctionPostgres (3.65s), TestPublishedDatabasePermissionsRequireRepublish, TestPublishedDatabaseHostCallLeasePreservesCaller and TestGRPCNestedReadOnSameTwoSlotNeuron; all passed. Native runtime test was explicitly skipped in that job.
- [x] Verify expanded native PostgreSQL get/update/delete, feature-gate and forged project/projection regressions. [Database CI at 4290c47](https://github.com/arashrasoulzadeh/brain/actions/runs/46192587190) passed the expanded fixture (0.41s) and full native HTTP/Cortex/Synapse/Neuron/PostgreSQL test (6.55s).
- [ ] Verify final branch after staging admission, call-budget hardening and sanitized operator denial diagnostics.
- [x] Verify gRPC parent/child published database transport and native macOS sandbox host calls; run the combined actual HTTP/worker/PostgreSQL deployment path. Database run 46192587190 and [macOS job](https://github.com/arashrasoulzadeh/brain/actions/runs/46192587135/job/141126537659) at 4290c47 passed. The native regression uses real HTTP handler, gRPC and isolated auth/database/function workers, with fixture-seeded access rules and session state. These test durations are not performance benchmarks.
- [ ] Retain default-denied gates until all production integration, security and recovery criteria pass.

The first PR #73 head passed database and documentation CI before the new integration test was added. Full general tests exposed the existing database admin workspace inventory and enrollment status failures, a macOS stale-pin fixture newline bug, and an initial transport regression; corrective commits are included. Latest-head CI is not yet verified.
` on a disposable PostgreSQL instance against the combined main branch and run full repository checks before enabling any production watch or delivery gate.

### Existing implementation acceptance criteria

- [ ] Verify native PostgreSQL pool, project roles, RLS, transaction lifecycle and integration suite.
- [ ] Verify operator-only database plugin, broker binding, schema inspection, CRUD, idempotency and change history.
- [ ] Verify guided versioned migrations, transactional dry runs, native indexes/constraints and structural drift fingerprints (implemented; PostgreSQL execution pending); verify typed constant defaults, native CHECK constraints and guided nullability/default changes (implemented; focused planner tests pass); finish destructive DDL, type changes, full dependency validation and restore/review.
- [ ] Verify gated public/authenticated/owner read exposure, migration metadata, native SELECT RLS, column/filter/sort allowlists, broker grants and session rechecks (implemented; real PostgreSQL and full broker CI pending); verify owner-only writes, write-column allowlists and authorization-aware retry receipts (implemented behind a separate default-denied gate); complete relationship-aware user writes and server credentials; verify versioned old/new scoped capture and lease-bound table invalidation preparation (implemented); integrate existing subscriptions/functions consumers and realtime authorization.
- [ ] Verify legacy snapshot and resumable import integrity, interruption/resume, duplicate detection and rollback; rehearse cutover/recovery (streaming parser unit tests pass; PostgreSQL/SQLite integration pending).
- [ ] Complete dedicated admin workspace (native schema description and paginated migration audit action implemented; real PostgreSQL/browser verification pending), client subscription integration and SDK parity; JavaScript/TypeScript operator and published public/user contracts implemented and isolated tests passed. Kotlin published public/user structured transport implemented and focused test body passed; Flutter equivalent implemented, execution pending. Full client and browser gates pending.
- [ ] Verify bounded membership, range and literal text filters (unit and real PostgreSQL CI; implementation merged in PR #68).
- [ ] Verify nested AND/OR filters, multi-column sorting, stable composite cursors, counts and bounded aggregations in full CI and real PostgreSQL (implemented; focused unit tests pass).
- [ ] Verify bounded homogeneous bulk operations in full CI and real PostgreSQL (implemented; focused unit tests pass).
- [ ] Verify version-checked upsert and broker-authorized mixed-operation/cross-table transactions (implemented; focused tests pass; broker and PostgreSQL integration pending).
- [ ] Verify PostgreSQL 16 role memberships, session identity, permission revocation, idempotency races, and connection reuse (role admission/commit checks implemented; integration pending).
- [ ] Verify creation-time native indexes, unique constraints and same-project foreign keys (implemented; focused plan tests pass).
- [ ] Verify durable outbox claims, leases, retries, dead letters, retention and backpressure without sequence-watermark loss (storage and bounded host lease-draining contract implemented; stable project-scoped event IDs, revocation and stale-lease tests pass in isolated harness; generic atomic durable observation-queue handoff and manifest-scoped observer authorization implemented (restart, retry, rollback and resource revocation tests added); leased PostgreSQL handoff and a scoped control-plane subscriptions observer implemented behind default-denied gate; verify broker/PostgreSQL integration, verify terminal-event identity-checked receipt reclamation and metadata upgrade (implemented; PostgreSQL execution pending), authenticated session-bound watch polling and lease-scoped revision relay implemented behind default-denied gates; verify end-to-end, verify SDK watch polling methods (JS and Kotlin focused tests passed; Flutter unexecuted); add automatic reconnect and WebSocket support; complete function consumers; delivery remains disabled).
- [ ] Verify operator function reads through existing function bridge; verify staged scheduled operator function transactions through the existing Neuron bridge (implemented behind default-denied gate; focused intent tests pass, broker/host/PostgreSQL integration pending); complete change/scheduled triggers, multi-host function permission coordination and scoped subscription delivery with existing Cortex, Neuron, Synapse and observations.
- [ ] Verify resumable SQLite inventory, explicit mapping, durable checkpoints and source/target integrity checks (implemented); exercise large snapshots and rehearse safe cutover/rollback with original snapshots retained.
- [ ] Measure 1K, 100K and 1M record workloads; verify pool limits, concurrent writes, outbox lag and function overhead (legacy invocation serialization bypassed only for native relational planner; measurement pending).
- [ ] Rehearse production provisioning, TLS, separate credentials, backups, restore, monitoring and release rollback.
- [ ] Retire legacy Tables only after all migration and release gates pass.

- [ ] Execute opt-in PostgreSQL scale benchmark at 1K/100K/1M rows (harness and manual workflow added); publish measured latency, throughput, memory, query plans, pool waits, concurrent version checks and outbox lag; complete CPU, end-to-end and function overhead measurements.


### Published function database bridge — implementation under review

PR #73 adds exact `database.published.<capability>:<table>` grants pinned with immutable publication source/method, immediate settings revocation checks, original-caller public/user get/list routing, staged authenticated owner insert/update/delete (non-GET only), and bounded Cortex/Synapse/Neuron host calls. Production flags remain unchanged. The local publication metadata lock spans host database commit; this is not multi-host coordination.

- [x] Verify the initial real PostgreSQL published function integration regression (fixture worker replies), durable permission snapshot test, and authenticated insert rollback/idempotency and revocation tests. [Database CI at 1ea62fba](https://github.com/arashrasoulzadeh/brain/actions/runs/46192261300) executed TestDatabasePublishedFunctionPostgres (3.65s), TestPublishedDatabasePermissionsRequireRepublish, TestPublishedDatabaseHostCallLeasePreservesCaller and TestGRPCNestedReadOnSameTwoSlotNeuron; all passed. Native runtime test was explicitly skipped in that job.
- [x] Verify expanded native PostgreSQL get/update/delete, feature-gate and forged project/projection regressions. [Database CI at 4290c47](https://github.com/arashrasoulzadeh/brain/actions/runs/46192587190) passed the expanded fixture (0.41s) and full native HTTP/Cortex/Synapse/Neuron/PostgreSQL test (6.55s).
- [ ] Verify final branch after staging admission, call-budget hardening and sanitized operator denial diagnostics.
- [x] Verify gRPC parent/child published database transport and native macOS sandbox host calls; run the combined actual HTTP/worker/PostgreSQL deployment path. Database run 46192587190 and [macOS job](https://github.com/arashrasoulzadeh/brain/actions/runs/46192587135/job/141126537659) at 4290c47 passed. The native regression uses real HTTP handler, gRPC and isolated auth/database/function workers, with fixture-seeded access rules and session state. These test durations are not performance benchmarks.
- [ ] Retain default-denied gates until all production integration, security and recovery criteria pass.

The first PR #73 head passed database and documentation CI before the new integration test was added. Full general tests exposed the existing database admin workspace inventory and enrollment status failures, a macOS stale-pin fixture newline bug, and an initial transport regression; corrective commits are included. Latest-head CI is not yet verified.
