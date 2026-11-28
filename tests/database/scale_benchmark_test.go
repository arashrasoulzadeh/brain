package database_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

// TestPostgresScaleBenchmark is opt-in and never uses BRAIN_TEST_POSTGRES_DSN.
// It requires a disposable local database specifically named brain_benchmark.
func TestPostgresScaleBenchmark(t *testing.T) {
	dsn := os.Getenv("BRAIN_BENCH_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set BRAIN_BENCH_POSTGRES_DSN for a disposable local scale run")
	}
	if os.Getenv("BRAIN_BENCH_ALLOW_DISPOSABLE") != "yes" {
		t.Fatal("explicit disposable database confirmation required")
	}
	u, err := scaleURL(dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1000, 100000, 1000000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			runScaleBenchmark(t, u, size)
		})
	}
}

func runScaleBenchmark(t *testing.T, u *url.URL, size int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	config := database.PoolConfig{MaxOpen: 4, MaxIdle: 4, MaxLifetime: 5 * time.Minute, IdleTimeout: time.Minute}
	admin, err := database.OpenPool(ctx, u.String(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var dbName string
	if err := admin.QueryRowContext(ctx, "SELECT current_database()").Scan(&dbName); err != nil || dbName != "brain_benchmark" {
		t.Fatal("benchmark connected to an unexpected database")
	}
	var entropy [12]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(entropy[:])
	projectID, login := "bench_"+suffix, "bench_login_"+suffix
	quotedLogin, _ := database.QuoteIdentifier(login)
	ns, err := database.Names(projectID)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := database.QuoteIdentifier(ns.Schema)
	if _, err := admin.ExecContext(ctx, "CREATE ROLE "+quotedLogin+" LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+suffix+"'"); err != nil {
		t.Fatal("could not create isolated benchmark role")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Error("benchmark schema cleanup failed")
		}
		for _, name := range []string{ns.Runtime, ns.Writer, ns.Owner, login} {
			role, _ := database.QuoteIdentifier(name)
			if _, err := admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+role); err != nil {
				t.Error("benchmark role cleanup failed")
			}
		}
	}()
	if err := database.Provision(ctx, admin, projectID, login); err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{
		Name: "items",
		Columns: []database.ColumnDefinition{
			{Name: "rank", Type: "integer"},
			{Name: "name", Type: "string"},
		},
		Indexes: []database.IndexDefinition{{Name: "items_rank_id_idx", Columns: []string{"rank", "id"}}},
	}); err != nil {
		t.Fatal(err)
	}
	table := schema + `."items"`
	seedStart := time.Now()
	// Seed setup is not API throughput. Keep native constraints and capture
	// triggers enabled so the historical journal grows with the fixture.
	if _, err := admin.ExecContext(ctx, "INSERT INTO "+table+" (rank,name) SELECT g, 'fixture' FROM generate_series(1,$1::integer) AS g", size); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "ANALYZE "+table); err != nil {
		t.Fatal(err)
	}
	seedDuration := time.Since(seedStart)
	var recordID string
	if err := admin.QueryRowContext(ctx, "SELECT id::text FROM "+table+" WHERE rank=1").Scan(&recordID); err != nil {
		t.Fatal(err)
	}
	runtimeURL := *u
	runtimeURL.User = url.UserPassword(login, suffix)
	pool, err := database.OpenPool(ctx, runtimeURL.String(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	actor := "operator:benchmark"
	caller := project.WithCaller(ctx, projectID, actor)
	allow := func() error { return nil } // trusted isolated storage benchmark, not HTTP/broker
	run := func(kind, payload string) (json.RawMessage, error) {
		command, err := database.DecodeCommand(kind, []byte(payload))
		if err != nil {
			return nil, err
		}
		var response json.RawMessage
		err = store.WithinProject(caller, !command.IsWrite(), func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			response, err = command.Execute(ctx, tx, ns, actor)
			return err
		}, allow)
		return response, err
	}
	const samples = 200
	measure := func(work func(int) error) scaleSummary {
		t.Helper()
		durations := make([]time.Duration, 0, samples)
		start := time.Now()
		for i := 0; i < samples; i++ {
			operationStart := time.Now()
			if err := work(i); err != nil {
				t.Fatal(err)
			}
			durations = append(durations, time.Since(operationStart))
		}
		return scaleMetrics(durations, time.Since(start))
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	acquire := measure(func(_ int) error {
		conn, err := pool.Conn(ctx)
		if err != nil {
			return err
		}
		return conn.Close()
	})
	list := measure(func(i int) error {
		payload := fmt.Sprintf(`{"table":"items","columns":["id","rank"],"filters":[{"column":"rank","operator":"gte","value":%d}],"order_by":[{"column":"rank","direction":"asc"}],"limit":25}`, 1+i*(size/samples))
		_, err := run("records.list", payload)
		return err
	})
	// Capture new writes as pending only inside this disposable benchmark.
	if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	writes := measure(func(i int) error {
		_, err := run("records.insert", fmt.Sprintf(`{"table":"items","fields":{"name":"bench","rank":%d},"idempotency_key":"bench-insert-%d"}`, size+i+1, i))
		return err
	})
	// Concurrent writers share the same initial version; only one may commit.
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := run("records.update", fmt.Sprintf(`{"table":"items","id":%q,"version":"1","fields":{"name":"updated"},"idempotency_key":"race-%d"}`, recordID, i))
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	winners, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, database.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if winners != 1 || conflicts != 7 {
		t.Fatalf("invalid concurrent write result: %d winners, %d conflicts", winners, conflicts)
	}
	var version int
	if err := admin.QueryRowContext(ctx, "SELECT _brain_version FROM "+table+" WHERE id=$1", recordID).Scan(&version); err != nil || version != 2 {
		t.Fatal("version race did not preserve the committed version")
	}
	var plan []byte
	err = store.WithinProject(caller, true, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
		meta, err := database.Inspect(ctx, tx, ns, "items")
		if err != nil {
			return err
		}
		statement, err := database.BuildSelect(ns, meta.Relation().Relation, database.Select{
			Columns: []string{"id", "rank"},
			Filters: []database.Predicate{{Column: "rank", Operator: "gte", Value: size / 2}},
			OrderBy: []database.Sort{{Column: "rank", Direction: "asc"}},
			Limit:   25,
		})
		if err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+statement.SQL, statement.Args...).Scan(&plan)
	}, allow)
	if err != nil {
		t.Fatal(err)
	}
	delivery := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
	var lag []time.Duration
	drainStart := time.Now()
	for {
		events, err := store.ClaimChanges(delivery, 50, time.Minute, allow)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) == 0 {
			break
		}
		for _, event := range events {
			if err := store.FinishChange(delivery, event.Sequence, event.Token, database.DeliveryOutcome{Status: "delivered"}, allow); err != nil {
				t.Fatal(err)
			}
			lag = append(lag, time.Since(event.OccurredAt))
		}
	}
	if len(lag) != samples+1 {
		t.Fatalf("expected %d captured writes, got %d", samples+1, len(lag))
	}
	outbox := scaleMetrics(lag, time.Since(drainStart))
	runtime.ReadMemStats(&after)
	stats := pool.Stats()
	report := map[string]interface{}{
		"fixture_rows": size, "seed_ms": float64(seedDuration) / float64(time.Millisecond),
		"connection_acquire": acquire, "list_transaction": list, "insert_transaction": writes,
		"outbox_claim_ack_lag": outbox, "concurrent_winners": winners, "concurrent_conflicts": conflicts,
		"go_allocated_bytes_delta": after.TotalAlloc - before.TotalAlloc,
		"go_heap_bytes_after":      after.HeapAlloc,
		"pool_wait_count":          stats.WaitCount,
		"pool_wait_ms":             float64(stats.WaitDuration) / float64(time.Millisecond),
		"pool_max_open":            stats.MaxOpenConnections,
		"go_version":               runtime.Version(),
		"gomaxprocs":               runtime.GOMAXPROCS(0),
		"query_plan":               json.RawMessage(plan),
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("BRAIN_DATABASE_SCALE_RESULT %s", encoded)
}
