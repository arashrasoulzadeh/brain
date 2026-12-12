package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"brain/internal/project"
)

const (
	FunctionTriggerPrincipal = "system:function-trigger"
	MaxTriggerRecursionDepth = 2
	MaxTriggerFanout         = 16
	MaxProjectFunctionJobs   = 1000
	MaxFunctionJobAttempts   = 3
	MaxTriggerFilterColumns  = 8
)

var (
	ErrTriggerConfig       = errors.New("invalid function trigger or schedule configuration")
	ErrTriggerCapacity     = errors.New("project function job queue capacity exhausted")
	ErrRecursionDepthLimit = errors.New("function trigger recursion depth limit exceeded")
)

// UTCCron is a bounded 5-field UTC cron schedule (minute hour dom month dow).
type UTCCron struct {
	Minute [60]bool
	Hour   [24]bool
	DOM    [32]bool
	Month  [13]bool
	DOW    [7]bool
}

func parseCronField(field string, minVal, maxVal int, allowSunday7 bool) ([]int, error) {
	if field == "" || len(field) > 64 {
		return nil, ErrTriggerConfig
	}
	var values []int
	seen := map[int]bool{}
	for _, part := range strings.Split(field, ",") {
		if part == "" {
			return nil, ErrTriggerConfig
		}
		rangeExpr, stepStr, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepStr)
			if err != nil || n < 1 || n > maxVal {
				return nil, ErrTriggerConfig
			}
			step = n
		}
		var start, end int
		if rangeExpr == "*" {
			start, end = minVal, maxVal
		} else if a, b, isRange := strings.Cut(rangeExpr, "-"); isRange {
			var err1, err2 error
			start, err1 = strconv.Atoi(a)
			end, err2 = strconv.Atoi(b)
			if err1 != nil || err2 != nil {
				return nil, ErrTriggerConfig
			}
			if allowSunday7 && end == 7 {
				end = 6
			}
			if start < minVal || end > maxVal || start > end {
				return nil, ErrTriggerConfig
			}
		} else {
			n, err := strconv.Atoi(rangeExpr)
			if err != nil {
				return nil, ErrTriggerConfig
			}
			if allowSunday7 && n == 7 {
				n = 0
			}
			if n < minVal || n > maxVal {
				return nil, ErrTriggerConfig
			}
			start = n
			if hasStep {
				end = maxVal
			} else {
				end = n
			}
		}
		for v := start; v <= end; v += step {
			val := v
			if allowSunday7 && val == 7 {
				val = 0
			}
			if !seen[val] {
				seen[val] = true
				values = append(values, val)
			}
		}
	}
	if len(values) == 0 {
		return nil, ErrTriggerConfig
	}
	return values, nil
}

// ParseUTCCron validates and parses a 5-field UTC cron expression.
func ParseUTCCron(expr string) (UTCCron, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return UTCCron{}, ErrTriggerConfig
	}
	var c UTCCron
	mins, err := parseCronField(fields[0], 0, 59, false)
	if err != nil {
		return UTCCron{}, err
	}
	for _, v := range mins {
		c.Minute[v] = true
	}
	hrs, err := parseCronField(fields[1], 0, 23, false)
	if err != nil {
		return UTCCron{}, err
	}
	for _, v := range hrs {
		c.Hour[v] = true
	}
	doms, err := parseCronField(fields[2], 1, 31, false)
	if err != nil {
		return UTCCron{}, err
	}
	for _, v := range doms {
		c.DOM[v] = true
	}
	months, err := parseCronField(fields[3], 1, 12, false)
	if err != nil {
		return UTCCron{}, err
	}
	for _, v := range months {
		c.Month[v] = true
	}
	dows, err := parseCronField(fields[4], 0, 6, true)
	if err != nil {
		return UTCCron{}, err
	}
	for _, v := range dows {
		c.DOW[v] = true
	}
	return c, nil
}

// NextAfter returns the earliest UTC minute strictly after t matching the cron expression.
func (c UTCCron) NextAfter(t time.Time) (time.Time, error) {
	cur := t.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := cur.AddDate(4, 0, 0)
	for cur.Before(limit) {
		if !c.Month[int(cur.Month())] {
			cur = time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.DOM[cur.Day()] || !c.DOW[int(cur.Weekday())] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.Hour[cur.Hour()] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, time.UTC)
			continue
		}
		if !c.Minute[cur.Minute()] {
			cur = cur.Add(time.Minute)
			continue
		}
		return cur, nil
	}
	return time.Time{}, ErrTriggerConfig
}

