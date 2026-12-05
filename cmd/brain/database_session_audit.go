package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"brain/internal/database"
)

// The migration dispatcher requires offline confirmation and a validated
// project ID. The audit is independent of the legacy SQLite project store.
func reviewDatabaseSessionAuditCommand(args []string) error {
	if len(args) != 4 {
		return errors.New("usage: brain database-migration-session-audit PROJECT AFTER LIMIT")
	}
	after, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil || after < 0 {
		return errors.New("invalid session audit cursor")
	}
	limit, err := strconv.Atoi(args[3])
	if err != nil || limit < 1 || limit > 100 {
		return errors.New("invalid session audit limit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_MIGRATION_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	page, err := database.ReviewProjectSessionAudit(ctx, pool, args[1], after, limit)
	if err != nil {
		return errors.New("session audit unavailable; inspect restricted diagnostics")
	}
	return json.NewEncoder(os.Stdout).Encode(page)
}
