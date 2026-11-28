# PostgreSQL scale benchmark

The opt-in test uses a PostgreSQL 16 database named `brain_benchmark` on a loopback interface. It refuses other database names, non-loopback hosts and connection override query parameters. Use only a newly created disposable database; the explicit confirmation is mandatory.

```sh
export BRAIN_BENCH_POSTGRES_DSN='postgres://postgres:LOCAL_TEST_PASSWORD@127.0.0.1:5432/brain_benchmark?sslmode=disable'
export BRAIN_BENCH_ALLOW_DISPOSABLE=yes
go test -count=1 -timeout=55m -run '^TestPostgresScaleBenchmark$' -v ./tests/database
```

The manual `database-scale` Actions workflow provisions a fresh local PostgreSQL service and retains the actual test output. Each scale creates randomly named roles and a project schema and cleans those objects up afterward. Do not point the benchmark at production.

For 1,000, 100,000 and 1,000,000 fixture records, each successful run logs a `BRAIN_DATABASE_SCALE_RESULT` JSON record containing:

- setup duration (not counted as API throughput);
- 200 connection acquisition samples, 200 indexed list transactions and 200 insert transactions, with p50/p95/p99 and operations per second;
- a version race with eight concurrent writers, requiring one winner and seven conflicts;
- outbox capture-to-acknowledgment lag and drain throughput (storage leases only, not client delivery);
- Go allocation delta, final heap size, pool wait count and total wait duration;
- the actual indexed query plan from EXPLAIN ANALYZE with buffers.

Measurements use the trusted storage and command execution path with a test-only grant callback, not an end-to-end HTTP or function benchmark. The Go allocation delta is process-wide, not a peak memory measurement. Outbox lag is sampled after acknowledgment on the same host and includes time spent building the backlog. CPU usage, server memory, representative concurrency throughput, indexed versus unindexed comparisons, and cold/warm function overhead remain separate pending measurements.

No PostgreSQL scale results have been collected in the current development environment. The harness and actual measurements must pass before any performance release gate is closed.