type DurableFunctionPublication struct {
	FunctionName   string    `json:"function_name"`
	Version        int       `json:"version"`
	SourceCode     string    `json:"source_code"`
	Method         string    `json:"method"`
	Digest         string    `json:"digest"`
	DatabaseGrants string    `json:"database_grants,omitempty"`
	Active         bool      `json:"active"`
	PublishedAt    time.Time `json:"published_at,omitempty"`
}

type FunctionSchedule struct {
	ScheduleID       string    `json:"schedule_id"`
	FunctionName     string    `json:"function_name"`
	PublishedVersion int       `json:"published_version"`
	CronExpr         string    `json:"cron_expr"`
	Enabled          bool      `json:"enabled"`
	NextRunAt        time.Time `json:"next_run_at"`
	LastRunAt        time.Time `json:"last_run_at,omitempty"`
}

type RecordChangeTrigger struct {
	TriggerID        string         `json:"trigger_id"`
	TableName        string         `json:"table_name"`
	Operations       []string       `json:"operations"`
	Filter           map[string]any `json:"filter,omitempty"`
	FunctionName     string         `json:"function_name"`
	PublishedVersion int            `json:"published_version"`
	Enabled          bool           `json:"enabled"`
	MaxFanout        int            `json:"max_fanout"`
}

type FunctionJob struct {
	JobID            string          `json:"job_id"`
	IdempotencyKey   string          `json:"idempotency_key"`
	TriggerKind      string          `json:"trigger_kind"`
	TriggerID        string          `json:"trigger_id"`
	FunctionName     string          `json:"function_name"`
	PublishedVersion int             `json:"published_version"`
	Payload          json.RawMessage `json:"payload"`
	RecursionDepth   int             `json:"recursion_depth"`
	State            string          `json:"state"`
	Attempts         int             `json:"attempts"`
	LeaseToken       string          `json:"lease_token,omitempty"`
	LeaseUntil       time.Time       `json:"lease_until,omitempty"`
	FailureCode      string          `json:"failure_code,omitempty"`
	FinishedAt       time.Time       `json:"finished_at,omitempty"`
}

type FunctionJobReclaimResult struct {
	CompletedDeleted int64 `json:"completed_deleted"`
}

