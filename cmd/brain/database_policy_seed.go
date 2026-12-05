package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
)

func seedDatabasePolicyCommand(args []string) error {
	if len(args) != 3 || args[2] != "--confirm" {
		return errors.New("usage: brain database-migration-policy-seed PROJECT --confirm")
	}
	path, err := filepath.Abs(os.Getenv("PROJECTS_FILE"))
	if err != nil || os.Getenv("PROJECTS_FILE") == "" {
		return errors.New("existing PROJECTS_FILE required")
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return errors.New("existing PROJECTS_FILE required")
	}
	sourceURL := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	source, err := sql.Open("sqlite", sourceURL.String())
	if err != nil {
		return errors.New("legacy policy source unavailable")
	}
	defer source.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	prepared, err := plugin.PrepareLegacyProjectPolicy(ctx, source, args[1])
	if err != nil {
		return errors.New("legacy policy missing, malformed, or exceeds migration limits")
	}
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 30*time.Second)
	if err != nil {
		return err
	}
	result, err := prepared.Seed(ctx, store, ctx.Err)
	if err != nil {
		return errors.New("policy seed rejected or not confirmed; inspect restricted diagnostics; source retained")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
