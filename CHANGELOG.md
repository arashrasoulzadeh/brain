# Changelog

Automatically generated from commits on main.

## Unreleased
- `71bcceef` — 2026-11-29 15:59:10 +0330 — Merge pull request #92 from arashrasoulzadeh/feat/postgres-observation-handoff-storage
  Files: 
- `84cb3263` — 2026-11-29 15:58:54 +0330 — Merge pull request #91 from arashrasoulzadeh/fix/postgres-delivery-lease-renewal
  Files: 
- `0d0fcdd1` — 2026-11-29 15:56:00 +0330 — test(database): cover concurrent receipt replay and queue capacity
  Files: tests/database/observation_handoff_postgres_test.go
- `c8a1b8e6` — 2026-11-29 15:54:56 +0330 — feat(database): add observation storage to existing project provisioning
  Files: internal/database/provision.go
- `a60a951e` — 2026-11-29 15:54:48 +0330 — feat(database): atomically admit project observation handoffs and fanout
  Files: internal/database/observation_handoff.go
- `e25d4833` — 2026-11-29 15:54:12 +0330 — feat(database): provision isolated host observation queue tables
  Files: internal/database/observation_queue_schema.go
- `ef065c0f` — 2026-11-29 15:53:55 +0330 — test(database): exercise shared handoff in the native PostgreSQL fixture
  Files: tests/database/scoped_capture_postgres_test.go
- `fb520350` — 2026-11-29 15:53:48 +0330 — test(database): specify atomic shared observation handoff and project isolation
  Files: tests/database/observation_handoff_postgres_test.go
- `a3f36e01` — 2026-11-29 15:50:26 +0330 — test(database): contend for outbox claims from independent host pools
  Files: tests/database/postgres_test.go
- `9bb789a4` — 2026-11-29 15:49:39 +0330 — fix(database): fence delivery dispatch with just-in-time lease renewal
  Files: internal/database/delivery_runner.go
- `3b762ddc` — 2026-11-29 15:49:27 +0330 — test(database): require just-in-time renewal before delivery dispatch
  Files: tests/database/delivery_runner_test.go
- `5af0624c` — 2026-11-29 12:19:03 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `1aecd108` — 2026-11-29 15:45:39 +0330 — feat(database): renew live PostgreSQL delivery leases with fencing
  Files: internal/database/outbox_renewal.go
- `1d646d3c` — 2026-11-29 15:45:17 +0330 — test(database): exercise cross-host renewal and expired lease fencing
  Files: tests/database/postgres_test.go
- `01d442d8` — 2026-11-29 15:41:26 +0330 — Merge pull request #90 from arashrasoulzadeh/fix/measure-real-postgres-coverage
  Files: 
- `60ce1aad` — 2026-11-29 15:41:21 +0330 — Merge pull request #89 from arashrasoulzadeh/fix/manifest-worker-raw-frame-bound
  Files: 
- `2ae731eb` — 2026-11-29 15:41:17 +0330 — Merge pull request #88 from arashrasoulzadeh/fix/subscription-ticket-lifetime-validation
  Files: 
- `171adc93` — 2026-11-29 15:41:05 +0330 — Merge pull request #87 from arashrasoulzadeh/fix/durable-observation-queue-identity
  Files: tests/plugin/durable_host_observation_test.go
- `a3b194c1` — 2026-11-29 15:41:00 +0330 — Merge pull request #86 from arashrasoulzadeh/fix/observation-event-schema-integrity
  Files: 
- `3de9919c` — 2026-11-29 15:40:55 +0330 — Merge pull request #85 from arashrasoulzadeh/fix/observation-source-commit-revocation
  Files: 
- `edd11a5e` — 2026-11-29 15:40:47 +0330 — Merge pull request #84 from arashrasoulzadeh/fix/documentation-heading-ci
  Files: 
- `b0a731cc` — 2026-11-29 15:23:29 +0330 — fix(ci): preserve exact shell selector and unique coverage jobs
  Files: .github/workflows/coverage.yml
- `279870bb` — 2026-11-29 15:23:00 +0330 — docs(quality): document real PostgreSQL coverage evidence
  Files: docs/quality.md
- `898506f7` — 2026-11-29 15:22:57 +0330 — ci(coverage): measure real PostgreSQL integration statements with explicit PASS gates
  Files: .github/workflows/coverage.yml
- `0f6cc0ac` — 2026-11-29 15:21:06 +0330 — fix(worker): check original UTF-8 frame size before parsing
  Files: scripts/typescript-worker.mjs