func functionTriggerPlan(ns Namespace) ([]string, error) {
	pubs, err := qualifiedRelation(ns, "_brain_function_publications")
	if err != nil {
		return nil, err
	}
	scheds, err := qualifiedRelation(ns, "_brain_function_schedules")
	if err != nil {
		return nil, err
	}
	triggers, err := qualifiedRelation(ns, "_brain_record_triggers")
	if err != nil {
		return nil, err
	}
	jobs, err := qualifiedRelation(ns, "_brain_function_jobs")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	writer, err := QuoteIdentifier(ns.Writer)
	if err != nil {
		return nil, err
	}
	policyCond := `pg_catalog.current_setting('brain.actor_id',true) IN ('` + FunctionTriggerPrincipal + `','` + DeliveryPrincipal + `')`
	plan := []string{
		"CREATE TABLE IF NOT EXISTS " + pubs + ` (
 function_name TEXT NOT NULL CHECK (function_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 version INTEGER NOT NULL CHECK (version > 0),
 source_code TEXT NOT NULL CHECK (octet_length(source_code) BETWEEN 1 AND 262144),
 method TEXT NOT NULL CHECK (method IN ('GET','POST','PUT','PATCH','DELETE','TRIGGER','WORKFLOW')),
 digest TEXT NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
 database_grants TEXT NOT NULL DEFAULT '',
 active BOOLEAN NOT NULL DEFAULT false,
 published_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
 PRIMARY KEY (function_name, version))`,
		"CREATE TABLE IF NOT EXISTS " + scheds + ` (
 schedule_id TEXT PRIMARY KEY CHECK (schedule_id ~ '^[A-Za-z0-9_-]{1,64}$'),
 function_name TEXT NOT NULL CHECK (function_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 published_version INTEGER NOT NULL CHECK (published_version > 0),
 cron_expr TEXT NOT NULL CHECK (length(cron_expr) BETWEEN 9 AND 128),
 enabled BOOLEAN NOT NULL DEFAULT true,
 next_run_at TIMESTAMPTZ NOT NULL,
 last_run_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"CREATE INDEX IF NOT EXISTS _brain_function_schedules_due ON " + scheds + ` (next_run_at, schedule_id) WHERE enabled`,
		"CREATE TABLE IF NOT EXISTS " + triggers + ` (
 trigger_id TEXT PRIMARY KEY CHECK (trigger_id ~ '^[A-Za-z0-9_-]{1,64}$'),
 table_name TEXT NOT NULL CHECK (length(table_name) BETWEEN 1 AND 63),
 operations TEXT[] NOT NULL CHECK (cardinality(operations) BETWEEN 1 AND 3),
 filter_json JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(filter_json)='object' AND octet_length(filter_json::text)<=4096),
 function_name TEXT NOT NULL CHECK (function_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 published_version INTEGER NOT NULL CHECK (published_version > 0),
 enabled BOOLEAN NOT NULL DEFAULT true,
 max_fanout INTEGER NOT NULL DEFAULT 16 CHECK (max_fanout BETWEEN 1 AND 16),
 created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"CREATE INDEX IF NOT EXISTS _brain_record_triggers_table ON " + triggers + ` (table_name, trigger_id) WHERE enabled`,
		"CREATE TABLE IF NOT EXISTS " + jobs + ` (
 job_id TEXT PRIMARY KEY CHECK (job_id ~ '^[0-9a-f-]{16,64}$'),
 idempotency_key TEXT NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 1 AND 160),
 trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('schedule','record_change','workflow')),
 trigger_id TEXT NOT NULL CHECK (length(trigger_id) BETWEEN 1 AND 64),
 function_name TEXT NOT NULL CHECK (function_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 published_version INTEGER NOT NULL CHECK (published_version > 0),
 payload_json JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload_json)='object' AND octet_length(payload_json::text)<=65536),
 recursion_depth INTEGER NOT NULL DEFAULT 0 CHECK (recursion_depth BETWEEN 0 AND 2),
 state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','leased','completed','dead')),
 attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
 lease_token UUID,
 lease_until TIMESTAMPTZ,
 due_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
 finished_at TIMESTAMPTZ,
 failure_code TEXT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
 CHECK ((state='leased' AND lease_token IS NOT NULL AND lease_until IS NOT NULL) OR (state<>'leased' AND lease_token IS NULL AND lease_until IS NULL)))`,
		"CREATE INDEX IF NOT EXISTS _brain_function_jobs_due ON " + jobs + ` (due_at, job_id) WHERE state IN ('pending','leased')`,
	}
	for _, rel := range []string{pubs, scheds, triggers, jobs} {
		plan = append(plan,
			"ALTER TABLE "+rel+" ENABLE ROW LEVEL SECURITY",
			"ALTER TABLE "+rel+" FORCE ROW LEVEL SECURITY",
			"DROP POLICY IF EXISTS _brain_function_trigger_host ON "+rel,
			"CREATE POLICY _brain_function_trigger_host ON "+rel+" TO "+runtime+" USING ("+policyCond+") WITH CHECK ("+policyCond+")",
			"REVOKE ALL ON "+rel+" FROM PUBLIC, "+runtime+", "+writer,
			"GRANT SELECT, INSERT, UPDATE, DELETE ON "+rel+" TO "+runtime,
		)
	}
	return plan, nil
}

func functionTriggerContext(ctx context.Context) bool {
	caller, ok := project.CallerFromContext(ctx)
	return ok && (caller.ActorID == FunctionTriggerPrincipal || caller.ActorID == DeliveryPrincipal)
}

func validateRecordTriggerFilter(filter map[string]any) ([]byte, error) {
	if len(filter) > MaxTriggerFilterColumns {
		return nil, ErrTriggerConfig
	}
	for col, val := range filter {
		if strings.HasPrefix(col, "_brain_") {
			return nil, ErrTriggerConfig
		}
		if _, err := QuoteIdentifier(col); err != nil {
			return nil, ErrTriggerConfig
		}
		if val != nil && !validScalar(val) {
			return nil, ErrTriggerConfig
		}
	}
	if len(filter) == 0 {
		return []byte("{}"), nil
	}
	raw, err := json.Marshal(filter)
	if err != nil || len(raw) > 4096 {
		return nil, ErrTriggerConfig
	}
	return raw, nil
}

// UpsertFunctionPublication persists an immutable pinned published function
// version in PostgreSQL for multi-host trigger/workflow execution and legacy migration.
func (s *Store) UpsertFunctionPublication(ctx context.Context, pub DurableFunctionPublication, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(pub.FunctionName) ||
		pub.Version < 1 || pub.SourceCode == "" || len(pub.SourceCode) > 262144 || !validFingerprint(pub.Digest) {
		return ErrTriggerConfig
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_function_publications")
		if err != nil {
			return err
		}
		var existingDigest string
		err = tx.QueryRowContext(ctx, "SELECT digest FROM "+table+" WHERE function_name=$1 AND version=$2", pub.FunctionName, pub.Version).Scan(&existingDigest)
		if err == nil {
			if existingDigest != pub.Digest {
				return ErrConflict
			}
			if pub.Active {
				if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET active=(version=$2) WHERE function_name=$1", pub.FunctionName, pub.Version); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if pub.Active {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET active=false WHERE function_name=$1", pub.FunctionName); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO `+table+` (function_name,version,source_code,method,digest,database_grants,active)
 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			pub.FunctionName, pub.Version, pub.SourceCode, pub.Method, pub.Digest, pub.DatabaseGrants, pub.Active)
		return err
	}, guard)
}

