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
	"brain/internal/project"
)

func seedDatabaseModelCommand(args []string) error {
	if len(args) != 7 || args[6] != "--confirm" {
		return errors.New("usage: brain database-migration-model-seed PROJECT POLICY_REVISION PLUGIN VERSION MODEL --confirm")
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
		return errors.New("legacy model source unavailable")
	}
	defer source.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 30*time.Second)
	if err != nil {
		return err
	}
	registry := plugin.NewRegistry(1)
	if _, err := registerDiscoveredPlugins(registry); err != nil {
		return errors.New("host plugin catalog unavailable")
	}
	result, err := registry.SeedLegacyDeclaredModel(project.WithCaller(ctx, args[1], "operator:offline-migration"), source, store, args[2], args[3], args[4], args[5], ctx.Err)
	if err != nil {
		return errors.New("model seed rejected or not confirmed; inspect restricted diagnostics; source retained")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
