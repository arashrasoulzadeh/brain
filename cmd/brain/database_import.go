package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func importLegacyDatabase(args []string) error {
	if len(args) != 4 || os.Getenv("BRAIN_DATABASE_IMPORT_OFFLINE") != "1" {
		return errors.New("usage: BRAIN_DATABASE_IMPORT_OFFLINE=1 brain database-import-snapshot PROJECT SOURCE_TABLE TARGET_TABLE; stop legacy writers first")
	}
	projectID, sourceName, targetName := args[1], args[2], args[3]
	if _, err := database.Names(projectID); err != nil {
		return err
	}
	if _, err := database.QuoteIdentifier(targetName); err != nil {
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
		return errors.New("legacy snapshot unavailable")
	}
	defer source.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var active bool
	if err := source.QueryRowContext(ctx, "SELECT active FROM projects WHERE id=?", projectID).Scan(&active); err != nil || !active {
		return errors.New("active project required")
	}
	snapshot, err := database.ReadLegacySnapshot(ctx, source, projectID, sourceName)
	if err != nil {
		return errors.New("legacy snapshot missing, malformed, or exceeds import limits")
	}
	pool, err := database.OpenPool(ctx, os.Getenv("BRAIN_DATABASE_DSN"), database.PoolConfig{
		MaxOpen: 1, MaxIdle: 0, MaxLifetime: time.Minute, IdleTimeout: time.Minute,
	})
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := database.NewStore(pool, 30*time.Second)
	if err != nil {
		return err
	}
	err = store.WithinProject(project.WithCaller(ctx, projectID, "operator:legacy-import"), false,
		func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			return database.ImportSnapshot(ctx, tx, ns, projectID, sourceName, targetName, snapshot)
		}, func() error {
			current, err := database.ReadLegacySnapshot(ctx, source, projectID, sourceName)
			if err != nil || current.Digest != snapshot.Digest {
				return database.ErrSnapshotConflict
			}
			return nil
		})
	if err != nil {
		return errors.New("snapshot import rolled back; inspect restricted diagnostics")
	}
	fmt.Printf("Imported and verified %d records. Original SQLite snapshot retained. Source SHA-256: %s\n", len(snapshot.Rows), snapshot.Digest)
	return nil
}
