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
func reviewDatabasePolicyAuditCommand(args []string) error {
	if len(args) != 4 {
		return errors.New("usage: brain database-migration-policy-audit PROJECT AFTER LIMIT")
	}
	after, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil || after < 0 {
		return errors.New("invalid policy audit cursor")
	}
	limit, err := strconv.Atoi(args[3])
	if err != nil || limit < 1 || limit > 100 {
		return errors.New("invalid policy audit limit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_MIGRATION_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	page, err := database.ReviewProjectPolicyAudit(ctx, pool, args[1], after, limit)
	if err != nil {
		return errors.New("policy audit unavailable; inspect restricted diagnostics")
	}
	return json.NewEncoder(os.Stdout).Encode(page)
}
