package database

import (
	"context"
	"database/sql"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

type PoolConfig struct {
	MaxOpen     int
	MaxIdle     int
	MaxLifetime time.Duration
	IdleTimeout time.Duration
}

// OpenPool establishes a host-owned PostgreSQL pool with explicit resource
// limits. The DSN must come from trusted deployment configuration.
func OpenPool(ctx context.Context, dsn string, config PoolConfig) (*sql.DB, error) {
	if ctx == nil || strings.TrimSpace(dsn) == "" || config.MaxOpen < 1 || config.MaxOpen > 128 ||
		config.MaxIdle < 0 || config.MaxIdle > config.MaxOpen || config.MaxLifetime <= 0 || config.IdleTimeout <= 0 {
		return nil, ErrUnavailable
	}
	pool, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, ErrUnavailable
	}
	pool.SetMaxOpenConns(config.MaxOpen)
	pool.SetMaxIdleConns(config.MaxIdle)
	pool.SetConnMaxLifetime(config.MaxLifetime)
	pool.SetConnMaxIdleTime(config.IdleTimeout)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, ErrUnavailable // Do not leak credentials or server details.
	}
	return pool, nil
}
