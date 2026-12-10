# Brain TODO

Single active checklist for backend, admin, clients and release. Only unfinished acceptance criteria belong here; completed work and verification evidence stay in Git history and CI. [Product plan](plan.md) · [Engineering rules](AGENTS.md) · [Historical phase guides](phases.md) · [Quality gates](docs/quality.md).

Work through the backend items in order unless the owner explicitly reprioritizes. Admin and client work required for backend acceptance may proceed alongside it; other admin/client release work follows the backend gates. Reuse existing implementations, manifests, contracts and storage/worker primitives. Keep each change focused, verify the affected behavior and commit directly to `main`; no pull requests unless requested. Remove a checkbox only after its remaining acceptance criteria are verified and pushed. Never weaken a quality or security gate to close a task.

## Backend

### Verification and hardening

Latest measured coverage run (December 10, 2026): [run 48515511655](https://github.com/arashrasoulzadeh/brain/actions/runs/48515511655), revision `91fb5ab`. Go: 19,774 / 24,677 statements (80.13%, 4,903 missing); TypeScript: 76.99% lines/statements, 91.07% branches, 88.53% functions. Both strict coverage gates remain failed; Flutter, Kotlin and browser integration coverage jobs passed. The ordinary test and database workflows at this revision passed. The full [database workflow 48516671775](https://github.com/arashrasoulzadeh/brain/actions/runs/48516671775) at `25dbf11` passed PostgreSQL, native function runtime and TypeScript, including terminal workflow approvals, completed-step replay and schedule/trigger CRUD. The later [database workflow 48517604267](https://github.com/arashrasoulzadeh/brain/actions/runs/48517604267) at `5411175` passed the migration identity, destructive migration and database health subtests, but failed watch revocation because the SHA-256 digest validation used character length as byte length. Corrected in `74d5408`; combined database verification is queued in [run 48524782039](https://github.com/arashrasoulzadeh/brain/actions/runs/48524782039). Router dual-credential/redirect and MCP exact-number response fixes have passing focused race tests using hash-matched source in isolated local harnesses; full cross-surface and coverage verification remains queued. No checklist item has been closed without complete acceptance evidence.

Previous measured coverage run (December 10, 2026): [run 48507945545](https://github.com/arashrasoulzadeh/brain/actions/runs/48507945545), code revision `140d030`. Go: 19,759 / 24,670 statements (80.09%, 4,911 missing); TypeScript: 76.99% lines/statements, 91.07% branches, 88.53% functions. Both strict coverage gates remain failed. The PostgreSQL coverage job explicitly passed the dead-letter and workflow request-identity replay regressions. The ordinary test and database workflows at `140d030` failed at the Go formatting gate; corrected in `c9fbf73`. The subsequent [database run 48515511662](https://github.com/arashrasoulzadeh/brain/actions/runs/48515511662) at `91fb5ab` passed PostgreSQL, native function runtime and TypeScript jobs, including workflow input and rollback changes. The [iOS keychain run 48507945609](https://github.com/arashrasoulzadeh/brain/actions/runs/48507945609) and Android keystore run at `140d030` passed. Final release-revision platform verification remains required. Subsequent approval, completed-step replay, schedule/trigger, watch, migration authorization, health and malformed-input changes through `173ee38` are pushed but their combined integration and coverage jobs are still queued. No checklist item is complete solely because its implementation was committed.

Previous verified coverage run (December 9, 2026): [run 48351964985](https://github.com/arashrasoulzadeh/brain/actions/runs/48351964985), code revision `d74ce7f`. Go: 19,691 / 24,664 statements (79.8%, 4,973 missing); TypeScript: 76.99% lines/statements, 91.07% branches, 88.53% functions. Both strict coverage gates remain failed; Kotlin, Flutter and browser integration coverage jobs passed. All six functions in `internal/router/remote.go` reached 100% statement coverage in the merged Go profile. Router `executeDatabaseAndWorkflowAdmin` reached 41.6%, `requireRecentOperatorAuth` 75.0%, `requireRelationalStore` 83.3%, `decodeStrictJSON` 66.7%, `mapDatabaseError` 33.3%, and `parseCredentialTTL` 80.0%. The real PostgreSQL [database run 48351964935](https://github.com/arashrasoulzadeh/brain/actions/runs/48351964935) passed the router credential lifecycle and all three `revoked_at_commit_issue`, `revoked_at_commit_rotate`, and `revoked_at_commit_revoke` regressions; the full test workflow also passed. The iOS simulator job was cancelled and its workflow failed; the historical cancellation was subsequently resolved on a later revision. New dead-letter inventory and workflow request-identity replay regressions are committed in `86b2ae0` and `140d030b`, and were subsequently verified in the PostgreSQL coverage job. TypeScript hotspots still include the Functions Studio creation view and root layout. Prior coverage measurements are historical; source inventory changed.

Previous verified coverage run (December 8, 2026): [run 48110446485](https://github.com/arashrasoulzadeh/brain/actions/runs/48110446485), code revision `c76ea45`. Go: 19,341 / 24,631 statements (78.5%, 5,290 missing); TypeScript: 76.99% lines/statements, 91.07% branches, 88.53% functions. Both strict coverage gates failed; Kotlin, Flutter and browser integration coverage jobs passed. Newly expanded Go measurement includes substantial router gaps (`executeDatabaseAndWorkflowAdmin` 0.5%, `requireRecentOperatorAuth`, `requireRelationalStore`, `mapDatabaseError` and `decodeRemoteError` 0%); prioritize real authorization, error and transport assertions rather than excluding code. TypeScript hotspots include the Functions Studio creation view (9.58% lines/statements) and root layout (0%). The older coverage numbers below are historical and not directly comparable because the measured source inventory has changed.

Previous complete comparable coverage report: [run 46872233406](https://github.com/arashrasoulzadeh/brain/actions/runs/46872233406), revision `f0d2fc2`. Go: 14,295 / 16,391 statements (2,096 missing). TypeScript: 86.20% lines/statements, 91.32% branches, 90.70% functions. These are historical measurements, not the current release's verified totals. Both coverage gates remain below 100%. Authentication service and matchmaking queue individually reached all four 100% metrics in [run 47520479590](https://github.com/arashrasoulzadeh/brain/actions/runs/47520479590), revision `a95791b`. Newer Go-only measurement: [run 46878595692](https://github.com/arashrasoulzadeh/brain/actions/runs/46878595692), revision `5988feb`, 14,314 / 16,391 statements (2,077 missing); its TypeScript measurement is still pending. The real PostgreSQL `TestPostgresNativeRecords/observation_handoff_storage/permanent_failure_rollback` and `ordered_claim_batch` subtests passed in the Go coverage job of [run 46861386686](https://github.com/arashrasoulzadeh/brain/actions/runs/46861386686). The native database [run 46872233355](https://github.com/arashrasoulzadeh/brain/actions/runs/46872233355) additionally passed operator command boundaries, outbox claim ordering and final-attempt rollback. The combined [database run 46870112446](https://github.com/arashrasoulzadeh/brain/actions/runs/46870112446), revision `e3947d0`, explicitly passed `TestDatabaseWatchPostgresHandoff`, `TestDatabasePublishedFunctionPostgres`, and packaged `TestDatabasePublishedFunctionRuntime`, as well as native record and ordered-claim regressions.

- [ ] Finish Go statement coverage to 100% using merged unit, CLI, production and real PostgreSQL profiles; close function transaction authorization, persisted permission/revision checks, failure paths and remaining host/command gaps using the actual uncovered blocks.
- [ ] Finish tooling coverage: backend relay, TypeScript worker, browser verification scripts, live admin integration and runtime API integration; keep real subprocess/transport assertions and verify all measured metrics per file.
- [ ] Finish admin TypeScript coverage: route wrappers/layout/template, file proxy and transfer controls, dialogs and settings, inventories/results, model panels, navigation, workspace views and remaining executable modules. Use the latest report to target uncovered paths; verify already-landed component tests rather than duplicating them.
- [ ] Close remaining race and security regression gaps and rerun all required lint, typecheck, unit, integration, coverage, browser, documentation and platform gates on one final release revision; retain 100% Go, TypeScript, Flutter and Kotlin thresholds and source inventory checks.
- [ ] Verify remaining real transport/multi-host database revocation, receipt reclaim and scoped replay cases.

### Database permission broker and distributed runtime

All items verified and completed (host-only server-credential batch/upsert/transaction execution, online recent-auth credential management, dedicated `POST /{project}/_server/database/{kind}` HTTP boundary, single-connection pool isolation across all principals, multi-host PostgreSQL observation handoff/drain/reclaim/dead-letter requeue, credential-bound `ExternalHTTPWorker`, Rooms-to-Analytics/Subscriptions isolation/schema/recursion checks, atomic declared-model N→N+1 version migration, dual-fenced effectful `host.call` with depth cap, sandboxed `AdminCustomView` iframe/bridge boundaries, and deployment-plugin scope/credential separation; verified on real PostgreSQL 16 in [database run 47580453806](https://github.com/arashrasoulzadeh/brain/actions/runs/47580453806), revision `63a31b58`).

### Database relationships and schema

All items verified and completed (composite constraints, restricted cascades with dependency/authorization/atomicity checks, authorized relationship traversal and relationship-aware owner writes with hidden-row inference protection, and restricted destructive/type-change migrations with recent operator authentication, backup prerequisites, exposure suspension, rollback, reviewed republishing, and durable audit).

### Realtime database watches

All items verified and completed (public/authenticated/owner WebSocket watches over the shared gateway with isolated subscription slots, subscribe-before-fetch ordering, bounded outbound queue, heartbeat and control-frame rate limits, `ack`/`renew`/`ping`/`unsubscribe` control frames, reconnect/resume + `resnapshot` recovery, cross-host `_brain_database_watches` store, and immediate session/account/policy revocation; verified on real PostgreSQL 16 in [database run 47580453806](https://github.com/arashrasoulzadeh/brain/actions/runs/47580453806), revision `63a31b58`).

### Durable functions and workflows

All items verified and completed (PostgreSQL `_brain_function_publications`, `_brain_function_schedules` UTC cron catch-up, `_brain_record_triggers` filtered change matching with async recursion suppression and active watch delivery, `_brain_function_jobs` lease-bound atomic DB effects + dead-letter/reclaim maintenance, `_brain_workflows`/`_brain_workflow_runs`/`_brain_workflow_steps`/`_brain_workflow_approvals` with distinct requester/approver enforcement and deterministic step-ledger replay, `functions.trigger`/`functions.workflow` host-call admission, and idempotent legacy `.local/function-drafts.json` migration; verified on real PostgreSQL 16 in [database run 47580453806](https://github.com/arashrasoulzadeh/brain/actions/runs/47580453806), revision `63a31b58`).

### Authenticated multiplayer

Reuse Auth, Matchmaking, Rooms, Arena, Games and PvP plugins and existing ticket, membership, game and socket primitives; keep operator-only mutations separate.

- [ ] Verify guest restoration/creation on first launch, ticket ownership and room membership bound to verified project users, scoped player queue/status/cancel, single-active-ticket quota and expiry in packaged runtime with real sessions.
- [ ] Complete project-wide capacity and retention limits; verify durable FIFO pairing, transactional peer session/grant revalidation, competing assignments and duplicate requests.
- [ ] Verify idempotent matched-room provisioning, transactional peer session/grant checks, configuration/lifecycle fencing, atomic membership creation, durable ticket compare-and-swap and terminal transition fencing (including the concurrency regression).
- [ ] Verify idempotent matched-room Arena startup, membership fences, authorized matched-player snapshot projections, input sequence recovery and terminal result reads.
- [ ] Verify durable Tic-Tac-Toe start/move/snapshot, atomic game completion with Arena results (including draws), durable completion observations, Analytics capture, bounded move history and authorized realtime snapshot delivery in packaged runtime.
- [ ] Verify browser reconnect with real sessions and complete native client reconnect/session recovery.
- [ ] Exercise two independent real clients from sign-in through automatic matchmaking to a completed arena and Tic-Tac-Toe game; cover cancellation, duplicate requests, competing assignments, disconnects, hidden state and permission revocation.

### Production identity, storage and delivery

- [ ] Verify production identity-provider configuration and rejection of test-only email/SMS delivery; fix demonstrated gaps in existing auth plugins.
- [ ] Exercise real private object storage, quota/reconciliation, authoritative room/match recovery and Eye delivery; fix demonstrated gaps using existing plugins.

## Admin

### Missing management features

- [ ] Finish PostgreSQL credential management UI with host-only secrets, scoped authorization, recent authentication and audited rotation/confirmation.
- [ ] Finish advanced migration and relationship/constraint management UI, including preview, exposure suspension, rollback and reviewed republishing; extend existing record/schema/policy screens only where needed.
- [ ] Finish scheduled/record-change trigger management and run status/approval controls using existing function/workflow contracts.
- [ ] Finish subscription management for authorized database watches, revocation and health.
- [ ] Finish database imports and health interfaces using existing backend operations.
- [ ] Extend manifest-driven inventory to alternative storage adapters and remaining plugins.
- [ ] Verify the complete PostgreSQL admin workspace against real PostgreSQL with audited confirmations and the shared design system.
- [ ] Verify remaining admin paths end to end in a packaged deployment, including cross-project isolation, permission revocation, lifecycle and custom view boundaries; complete screenshots and deployed visual verification.

## Clients

- [ ] Run shared versioned HTTP/socket fixtures on browser JS/TS, Flutter native/web and Android targets; verify lossless wire types, generated contracts, query/transaction/realtime parity, browser cookies/CSRF, invalidation during fetch and safe retries.
- [ ] Verify complete arena/Tic-Tac-Toe flows, hidden-state views, permission revocation and connection/deployment recovery across supported clients.
- [ ] Verify Flutter native system-browser callback, Flutter Web cookies and real platform secure credential storage; require iOS Keychain simulator/device evidence rather than memory-adapter tests alone.
- [ ] Complete Android production transport integration and verify App Link callback, background reconnect and expired access-token recovery using the coroutine-based Kotlin client.
- [ ] Verify Android refresh-credential storage on a physical device; do not repeat already-passing API 35 emulator instrumentation as an unfinished implementation task.
- [ ] Complete Zarvan transport-neutral protocol fixtures with a Dart consumer; document compatibility/error behavior and publish Kotlin/Android and Zarvan quickstarts. Update browser and Flutter quickstarts for the verified flows.

## Production readiness and release

- [ ] Rehearse legacy SQLite-to-PostgreSQL cutover using the existing resumable importer: frozen writers, malformed/duplicate/large inputs, interruption/resume, repeat imports, source/target checksums, rollback and verified backups. Retain originals until recovery is proven.
- [ ] Run the existing database-scale benchmark at 1K/100K/1M rows with reproducible hardware/configuration; publish throughput, p50/p95/p99, CPU, RSS, pool waits, plans, concurrency, version conflicts, outbox lag and subscription/function/SDK latency and artifacts. Do not treat test durations as capacity measurements.
- [ ] Measure mixed app/game workload on the reference 4-vCPU/8-GB profile, including eight-player rooms, latency/loss, tick and input-to-snapshot delays, compiler/runtime queues, CPU, RAM and traffic; publish a conservative capacity limit.
- [ ] Rehearse production-like provisioning, TLS, separate credentials, health, graceful shutdown, monitoring, migration and compatibility, digest-pinned multi-architecture GHCR release/Compose deployment and rollback.
- [ ] Verify release gating, coordinated PostgreSQL/object-version off-host backup/restore, alerting and recovery targets; record measured recovery time.
- [ ] Complete production security, integration and recovery acceptance on one release revision before enabling published database reads/writes, function writes, observation delivery, published subscriptions or native outbox delivery. Keep all existing default-denied gates in place until then.
- [ ] Retire legacy Tables only after verified migration, backup, rollback and release gates.
