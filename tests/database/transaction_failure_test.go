package database_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

var errTransactionFault = errors.New("injected transaction failure")

type transactionFaultDriver struct {
	fail       string
	steps      []string
	checks     int
	rolledBack chan struct{}
}

func (d *transactionFaultDriver) step(name string) error {
	d.steps = append(d.steps, name)
	if d.fail == name {
		return errTransactionFault
	}
	return nil
}
func (d *transactionFaultDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d *transactionFaultDriver) Driver() driver.Driver                        { return d }
func (d *transactionFaultDriver) Open(string) (driver.Conn, error)             { return d, nil }
func (d *transactionFaultDriver) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *transactionFaultDriver) Close() error { return nil }
func (d *transactionFaultDriver) Begin() (driver.Tx, error) {
	return nil, errors.New("unexpected begin")
}
func (d *transactionFaultDriver) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	if err := d.step("begin"); err != nil {
		return nil, err
	}
	return d, nil
}
func (d *transactionFaultDriver) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	var name string
	switch {
	case strings.HasPrefix(query, "SET LOCAL ROLE "):
		name = "role"
	case strings.HasPrefix(query, "SET LOCAL search_path "):
		name = "search_path"
	case strings.Contains(query, "set_config('brain.actor_id'"):
		name = "settings"
	case strings.Contains(query, "pg_advisory_xact_lock_shared"):
		name = "lock"
	default:
		return nil, errors.New("unexpected SQL setup")
	}
	return driver.RowsAffected(0), d.step(name)
}
func (d *transactionFaultDriver) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	d.checks++
	name := "admission"
	if d.checks == 2 {
		name = "commit_scope"
	}
	if err := d.step(name); err != nil {
		return nil, err
	}
	return &transactionFaultRows{}, nil
}
func (d *transactionFaultDriver) Commit() error { return d.step("commit") }
func (d *transactionFaultDriver) Rollback() error {
	err := d.step("rollback")
	close(d.rolledBack)
	return err
}

type transactionFaultRows struct{ done bool }

func (*transactionFaultRows) Columns() []string { return []string{"safe"} }
func (*transactionFaultRows) Close() error      { return nil }
func (r *transactionFaultRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = true
	return nil
}

func TestProjectTransactionFailureBoundaries(t *testing.T) {
	sequence := []string{"begin", "role", "search_path", "settings", "lock", "admission", "work", "guard", "commit_scope", "commit"}
	for i, stage := range sequence {
		t.Run(stage, func(t *testing.T) {
			d := &transactionFaultDriver{fail: stage, rolledBack: make(chan struct{})}
			pool := sql.OpenDB(d)
			defer pool.Close()
			store, err := database.NewStore(pool, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			ctx := project.WithCaller(context.Background(), "alpha", "operator:fixture")
			err = store.WithinProject(ctx, false, func(context.Context, *sql.Tx, database.Namespace) error { return d.step("work") }, func() error { return d.step("guard") })
			want := errTransactionFault
			if stage == "admission" || stage == "commit_scope" {
				want = database.ErrUnsafeRole
			}
			if !errors.Is(err, want) {
				t.Fatalf("error = %v, want %v", err, want)
			}
			steps := append([]string(nil), sequence[:i+1]...)
			if stage != "begin" && stage != "commit" {
				steps = append(steps, "rollback")
			}
			if !reflect.DeepEqual(d.steps, steps) {
				t.Fatalf("steps = %v, want %v", d.steps, steps)
			}
		})
	}
}

func TestProjectTransactionCancellationSkipsCommitGuard(t *testing.T) {
	for _, duringGuard := range []bool{false, true} {
		name := "work"
		if duringGuard {
			name = "guard"
		}
		t.Run(name, func(t *testing.T) {
			d := &transactionFaultDriver{rolledBack: make(chan struct{})}
			pool := sql.OpenDB(d)
			defer pool.Close()
			store, err := database.NewStore(pool, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(project.WithCaller(context.Background(), "alpha", "operator:fixture"))
			defer cancel()
			guards := 0
			err = store.WithinProject(ctx, false, func(context.Context, *sql.Tx, database.Namespace) error {
				if !duringGuard {
					cancel()
				}
				return nil
			}, func() error {
				guards++
				if duringGuard {
					cancel()
				}
				return nil
			})
			wantGuards := 0
			if duringGuard {
				wantGuards = 1
			}
			if !errors.Is(err, context.Canceled) || guards != wantGuards {
				t.Fatalf("cancelled transaction: guards=%d err=%v", guards, err)
			}
			select {
			case <-d.rolledBack:
			case <-time.After(time.Second):
				t.Fatal("cancelled transaction did not roll back")
			}
			if d.checks != 1 {
				t.Fatalf("cancelled transaction reached final scope check: %d", d.checks)
			}
		})
	}
}