func (s *Store) GetPinnedFunctionPublication(ctx context.Context, functionName string, version int, guard func() error) (DurableFunctionPublication, error) {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(functionName) || version < 1 {
		return DurableFunctionPublication{}, ErrTriggerConfig
	}
	var out DurableFunctionPublication
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_function_publications")
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT function_name,version,source_code,method,digest,database_grants,active,published_at
 FROM `+table+` WHERE function_name=$1 AND version=$2`, functionName, version).
			Scan(&out.FunctionName, &out.Version, &out.SourceCode, &out.Method, &out.Digest, &out.DatabaseGrants, &out.Active, &out.PublishedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		return err
	}, guard)
	if err != nil {
		return DurableFunctionPublication{}, err
	}
	return out, nil
}

// UpsertFunctionSchedule creates or updates a durable UTC cron schedule pinned
// to a specific published function version.
func (s *Store) UpsertFunctionSchedule(ctx context.Context, sched FunctionSchedule, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(sched.ScheduleID) ||
		!keyPattern.MatchString(sched.FunctionName) || sched.PublishedVersion < 1 {
		return ErrTriggerConfig
	}
	cron, err := ParseUTCCron(sched.CronExpr)
	if err != nil {
		return err
	}
	nextRun := sched.NextRunAt.UTC()
	if nextRun.IsZero() {
		nextRun, err = cron.NextAfter(time.Now().UTC())
		if err != nil {
			return err
		}
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_function_schedules")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO `+table+` (schedule_id,function_name,published_version,cron_expr,enabled,next_run_at)
 VALUES ($1,$2,$3,$4,$5,$6)
 ON CONFLICT (schedule_id) DO UPDATE SET
 function_name=EXCLUDED.function_name,
 published_version=EXCLUDED.published_version,
 cron_expr=EXCLUDED.cron_expr,
 enabled=EXCLUDED.enabled,
 next_run_at=EXCLUDED.next_run_at`,
			sched.ScheduleID, sched.FunctionName, sched.PublishedVersion, strings.TrimSpace(sched.CronExpr), sched.Enabled, nextRun)
		return err
	}, guard)
}

