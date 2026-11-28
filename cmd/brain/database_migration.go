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
	if len(args) < 3 || os.Getenv("BRAIN_DATABASE_MIGRATION_OFFLINE") != "1" {
		return errors.New("offline migration required: BRAIN_DATABASE_MIGRATION_OFFLINE=1; stop application traffic and verify backups first")
	}
	projectID := args[1]
	if project.ValidateID(projectID) != nil {
		return errors.New("invalid project ID")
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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_MIGRATION_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	var result database.MigrationResult
	switch args[0] {
	case "database-migration-review":
		if len(args) != 3 {
			return errors.New("usage: brain database-migration-review PROJECT TABLE")
		}
		result, err = database.ReviewSchema(ctx, pool, projectID, args[2])
	case "database-migration-register":
		if len(args) != 4 {
			return errors.New("usage: brain database-migration-register PROJECT TABLE REVIEWED_FINGERPRINT")
		}
		err = database.RegisterExistingSchema(ctx, pool, projectID, args[2], args[3])
		if err == nil {
			fmt.Println("initial schema registration committed")
			return nil
		}
	case "database-migration-preview", "database-migration-dry-run", "database-migration-apply":
		if len(args) != 3 {
			return errors.New("migration definition file required")
		}
		file, openErr := os.Open(args[2])
		if openErr != nil {
			return errors.New("migration definition unavailable")
		}
		defer file.Close()
		data, readErr := io.ReadAll(io.LimitReader(file, 128*1024+1))
		if readErr != nil || len(data) > 128*1024 {
			return errors.New("invalid migration definition")
		}
		var definition database.MigrationDefinition
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&definition) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return errors.New("invalid migration definition")
		}
		result, err = database.ApplyMigration(ctx, pool, projectID, definition, strings.TrimPrefix(args[0], "database-migration-"))
	default:
		return errors.New("unknown database migration command")
	}
	if err != nil {
		return errors.New("database migration rejected or rolled back; inspect restricted diagnostics")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
