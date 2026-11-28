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
