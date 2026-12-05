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

func databaseCommand(args []string) error {
	if len(args) > 0 && args[0] == "database-credential-execute" {
		return executeHostCredentialCommand(args)
	}
	if len(args) > 0 && (args[0] == "database-import-resumable" || args[0] == "database-import-inventory") {
		return resumableImportCommand(args)
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "database-migration-") {
		return migrationCommand(args)
	}
	if len(args) > 0 && args[0] == "database-import-snapshot" {
		return importLegacyDatabase(args)
	}
	if len(args) < 2 || (args[0] != "database-provision" && args[0] != "database-schema-plan" && args[0] != "database-create-table") {
		return errors.New("usage: brain database-provision PROJECT | database-schema-plan PROJECT FILE | database-create-table PROJECT FILE")
	}
	projectID := args[1]
	if project.ValidateID(projectID) != nil {
		return errors.New("invalid project ID")
	}
	var definition database.TableDefinition
	if args[0] == "database-provision" {
		if len(args) != 2 {
			return errors.New("usage: brain database-provision PROJECT")
		}
	} else {
		if len(args) != 3 {
			return errors.New("table definition file required")
		}
		file, err := os.Open(args[2])
		if err != nil {
			return errors.New("table definition unavailable")
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 128*1024+1))
		if err != nil || len(data) > 128*1024 {
			return errors.New("invalid table definition")
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&definition) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return errors.New("invalid table definition")
		}
		names, err := database.Names(projectID)
		if err != nil {
			return err
		}
		plan, err := database.CreateTablePlan(names, definition)
		if err != nil {
			return err
		}
		if args[0] == "database-schema-plan" {
			for _, statement := range plan {
				fmt.Println(statement + ";")
			}
			return nil
		}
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_MIGRATION_DSN"), database.PoolConfig{
		MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute,
	})
	if err != nil {
		return err
	}
	defer pool.Close()
	if args[0] == "database-provision" {
		err = database.Provision(ctx, pool, projectID, os.Getenv("BRAIN_DATABASE_RUNTIME_ROLE"))
	} else {
		err = database.ApplyTableDefinition(ctx, pool, projectID, definition)
	}
	if err != nil {
		return errors.New("database migration failed; inspect restricted PostgreSQL diagnostics")
	}
	fmt.Println("database operation committed")
	return nil
}
