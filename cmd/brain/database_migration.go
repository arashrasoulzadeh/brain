package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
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
	if mode == "policy-seed" {
		return seedDatabasePolicyCommand(args)
	}
	if mode == "policy-audit" {
		return reviewDatabasePolicyAuditCommand(args)
	}
	if mode == "model-seed" {
		return seedDatabaseModelCommand(args)
	}
	if mode == "session-seed" {
		return seedDatabaseSessionCommand(args)
	}
	if mode == "session-audit" {
		return reviewDatabaseSessionAuditCommand(args)
	}
	var reclaimLimit int
	var auditAfter int64
	var auditLimit int
	var inventoryLimit int
	var revokeGeneration int64
	switch mode {
	case "credential-issue", "credential-rotate":
		if err := validateCredentialSecretCommand(mode, args); err != nil {
			return err
		}
	case "credential-revoke":
		if len(args) != 5 || args[4] != "--confirm" {
			return errors.New("usage: brain database-migration-credential-revoke PROJECT CREDENTIAL_ID GENERATION --confirm")
		}
		if len(args[2]) != 32 || strings.Trim(args[2], "0123456789abcdef") != "" {
			return errors.New("invalid credential ID")
		}
		var err error
		revokeGeneration, err = strconv.ParseInt(args[3], 10, 64)
		if err != nil || revokeGeneration < 1 {
			return errors.New("invalid credential generation")
		}
	case "credential-inventory":
		if len(args) != 4 {
			return errors.New("usage: brain database-migration-credential-inventory PROJECT AFTER LIMIT")
		}
		if args[2] != "" && (len(args[2]) != 32 || strings.Trim(args[2], "0123456789abcdef") != "") {
			return errors.New("invalid credential inventory cursor")
		}
		var err error
		inventoryLimit, err = strconv.Atoi(args[3])
		if err != nil || inventoryLimit < 1 || inventoryLimit > 100 {
			return errors.New("credential inventory limit must be between 1 and 100")
		}
	case "credential-audit":
		if len(args) != 5 {
			return errors.New("usage: brain database-migration-credential-audit PROJECT CREDENTIAL_ID AFTER LIMIT")
		}
		var err error
		auditAfter, err = strconv.ParseInt(args[3], 10, 64)
		if err != nil || auditAfter < 0 {
			return errors.New("invalid credential audit cursor")
		}
		auditLimit, err = strconv.Atoi(args[4])
		if err != nil || auditLimit < 1 || auditLimit > 100 {
			return errors.New("credential audit limit must be between 1 and 100")
		}
		if len(args[2]) != 32 || strings.Trim(args[2], "0123456789abcdef") != "" {
			return errors.New("invalid credential ID")
		}
	case "reclaim-credential-receipts":
		if len(args) != 4 || args[3] != "--confirm" {
			return errors.New("usage: brain database-migration-reclaim-credential-receipts PROJECT LIMIT --confirm")
		}
		var err error
		reclaimLimit, err = strconv.Atoi(args[2])
		if err != nil || reclaimLimit < 1 || reclaimLimit > 1000 {
			return errors.New("receipt reclaim limit must be between 1 and 1000")
		}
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
	if mode == "credential-issue" || mode == "credential-rotate" {
		return credentialSecretCommand(mode, args, projects)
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
	case "credential-revoke":
		if err := database.RevokeOfflineServerCredential(ctx, pool, projectID, args[2], revokeGeneration); err != nil {
			return errors.New("credential revocation rejected or rolled back; review current generation and restricted diagnostics")
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			ProjectID    string `json:"project_id"`
			CredentialID string `json:"credential_id"`
			Generation   string `json:"generation"`
			Revoked      bool   `json:"revoked"`
		}{projectID, args[2], strconv.FormatInt(revokeGeneration, 10), true})
	case "credential-inventory":
		page, err := database.ReviewServerCredentialInventory(ctx, pool, projectID, args[2], inventoryLimit)
		if err != nil {
			return errors.New("credential inventory unavailable; inspect restricted diagnostics")
		}
		return json.NewEncoder(os.Stdout).Encode(page)
	case "credential-audit":
		page, err := database.ReviewServerCredentialAudit(ctx, pool, projectID, args[2], auditAfter, auditLimit)
		if err != nil {
			return errors.New("credential audit unavailable; inspect restricted diagnostics")
		}
		return json.NewEncoder(os.Stdout).Encode(page)
	case "reclaim-credential-receipts":
		count, err := database.ReclaimRevokedServerCredentialReceipts(ctx, pool, projectID, reclaimLimit)
		if err != nil {
			return errors.New("credential receipt maintenance rejected or rolled back; inspect restricted diagnostics")
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			ProjectID string `json:"project_id"`
			Reclaimed int64  `json:"reclaimed"`
		}{projectID, count})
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
