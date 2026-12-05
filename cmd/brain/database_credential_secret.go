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

func validateCredentialSecretCommand(mode string, args []string) error {
	switch mode {
	case "credential-issue":
		if len(args) != 6 || args[5] != "--confirm" {
			return errors.New("usage: brain database-migration-credential-issue PROJECT SCOPE_FILE TTL_SECONDS OUTPUT --confirm")
		}
	case "credential-rotate":
		if len(args) != 7 || args[6] != "--confirm" {
			return errors.New("usage: brain database-migration-credential-rotate PROJECT CREDENTIAL_ID GENERATION TTL_SECONDS OUTPUT --confirm")
		}
		if len(args[2]) != 32 || strings.Trim(args[2], "0123456789abcdef") != "" {
			return errors.New("invalid credential ID")
		}
		generation, err := strconv.ParseInt(args[3], 10, 64)
		if err != nil || generation < 1 {
			return errors.New("invalid credential generation")
		}
	default:
		return errors.New("unknown credential command")
	}
	seconds, err := strconv.ParseInt(args[len(args)-3], 10, 64)
	if err != nil || seconds < 1 || seconds > 90*24*60*60 {
		return errors.New("credential lifetime must be between 1 and 7776000 seconds")
	}
	output := args[len(args)-2]
	if output == "" || output == "-" {
		return errors.New("new private credential output file required")
	}
	return nil
}

// decodeCredentialScopeFile rejects ambiguous object keys before the ordinary
// store validates each grant. Scope files contain no bearer credentials.
func decodeCredentialScopeFile(path string) ([]database.ServerCredentialGrant, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("credential scope file unavailable")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("credential scope must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 60001))
	if err != nil || len(data) > 60000 {
		return nil, errors.New("invalid credential scope")
	}
	var entries []json.RawMessage
	if json.Unmarshal(data, &entries) != nil || len(entries) < 1 || len(entries) > 128 {
		return nil, errors.New("invalid credential scope")
	}
	for _, entry := range entries {
		decoder := json.NewDecoder(bytes.NewReader(entry))
		token, err := decoder.Token()
		if err != nil || token != json.Delim('{') {
			return nil, errors.New("invalid credential scope")
		}
		seen := map[string]bool{}
		for decoder.More() {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return nil, errors.New("invalid credential scope")
			}
			seen[name] = true
			switch name {
			case "database", "table", "operation", "read_columns", "write_columns":
			default:
				return nil, errors.New("invalid credential scope")
			}
			var value json.RawMessage
			if decoder.Decode(&value) != nil {
				return nil, errors.New("invalid credential scope")
			}
		}
	}
	var scope []database.ServerCredentialGrant
	if json.Unmarshal(data, &scope) != nil {
		return nil, errors.New("invalid credential scope")
	}
	return scope, nil
}

// credentialSecretCommand is reached only after explicit offline confirmation
// and active project validation by migrationCommand. Use the existing runtime
// pool and credential fence, never the schema owner's privileges.
func credentialSecretCommand(mode string, args []string, projects *project.Store) error {
	var scope []database.ServerCredentialGrant
	if mode == "credential-issue" {
		var err error
		scope, err = decodeCredentialScopeFile(args[2])
		if err != nil {
			return err
		}
	}
	output := args[len(args)-2]
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		return errors.New("credential output must not already exist")
	}
	seconds, _ := strconv.ParseInt(args[len(args)-3], 10, 64)
	ttl := time.Duration(seconds) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_DSN"), database.PoolConfig{MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute})
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 5*time.Second)
	if err != nil {
		return err
	}
	// The output must be newly created, with no overwrite or final-component
	// symlink following. Operators must select a trusted private directory.
	// Keep the empty file on failure rather than unlink a potentially
	// replaced path. No secret is ever written before durable commit.
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create private credential output")
	}
	defer file.Close()
	projectID := args[1]
	caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		model, err := projects.Resolve(projectID)
		if err != nil || !model.Active || model.ID != projectID {
			return errors.New("active project required")
		}
		return nil
	}
	var binding database.ServerCredentialBinding
	var bearer string
	if mode == "credential-issue" {
		binding, bearer, err = store.IssueServerCredential(caller, scope, ttl, guard)
	} else {
		generation, _ := strconv.ParseInt(args[3], 10, 64)
		binding, bearer, err = store.RotateServerCredential(caller, database.ServerCredentialBinding{ProjectID: projectID, ID: args[2], Generation: generation}, ttl, guard)
	}
	if err != nil {
		return errors.New("credential change rejected or not confirmed; inspect inventory before retrying")
	}
	// If delivery fails after commit, report only the non-secret recovery
	// reference. Do not retry issuance or rotation automatically.
	deliveryError := func() error {
		return fmt.Errorf("credential committed but private output failed; revoke credential %s generation %d before retrying", binding.ID, binding.Generation)
	}
	if _, err := io.WriteString(file, bearer+"\n"); err != nil {
		return deliveryError()
	}
	if err := file.Sync(); err != nil {
		return deliveryError()
	}
	if err := file.Close(); err != nil {
		return deliveryError()
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		ProjectID    string `json:"project_id"`
		CredentialID string `json:"credential_id"`
		Generation   string `json:"generation"`
	}{binding.ProjectID, binding.ID, strconv.FormatInt(binding.Generation, 10)})
}
