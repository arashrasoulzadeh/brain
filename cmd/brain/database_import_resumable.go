package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"brain/internal/database"
)

func resumableImportCommand(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: brain database-import-inventory PROJECT [AFTER] | database-import-resumable PROJECT SOURCE TARGET MAPPING_FILE")
	}
	if _, err := database.Names(args[1]); err != nil {
		return err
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
		return errors.New("legacy source unavailable")
	}
	defer source.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var active bool
	if err := source.QueryRowContext(ctx, "SELECT active FROM projects WHERE id=?", args[1]).Scan(&active); err != nil || !active {
		return errors.New("active project required")
	}
	if args[0] == "database-import-inventory" {
		if len(args) > 3 {
			return errors.New("usage: brain database-import-inventory PROJECT [AFTER]")
		}
		after := ""
		if len(args) == 3 {
			after = args[2]
		}
		page, err := database.LegacyInventory(ctx, source, args[1], after, 100)
		if err != nil {
			return errors.New("legacy inventory unavailable")
		}
		return json.NewEncoder(os.Stdout).Encode(page)
	}
	if len(args) != 5 || os.Getenv("BRAIN_DATABASE_IMPORT_OFFLINE") != "1" {
		return errors.New("offline import required: stop legacy writers, verify backups and set BRAIN_DATABASE_IMPORT_OFFLINE=1")
	}
	file, err := os.Open(args[4])
	if err != nil {
		return errors.New("mapping file unavailable")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 128*1024+1))
	if err != nil || len(data) > 128*1024 {
		return errors.New("invalid mapping file")
	}
	var mapping database.ImportMapping
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&mapping) != nil || decoder.Decode(new(interface{})) != io.EOF {
		return errors.New("invalid mapping file")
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
	result, err := database.ImportLegacyResumable(ctx, source, store, args[1], args[2], args[3], mapping, func(progress database.ImportProgress) error {
		fmt.Fprintf(os.Stderr, "committed or verified %d records\n", progress.NextIndex)
		return ctx.Err()
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "last committed checkpoint: %d records; source retained; target may remain suspended\n", result.NextIndex)
		return errors.New("resumable import stopped; inspect restricted diagnostics and resume the identical frozen source/mapping")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
