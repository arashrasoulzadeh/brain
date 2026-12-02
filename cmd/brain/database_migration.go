package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func migrationCommand(args []string) error {
	if os.Getenv("BRAIN_DATABASE_MIGRATION_OFFLINE") != "1" {
		return errors.New("offline migration required: BRAIN_DATABASE_MIGRATION_OFFLINE=1; stop application traffic and verify backups first")
	}
	if len(args) < 2 {
		return errors.New("database migration project required")
	}
	projectID := args[1]
	if project.ValidateID(projectID) != nil {
		return errors.New("invalid project ID")
	}
	mode := strings.TrimPrefix(args[0], "database-migration-")
	switch mode {
	case "review":
		if len(args) != 3 {
			return errors.New("usage: brain database-migration-review PROJECT TABLE")
		}
	case "register":
		if len(args) != 4 {
			return errors.New("usage: brain database-migration-register PROJECT TABLE REVIEWED_FINGERPRINT")
		}
	case "preview", "dry-run", "apply":
		if len(args) != 3 {
			return errors.New("migration definition file required")
		}
	default:
		return errors.New("unknown database migration command")
	}
	projectsPath := os.Getenv("PROJECTS_FILE")
	if strings.TrimSpace(projectsPath) == "" || projectsPath == ":memory:" || strings.HasPrefix(projectsPath, "file:") {
		return errors.New("existing PROJECTS_FILE required")
	}
	if info, err := os.Stat(projectsPath); err != nil || !info.Mode().IsRegular() {
		return errors.New("existing PROJECTS_FILE required")
	}
	projects, err := project.NewSQLiteStore(projectsPath)
	if err != nil {
		return errors.New("project store unavailable")
	}
	defer projects.Close()
	if model, err := projects.Resolve(projectID); err != nil || !model.Active {
		return errors.New("active project required")
	}
	// Validate the local request before opening a privileged PostgreSQL pool.
	var definition database.MigrationDefinition
	if mode == "preview" || mode == "dry-run" || mode == "apply" {
		file, openErr := os.Open(args[2])
		if openErr != nil {
			return errors.New("migration definition unavailable")
		}
		defer file.Close()
		data, readErr := io.ReadAll(io.LimitReader(file, 128*1024+1))
		if readErr != nil || len(data) > 128*1024 {
			return errors.New("invalid migration definition")
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&definition) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return errors.New("invalid migration definition")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_MIGRATION_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	var result database.MigrationResult
	switch mode {
	case "review":
		result, err = database.ReviewSchema(ctx, pool, projectID, args[2])
	case "register":
		err = database.RegisterExistingSchema(ctx, pool, projectID, args[2], args[3])
		if err == nil {
			fmt.Println("initial schema registration committed")
			return nil
		}
	default:
		result, err = database.ApplyMigration(ctx, pool, projectID, definition, mode)
	}
	if err != nil {
		return errors.New("database migration rejected or rolled back; inspect restricted diagnostics")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
