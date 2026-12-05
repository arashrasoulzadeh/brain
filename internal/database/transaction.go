package database

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"brain/internal/project"
)

var (
	ErrUnavailable = errors.New("relational storage unavailable")
	ErrUnsafeRole  = errors.New("unsafe database runtime role")
)

type Store struct {
	pool    *sql.DB
	timeout time.Duration
}

// NewStore accepts a host-owned PostgreSQL pool. The driver and connection
// credentials are configured by the host, never by plugin input.
func NewStore(pool *sql.DB, timeout time.Duration) (*Store, error) {
	if pool == nil || timeout < time.Millisecond || timeout > 30*time.Second {
		return nil, ErrUnavailable
	}
	return &Store{pool: pool, timeout: timeout}, nil
}

// WithinProject is for trusted host code only. Callers must authorize the
// operation through the broker before entering, and recheck at commit.
// Never expose this callback or its SQL executor directly to a plugin.
func (s *Store) WithinProject(ctx context.Context, readOnly bool, work func(context.Context, *sql.Tx, Namespace) error, authorizeCommit func() error) error {
	return s.withinProject(ctx, sql.TxOptions{ReadOnly: readOnly}, work, authorizeCommit)
}

func (s *Store) withinProject(ctx context.Context, options sql.TxOptions, work func(context.Context, *sql.Tx, Namespace) error, authorizeCommit func() error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID == "" {
		return ErrScopeRequired
	}
	names, err := Names(caller.ProjectID)
	if err != nil {
		return err
	}
	if s == nil || s.pool == nil || work == nil || authorizeCommit == nil {
		return ErrUnavailable
	}
	pin, pinned := ctx.Value(projectPolicyContextKey{}).(projectPolicyPin)
	if pinned {
		if pin.caller != caller {
			return ErrScopeRequired
		}
		// A policy row lock requires a read-write transaction. Only
		// trusted host compilers can use this context, never raw worker SQL.
		options.ReadOnly = false
		options.Isolation = sql.LevelReadCommitted
	}
	session, sessionPinned := ctx.Value(projectSessionContextKey{}).(ProjectSessionBinding)
	if sessionPinned {
		if !pinned || caller.ProjectID != session.ProjectID || caller.ActorID != session.ActorID() {
			return ErrScopeRequired
		}
		options.ReadOnly = false
		options.Isolation = sql.LevelReadCommitted
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	tx, err := s.pool.BeginTx(ctx, &options)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	role, err := QuoteIdentifier(names.Runtime)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+role); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path = pg_catalog"); err != nil {
		return err
	}
	milliseconds := strconv.FormatInt(s.timeout.Milliseconds(), 10)
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.set_config('statement_timeout', $1, true),
pg_catalog.set_config('lock_timeout', $1, true),
pg_catalog.set_config('brain.project_id', $2, true),
pg_catalog.set_config('brain.actor_id', $3, true),
pg_catalog.set_config('brain.server_read_table', '', true),
pg_catalog.set_config('brain.server_read_id', '', true),
pg_catalog.set_config('brain.server_read_generation', '', true),
pg_catalog.set_config('brain.server_write_operation', '', true),
pg_catalog.set_config('brain.credential_receipt_id', '', true),
pg_catalog.set_config('brain.model_plugin', '', true),
pg_catalog.set_config('brain.model_name', '', true),
pg_catalog.set_config('brain.async_function_origin', '', true)`, milliseconds, caller.ProjectID, caller.ActorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_catalog.pg_advisory_xact_lock_shared(pg_catalog.hashtextextended($1, 0))`, names.Schema); err != nil {
		return err
	}
	if err := validateRuntimeScope(ctx, tx, names); err != nil {
		return err
	}
	var policyGuard func() error
	if pinned {
		policyGuard, err = pin.lock(ctx, tx, names)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	var sessionGuard func() error
	if sessionPinned {
		sessionGuard, err = lockPinnedProjectSession(ctx, tx, names, session)
		if err != nil {
			return err
		}
	}
	if err := work(ctx, tx, names); err != nil {
		return err
	}
	// Do not consume commit authority for work whose transaction has ended.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := authorizeCommit(); err != nil {
		return err
	}
	if policyGuard != nil {
		if err := policyGuard(); err != nil {
			return err
		}
	}
	if sessionGuard != nil {
		if err := sessionGuard(); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateRuntimeScope(ctx, tx, names); err != nil {
		return err
	}
	return tx.Commit()
}
