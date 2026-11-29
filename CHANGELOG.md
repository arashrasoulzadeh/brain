# Changelog

Automatically generated from commits on main.

## Unreleased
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
- `703e580f` — 2026-11-29 14:08:13 +0330 — test(synapse): fence real mTLS assignments by authenticated certificate expiry
  Files: tests/synapse/grpc_nested_test.go
- `5fa8f291` — 2026-11-29 14:08:10 +0330 — test(synapse): allow controlled certificate expiry in TLS fixtures
  Files: tests/synapse/tls_test.go
- `c4898e2d` — 2026-11-29 14:07:48 +0330 — test(synapse): require immediate revocation of nested host call contexts
  Files: tests/synapse/host_calls_test.go
- `1a17b4ec` — 2026-11-29 14:04:45 +0330 — fix(database): fence expired outbox claims at commit authorization
  Files: internal/database/outbox.go
- `aee3f8a6` — 2026-11-29 14:04:29 +0330 — test(database): reject claims expired during commit authorization
  Files: tests/database/scoped_capture_postgres_test.go
- `7b1d159c` — 2026-11-29 10:30:49 +0000 — docs: update changelog [skip ci]
  Files: CHANGELOG.md
- `b0dceff0` — 2026-11-29 13:58:02 +0330 — Merge pull request #80 from arashrasoulzadeh/fix/legacy-snapshot-validation
  Files: 
- `cbfdfdfd` — 2026-11-29 13:57:57 +0330 — Merge pull request #79 from arashrasoulzadeh/fix/database-lease-expiry-fence
  Files: 
- `aebe865c` — 2026-11-29 13:57:29 +0330 — Merge pull request #78 from arashrasoulzadeh/fix/auth-session-cancellation
  Files: 
- `3b8cc388` — 2026-11-29 13:57:25 +0330 — Merge pull request #77 from arashrasoulzadeh/test/database-handoff-recovery
  Files: 
- `5b58eddc` — 2026-11-29 13:02:27 +0330 — fix(database): validate bounded legacy snapshot objects and replay
  Files: internal/database/import.go,tests/database/import_test.go tests/database/legacy_snapshot_postgres_test.go,tests/database/postgres_test.go
- `b2c937f1` — 2026-11-29 12:58:49 +0330 — fix(database): recheck delivery lease at acknowledgment commit
  Files: internal/database/outbox.go,tests/database/scoped_capture_postgres_test.go
- `98ee7f9b` — 2026-11-29 12:53:32 +0330 — fix(database): fence expired change leases after authorization
  Files: internal/database/change_handoff.go,internal/database/change_invalidation.go internal/database/outbox.go,tests/database/scoped_capture_postgres_test.go
- `4cce5a4c` — 2026-11-29 12:36:01 +0330 — fix(auth): preserve request cancellation across identity resolution
  Files: internal/admin/functions.go,internal/plugin/user_session.go internal/plugin/websocket_gateway.go