- `34e3a785` — 2026-11-29 15:21:03 +0330 — test(worker): enforce original UTF-8 request byte boundary and recovery
  Files: tests/plugin/manifest-worker-frame-limit.test.ts
- `8242a6e9` — 2026-11-29 15:20:23 +0330 — fix(subscriptions): reject invalid ticket lifetime and stored identity
  Files: plugins/subscriptions/routes.ts
- `8726432e` — 2026-11-29 15:20:21 +0330 — fix(subscriptions): reject invalid ticket lifetime and stored identity
  Files: plugins/subscriptions/authorization.ts
- `3ca9ae10` — 2026-11-29 15:20:04 +0330 — test(subscriptions): reject nonfinite and mismatched ticket credentials
  Files: tests/subscriptions/subscriptions.test.ts
- `d85319d4` — 2026-11-29 15:19:10 +0330 — fix(observations): bind queued envelopes to persisted row identity
  Files: internal/plugin/observation_storage.go
- `f9b485a0` — 2026-11-29 15:18:51 +0330 — test(observations): reject inconsistent durable queue identity and retry state
  Files: tests/plugin/durable_host_observation_test.go
- `21a4dd72` — 2026-11-29 15:18:03 +0330 — fix(observations): validate durable handoff fields before canonicalizing
  Files: internal/plugin/observation_handoff.go
- `48119ccd` — 2026-11-29 15:18:00 +0330 — fix(observations): reject ambiguous event object fields
  Files: internal/plugin/observations.go
- `728c22d9` — 2026-11-29 15:17:37 +0330 — test(observations): reject duplicate keys before durable handoff canonicalization
  Files: tests/plugin/durable_host_observation_test.go
- `1272f102` — 2026-11-29 15:17:35 +0330 — test(observations): reject ambiguous duplicate worker event keys
  Files: tests/plugin/observations_test.go
- `f5bdf0fb` — 2026-11-29 15:16:09 +0330 — fix(observations): bind source authorization to observer effect commit
  Files: internal/plugin/registry_workers.go
- `7035845b` — 2026-11-29 15:16:07 +0330 — fix(observations): bind source authorization to observer effect commit
  Files: internal/plugin/observation_queue.go
- `1e5bb4a4` — 2026-11-29 15:16:03 +0330 — fix(observations): bind source authorization to observer effect commit
  Files: internal/plugin/worker.go
- `f80456a5` — 2026-11-29 15:15:47 +0330 — test(observations): reject effects after in-flight publisher grant revocation
  Files: tests/plugin/observation_queue_test.go
- `b25ec8c3` — 2026-11-29 15:14:29 +0330 — fix(browser): select exact developer guide heading anchor
  Files: tests/browser/documentation.test.mjs
- `38e7adbd` — 2026-11-29 11:03:22 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `0b92e3d1` — 2026-11-29 14:31:03 +0330 — Merge pull request #83 from arashrasoulzadeh/fix/atomic-analytics-outbox-conflict
  Files: 
- `e1f5cd70` — 2026-11-29 14:30:58 +0330 — Merge pull request #82 from arashrasoulzadeh/fix/synapse-credential-lease-bound-host-calls
  Files: 
- `c9ef242c` — 2026-11-29 14:30:53 +0330 — Merge pull request #81 from arashrasoulzadeh/fix/critical-outbox-claim-fencing
  Files: 
- `f97e8270` — 2026-11-29 14:13:21 +0330 — fix(analytics): fence cross-host stale effects in atomic outbox transaction
  Files: internal/plugin/legacy_storage_adapter.go
- `16965435` — 2026-11-29 14:13:19 +0330 — refactor(storage): share exact persisted state snapshot for fenced updates
  Files: internal/plugin/sqlite_storage.go
- `94c4a860` — 2026-11-29 14:12:44 +0330 — test(analytics): reproduce stale cross-host effect and outbox conflict
  Files: tests/plugin/observation_queue_test.go
- `44f6b237` — 2026-11-29 14:09:00 +0330 — fix(synapse): bind mTLS credential lifetime to dispatched work
  Files: internal/synapse/grpc_server.go
- `9480e7d8` — 2026-11-29 14:08:58 +0330 — fix(synapse): revoke nested call contexts when leases terminate
  Files: internal/synapse/host_calls.go
- `13e2a480` — 2026-11-29 14:08:56 +0330 — fix(synapse): cap assignment deadlines at worker credential expiry
  Files: internal/synapse/session.go
