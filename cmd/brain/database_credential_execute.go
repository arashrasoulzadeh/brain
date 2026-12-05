package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

// readHostCommandFile accepts only bounded regular files in trusted host
// directories. The bearer file must not grant access to group/other users.
func readHostCommandFile(path string, limit int64, private bool) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || (private && before.Mode().Perm()&0077 != 0) || before.Size() > limit {
		return nil, errors.New("invalid host command input file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("host command input unavailable")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || (private && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("invalid host command input file")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid host command input")
	}
	return data, nil
}

// executeHostCredentialCommand is a local trusted host adapter, not an
// application route or worker RPC. It restores the same durable registry and
// uses the normal credential broker, including the shared SQLite policy
// reservation and PostgreSQL scope/receipt fences. No worker is started.
func executeHostCredentialCommand(args []string) error {
	if os.Getenv("BRAIN_DATABASE_HOST_COMMAND") != "1" {
		return errors.New("trusted host execution required: BRAIN_DATABASE_HOST_COMMAND=1")
	}
	if len(args) != 5 {
		return errors.New("usage: brain database-credential-execute PROJECT OPERATION BEARER_FILE REQUEST_FILE")
	}
	projectID, kind := args[1], args[2]
	if project.ValidateID(projectID) != nil {
		return errors.New("invalid project ID")
	}
	switch kind {
	case "records.get", "records.list", "records.aggregate", "records.insert", "records.update", "records.delete":
	default:
		return errors.New("unsupported credential operation")
	}
	raw, err := readHostCommandFile(args[3], 98, true)
	if err != nil {
		return errors.New("private bearer file required")
	}
	bearer := strings.TrimSuffix(string(raw), "\n")
	id, secret, ok := strings.Cut(bearer, ".")
	if !ok || len(id) != 32 || len(secret) != 64 || strings.Trim(id+secret, "0123456789abcdef") != "" {
		return errors.New("invalid credential bearer")
	}
	payload, err := readHostCommandFile(args[4], 256*1024, false)
	if err != nil {
		return errors.New("invalid credential request file")
	}
	if _, err := database.DecodeCommand(kind, payload); err != nil {
		return errors.New("invalid credential request")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || fields["projectId"] != nil || fields["project_id"] != nil {
		return errors.New("invalid credential request identity")
	}
	authority := os.Getenv("BRAIN_DATABASE_POLICY_AUTHORITY")
	if authority != "" && authority != "sqlite" && authority != "postgres" {
		return errors.New("invalid host database policy authority")
	}
	projectsPath := os.Getenv("PROJECTS_FILE")
	var resolve func(string) (plugin.ProjectSnapshot, error)
	if authority != "postgres" {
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
		resolve = func(id string) (plugin.ProjectSnapshot, error) {
			model, err := projects.Resolve(id)
			return plugin.ProjectSnapshot{ID: model.ID, Active: model.Active}, err
		}
		if model, err := resolve(projectID); err != nil || !model.Active || model.ID != projectID {
			return errors.New("active project required")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_DSN"), database.PoolConfig{MaxOpen: 2, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 5*time.Second)
	if err != nil {
		return err
	}
	registry := plugin.NewRegistry(1)
	if _, err := registerDiscoveredPlugins(registry); err != nil {
		return errors.New("host plugin catalog unavailable")
	}
	if authority == "postgres" {
		result, err := registry.ExecutePostgresServerCredentialCommand(ctx, store, projectID, bearer, kind, payload)
		return emitHostCredentialResult(result, err)
	}
	storage, err := plugin.OpenSQLiteStorage(projectsPath)
	if err != nil {
		return errors.New("host policy storage unavailable")
	}
	defer storage.Close()
	if err := registry.BindSQLiteStorage(storage); err != nil {
		return errors.New("host policy storage unavailable")
	}
	if err := registry.BindRelationalStorage(store); err != nil {
		return errors.New("relational storage binding unavailable")
	}
	registry.BindProjectResolver(resolve)
	result, err := registry.ExecuteServerCredentialCommand(ctx, projectID, bearer, kind, payload)
	return emitHostCredentialResult(result, err)
}

func emitHostCredentialResult(result json.RawMessage, err error) error {
	if err != nil {
		return errors.New("credential command denied or unavailable; inspect restricted diagnostics")
	}
	// The output is application data, not a credential. The host operator
	// must protect it as application data. No result is emitted before commit.
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return errors.New("credential result delivery failed; retry writes only with the original idempotency key")
	}
	return nil
}