// ClaimDueFunctionSchedules claims enabled due UTC schedules across independent
// hosts using FOR UPDATE SKIP LOCKED, enqueues one idempotent latest-missed job
// per schedule, and advances next_run_at atomically in the same transaction.
func (s *Store) ClaimDueFunctionSchedules(ctx context.Context, limit int, now time.Time, guard func() error) ([]FunctionJob, error) {
	if !functionTriggerContext(ctx) || guard == nil || limit < 1 || limit > 32 {
		return nil, ErrTriggerConfig
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var enqueued []FunctionJob
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		scheds, err := qualifiedRelation(ns, "_brain_function_schedules")
		if err != nil {
			return err
		}
		jobs, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT schedule_id, function_name, published_version, cron_expr, next_run_at
 FROM `+scheds+` WHERE enabled AND next_run_at <= $1 ORDER BY next_run_at ASC, schedule_id ASC LIMIT $2 FOR UPDATE SKIP LOCKED`, now, limit)
		if err != nil {
			return err
		}
		var due []FunctionSchedule
		for rows.Next() {
			var item FunctionSchedule
			if err := rows.Scan(&item.ScheduleID, &item.FunctionName, &item.PublishedVersion, &item.CronExpr, &item.NextRunAt); err != nil {
				rows.Close()
				return err
			}
			due = append(due, item)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, item := range due {
			cron, err := ParseUTCCron(item.CronExpr)
			if err != nil {
				return err
			}
			nextRun, err := cron.NextAfter(now)
			if err != nil {
				return err
			}
			jobID, err := newBulkRecordID()
			if err != nil {
				return err
			}
			// Latest-missed catch-up coalesces missed windows into one job bound to the scheduled slot.
			idemKey := fmt.Sprintf("schedule:%s:%d", item.ScheduleID, item.NextRunAt.UTC().Unix())
			payload, _ := json.Marshal(map[string]any{
				"schedule_id":  item.ScheduleID,
				"scheduled_at": item.NextRunAt.UTC().Format(time.RFC3339),
				"triggered_at": now.Format(time.RFC3339),
			})
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+jobs+" WHERE state IN ('pending','leased')").Scan(&count); err != nil {
				return err
			}
			if count >= MaxProjectFunctionJobs {
				return ErrTriggerCapacity
			}
			var insertedID string
			err = tx.QueryRowContext(ctx, `INSERT INTO `+jobs+`
 (job_id,idempotency_key,trigger_kind,trigger_id,function_name,published_version,payload_json,recursion_depth,state,due_at)
 VALUES ($1,$2,'schedule',$3,$4,$5,$6::jsonb,0,'pending',$7)
 ON CONFLICT (idempotency_key) DO NOTHING RETURNING job_id`,
				jobID, idemKey, item.ScheduleID, item.FunctionName, item.PublishedVersion, string(payload), now).Scan(&insertedID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE "+scheds+" SET last_run_at=$1, next_run_at=$2 WHERE schedule_id=$3", now, nextRun, item.ScheduleID); err != nil {
				return err
			}
			if insertedID != "" {
				enqueued = append(enqueued, FunctionJob{
					JobID: insertedID, IdempotencyKey: idemKey, TriggerKind: "schedule", TriggerID: item.ScheduleID,
					FunctionName: item.FunctionName, PublishedVersion: item.PublishedVersion, Payload: payload, State: "pending",
				})
			}
		}
		return nil
	}, guard)
	if err != nil {
		return nil, err
	}
	return enqueued, nil
}

// UpsertRecordTrigger registers a durable filtered record-change trigger bound
// to a pinned published function version.
func (s *Store) UpsertRecordTrigger(ctx context.Context, trg RecordChangeTrigger, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(trg.TriggerID) ||
		!keyPattern.MatchString(trg.FunctionName) || trg.PublishedVersion < 1 || strings.HasPrefix(trg.TableName, "_brain_") {
		return ErrTriggerConfig
	}
	if _, err := QuoteIdentifier(trg.TableName); err != nil {
		return ErrTriggerConfig
	}
	if len(trg.Operations) == 0 || len(trg.Operations) > 3 {
		return ErrTriggerConfig
	}
	ops := make([]string, 0, len(trg.Operations))
	for _, op := range trg.Operations {
		u := strings.ToUpper(strings.TrimSpace(op))
		if u != "INSERT" && u != "UPDATE" && u != "DELETE" {
			return ErrTriggerConfig
		}
		if !slices.Contains(ops, u) {
			ops = append(ops, u)
		}
	}
	filterJSON, err := validateRecordTriggerFilter(trg.Filter)
	if err != nil {
		return err
	}
	fanout := trg.MaxFanout
	if fanout <= 0 {
		fanout = MaxTriggerFanout
	}
	if fanout > MaxTriggerFanout {
		return ErrTriggerConfig
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_record_triggers")
		if err != nil {
			return err
		}
		pgOps := "{" + strings.Join(ops, ",") + "}"
		_, err = tx.ExecContext(ctx, `INSERT INTO `+table+`
 (trigger_id,table_name,operations,filter_json,function_name,published_version,enabled,max_fanout)
 VALUES ($1,$2,$3::text[],$4::jsonb,$5,$6,$7,$8)
 ON CONFLICT (trigger_id) DO UPDATE SET
 table_name=EXCLUDED.table_name,
 operations=EXCLUDED.operations,
 filter_json=EXCLUDED.filter_json,
 function_name=EXCLUDED.function_name,
 published_version=EXCLUDED.published_version,
 enabled=EXCLUDED.enabled,
 max_fanout=EXCLUDED.max_fanout`,
			trg.TriggerID, trg.TableName, pgOps, string(filterJSON), trg.FunctionName, trg.PublishedVersion, trg.Enabled, fanout)
		return err
	}, guard)
}

func matchesTriggerFilter(filter map[string]any, rowFields map[string]any) bool {
	if len(filter) == 0 {
		return true
	}
	if len(rowFields) == 0 {
		return false
	}
	for k, want := range filter {
		got, ok := rowFields[k]
		if !ok {
			return false
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return false
		}
	}
	return true
}

// MatchAndEnqueueRecordTriggers evaluates enabled filtered record-change triggers
// for one committed outbox event inside tx. When event.AsyncSource is true (an
// asynchronous trigger/workflow write), trigger fanout is suppressed to prevent
// recursion while watches/subscriptions still receive invalidations.
func MatchAndEnqueueRecordTriggers(ctx context.Context, tx *sql.Tx, ns Namespace, event ChangeLease) (int, error) {
	if !functionTriggerContext(ctx) || tx == nil {
		return 0, ErrScopeRequired
	}
	if event.AsyncSource {
		return 0, nil
	}
	triggersTbl, err := qualifiedRelation(ns, "_brain_record_triggers")
	if err != nil {
		return 0, err
	}
	jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT trigger_id, filter_json::text, function_name, published_version, max_fanout
 FROM `+triggersTbl+` WHERE enabled AND table_name=$1 AND $2 = ANY(operations) ORDER BY trigger_id ASC LIMIT $3`,
		event.Table, strings.ToUpper(event.Operation), MaxTriggerFanout)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		id, fn, filterRaw string
		ver, maxFanout    int
	}
	var cands []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.filterRaw, &c.fn, &c.ver, &c.maxFanout); err != nil {
			rows.Close()
			return 0, err
		}
		cands = append(cands, c)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(cands) == 0 {
		return 0, nil
	}
	var rowFields map[string]any
	if len(event.TriggerFields) > 0 {
		_ = json.Unmarshal(event.TriggerFields, &rowFields)
	}
	enqueued := 0
	for _, c := range cands {
		if enqueued >= MaxTriggerFanout {
			break
		}
		var filter map[string]any
		if json.Unmarshal([]byte(c.filterRaw), &filter) != nil {
			continue
		}
		if !matchesTriggerFilter(filter, rowFields) {
			continue
		}
		var activeCount int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+jobsTbl+" WHERE state IN ('pending','leased')").Scan(&activeCount); err != nil {
			return 0, err
		}
		if activeCount >= MaxProjectFunctionJobs {
			return enqueued, ErrTriggerCapacity
		}
		jobID, err := newBulkRecordID()
		if err != nil {
			return 0, err
		}
		idemKey := fmt.Sprintf("record:%s:%d", c.id, event.Sequence)
		payload, _ := json.Marshal(map[string]any{
			"trigger_id":     c.id,
			"table":          event.Table,
			"operation":      event.Operation,
			"record_id":      event.RecordID,
			"record_version": event.RecordVersion,
			"sequence":       event.Sequence,
			"fields":         rowFields,
		})
		res, err := tx.ExecContext(ctx, `INSERT INTO `+jobsTbl+`
 (job_id,idempotency_key,trigger_kind,trigger_id,function_name,published_version,payload_json,recursion_depth,state)
 VALUES ($1,$2,'record_change',$3,$4,$5,$6::jsonb,1,'pending')
 ON CONFLICT (idempotency_key) DO NOTHING`,
			jobID, idemKey, c.id, c.fn, c.ver, string(payload))
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			enqueued++
		}
	}
	return enqueued, nil
}

// EnqueueFunctionJob directly enqueues a bounded durable function job (e.g., from a workflow).
func (s *Store) EnqueueFunctionJob(ctx context.Context, job FunctionJob, guard func() error) (string, error) {
	if !functionTriggerContext(ctx) || guard == nil || job.IdempotencyKey == "" || len(job.IdempotencyKey) > 160 ||
		!keyPattern.MatchString(job.FunctionName) || job.PublishedVersion < 1 || job.TriggerID == "" {
		return "", ErrTriggerConfig
	}
	if job.RecursionDepth < 0 || job.RecursionDepth > MaxTriggerRecursionDepth {
		return "", ErrRecursionDepthLimit
	}
	payload := job.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) || len(payload) > 65536 {
		return "", ErrTriggerConfig
	}
	jobID := job.JobID
	if jobID == "" {
		var err error
		jobID, err = newBulkRecordID()
		if err != nil {
			return "", err
		}
	}
	var returnedID string
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+jobsTbl+" WHERE state IN ('pending','leased')").Scan(&count); err != nil {
			return err
		}
		if count >= MaxProjectFunctionJobs {
			return ErrTriggerCapacity
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO `+jobsTbl+`
 (job_id,idempotency_key,trigger_kind,trigger_id,function_name,published_version,payload_json,recursion_depth,state)
 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,'pending')
 ON CONFLICT (idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key
 RETURNING job_id`,
			jobID, job.IdempotencyKey, job.TriggerKind, job.TriggerID, job.FunctionName, job.PublishedVersion, string(payload), job.RecursionDepth).Scan(&returnedID)
		return err
	}, guard)
	if err != nil {
		return "", err
	}
	return returnedID, nil
}

// ClaimFunctionJobs claims due pending or expired-lease jobs using FOR UPDATE
// SKIP LOCKED, automatically dead-lettering expired final attempts.
func (s *Store) ClaimFunctionJobs(ctx context.Context, limit int, leaseTTL time.Duration, guard func() error) ([]FunctionJob, error) {
	if !functionTriggerContext(ctx) || guard == nil || limit < 1 || limit > 32 || leaseTTL < time.Second || leaseTTL > 5*time.Minute {
		return nil, ErrTriggerConfig
	}
	token, err := newBulkRecordID()
	if err != nil {
		return nil, err
	}
	var claimed []FunctionJob
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		// Dead-letter expired final attempts before claiming new work.
		if _, err := tx.ExecContext(ctx, `WITH expired AS (
 SELECT job_id FROM `+jobsTbl+`
 WHERE state='leased' AND attempts >= $1 AND lease_until <= pg_catalog.clock_timestamp()
 ORDER BY lease_until ASC, job_id ASC LIMIT $2 FOR UPDATE SKIP LOCKED
) UPDATE `+jobsTbl+` j SET state='dead', lease_token=NULL, lease_until=NULL, finished_at=pg_catalog.clock_timestamp(), failure_code='timeout'
 FROM expired e WHERE j.job_id=e.job_id`, MaxFunctionJobAttempts, limit); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `WITH due AS (
 SELECT job_id FROM `+jobsTbl+`
 WHERE attempts < $1 AND (
   (state='pending' AND due_at <= pg_catalog.clock_timestamp()) OR
   (state='leased' AND lease_until <= pg_catalog.clock_timestamp())
 ) ORDER BY due_at ASC, job_id ASC LIMIT $2 FOR UPDATE SKIP LOCKED
), leased AS (
 UPDATE `+jobsTbl+` j SET state='leased', attempts=j.attempts+1,
   lease_token=$3::uuid, lease_until=pg_catalog.clock_timestamp()+($4::bigint*interval '1 millisecond')
 FROM due WHERE j.job_id=due.job_id
 RETURNING j.job_id, j.idempotency_key, j.trigger_kind, j.trigger_id, j.function_name, j.published_version, j.payload_json::text, j.recursion_depth, j.state, j.attempts, j.lease_token::text, j.lease_until
) SELECT job_id, idempotency_key, trigger_kind, trigger_id, function_name, published_version, payload_json, recursion_depth, state, attempts, lease_token, lease_until
 FROM leased ORDER BY job_id ASC`, MaxFunctionJobAttempts, limit, token, leaseTTL.Milliseconds())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j FunctionJob
			var payloadText string
			if err := rows.Scan(&j.JobID, &j.IdempotencyKey, &j.TriggerKind, &j.TriggerID, &j.FunctionName, &j.PublishedVersion, &payloadText, &j.RecursionDepth, &j.State, &j.Attempts, &j.LeaseToken, &j.LeaseUntil); err != nil {
				return err
			}
			j.Payload = json.RawMessage(payloadText)
			claimed = append(claimed, j)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (s *Store) RenewFunctionJob(ctx context.Context, jobID, leaseToken string, leaseTTL time.Duration, guard func() error) (time.Time, error) {
	if !functionTriggerContext(ctx) || guard == nil || jobID == "" || !uuidPattern.MatchString(leaseToken) || leaseTTL < time.Second || leaseTTL > 5*time.Minute {
		return time.Time{}, ErrTriggerConfig
	}
	var until, deadline time.Time
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		// Acquire the row lock before sampling the original lease lifetime.
		var locked string
		err = tx.QueryRowContext(ctx, `SELECT job_id FROM `+jobsTbl+`
 WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp() FOR UPDATE`, jobID, leaseToken).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		deadline, err = functionJobLeaseDeadline(ctx, tx, jobsTbl, jobID, leaseToken)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `UPDATE `+jobsTbl+`
 SET lease_until=GREATEST(lease_until, pg_catalog.clock_timestamp()+($3::bigint*interval '1 millisecond'))
 WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp()
 RETURNING lease_until`, jobID, leaseToken, leaseTTL.Milliseconds()).Scan(&until)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		return err
	}, func() error {
		if err := guard(); err != nil {
			return err
		}
		// A tentative extension cannot authorize itself after expiry.
		if !time.Now().Before(deadline) {
			return ErrDeliveryLease
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return until, nil
}

func (s *Store) FinishFunctionJob(ctx context.Context, jobID, leaseToken string, outcome DeliveryOutcome, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || jobID == "" || !uuidPattern.MatchString(leaseToken) {
		return ErrTriggerConfig
	}
	if err := validateDeliveryOutcome(outcome); err != nil {
		return err
	}
	var deadline time.Time
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		var attempts int
		err = tx.QueryRowContext(ctx, `SELECT attempts FROM `+jobsTbl+`
 WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp() FOR UPDATE`,
			jobID, leaseToken).Scan(&attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryLease
		}
		if err != nil {
			return err
		}
		deadline, err = functionJobLeaseDeadline(ctx, tx, jobsTbl, jobID, leaseToken)
		if err != nil {
			return err
		}
		predicate := ` WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased' AND lease_until > pg_catalog.clock_timestamp()`
		var result sql.Result
		switch outcome.Status {
		case "delivered":
			result, err = tx.ExecContext(ctx, `UPDATE `+jobsTbl+` SET state='completed', lease_token=NULL, lease_until=NULL, finished_at=pg_catalog.clock_timestamp(), failure_code=NULL`+predicate, jobID, leaseToken)
		case "dead":
			result, err = tx.ExecContext(ctx, `UPDATE `+jobsTbl+` SET state='dead', lease_token=NULL, lease_until=NULL, finished_at=pg_catalog.clock_timestamp(), failure_code=$3`+predicate, jobID, leaseToken, outcome.Code)
		case "retry":
			if attempts >= MaxFunctionJobAttempts {
				result, err = tx.ExecContext(ctx, `UPDATE `+jobsTbl+` SET state='dead', lease_token=NULL, lease_until=NULL, finished_at=pg_catalog.clock_timestamp(), failure_code=$3`+predicate, jobID, leaseToken, outcome.Code)
			} else {
				backoffSec := attempts * 5
				result, err = tx.ExecContext(ctx, `UPDATE `+jobsTbl+` SET state='pending', lease_token=NULL, lease_until=NULL, failure_code=$3, due_at=pg_catalog.clock_timestamp()+($4::bigint*interval '1 second')`+predicate, jobID, leaseToken, outcome.Code, backoffSec)
			}
		}
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrDeliveryLease
		}
		return nil
	}, func() error {
		if err := guard(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return ErrDeliveryLease
		}
		return nil
	})
}

// functionJobLeaseDeadline samples database time after the caller locks the job.
func functionJobLeaseDeadline(ctx context.Context, tx *sql.Tx, jobsTbl, jobID, leaseToken string) (time.Time, error) {
	started := time.Now()
	var micros int64
	err := tx.QueryRowContext(ctx, `SELECT (EXTRACT(EPOCH FROM (lease_until-pg_catalog.clock_timestamp()))*1000000)::bigint FROM `+jobsTbl+`
 WHERE job_id=$1 AND lease_token=$2::uuid AND state='leased'`, jobID, leaseToken).Scan(&micros)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrDeliveryLease
	}
	if err != nil {
		return time.Time{}, err
	}
	deadline := started.Add(time.Duration(micros) * time.Microsecond)
	if micros <= 0 || !time.Now().Before(deadline) {
		return time.Time{}, ErrDeliveryLease
	}
	return deadline, nil
}

func (s *Store) ListDeadLetterFunctionJobs(ctx context.Context, limit int, guard func() error) ([]FunctionJob, error) {
	if !functionTriggerContext(ctx) || guard == nil || limit < 1 || limit > 100 {
		return nil, ErrTriggerConfig
	}
	var out []FunctionJob
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT job_id, idempotency_key, trigger_kind, trigger_id, function_name, published_version, payload_json::text, recursion_depth, state, attempts, COALESCE(failure_code,''), finished_at
 FROM `+jobsTbl+` WHERE state='dead' ORDER BY finished_at ASC NULLS LAST, job_id ASC LIMIT $1`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j FunctionJob
			var payloadText string
			var finished sql.NullTime
			if err := rows.Scan(&j.JobID, &j.IdempotencyKey, &j.TriggerKind, &j.TriggerID, &j.FunctionName, &j.PublishedVersion, &payloadText, &j.RecursionDepth, &j.State, &j.Attempts, &j.FailureCode, &finished); err != nil {
				return err
			}
			j.Payload = json.RawMessage(payloadText)
			if finished.Valid {
				j.FinishedAt = finished.Time.UTC()
			}
			out = append(out, j)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) RequeueDeadLetterFunctionJob(ctx context.Context, jobID string, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || jobID == "" {
		return ErrTriggerConfig
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE `+jobsTbl+`
 SET state='pending', attempts=0, lease_token=NULL, lease_until=NULL, failure_code=NULL, finished_at=NULL, due_at=pg_catalog.clock_timestamp()
 WHERE job_id=$1 AND state='dead'`, jobID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			return ErrConflict
		}
		return nil
	}, guard)
}

func (s *Store) ReclaimFunctionJobs(ctx context.Context, retentionDays, limit int, guard func() error) (FunctionJobReclaimResult, error) {
	if !functionTriggerContext(ctx) || guard == nil || retentionDays < 1 || retentionDays > 365 || limit < 1 || limit > 1000 {
		return FunctionJobReclaimResult{}, ErrTriggerConfig
	}
	var out FunctionJobReclaimResult
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		jobsTbl, err := qualifiedRelation(ns, "_brain_function_jobs")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `WITH doomed AS (
 SELECT job_id FROM `+jobsTbl+`
 WHERE state='completed' AND finished_at < pg_catalog.clock_timestamp() - ($1::bigint * interval '1 day')
 ORDER BY finished_at ASC LIMIT $2
) DELETE FROM `+jobsTbl+` j USING doomed d WHERE j.job_id=d.job_id`, retentionDays, limit)
		if err != nil {
			return err
		}
		out.CompletedDeleted, _ = res.RowsAffected()
		return nil
	}, guard)
	if err != nil {
		return FunctionJobReclaimResult{}, err
	}
	return out, nil
}
