package plugin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"brain/internal/database"
)

const databaseWatchTTL = 2 * time.Minute
const maxDatabaseWatches = 4096
const maxProjectDatabaseWatches = 256
const maxSessionDatabaseWatches = 16

var watchTokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type databaseWatchCommand struct {
	Table  string
	Ticket string
	After  string
}

func decodeDatabaseWatch(operation string, payload []byte) (databaseWatchCommand, error) {
	var fields map[string]json.RawMessage
	var command databaseWatchCommand
	if len(payload) > 1024 || json.Unmarshal(payload, &fields) != nil || fields == nil ||
		json.Unmarshal(fields["table"], &command.Table) != nil {
		return command, ErrInvalidWorkerRequest
	}
	// Reject internal relations and reuse native identifier validation.
	if strings.HasPrefix(command.Table, "_brain_") {
		return command, ErrInvalidWorkerRequest
	}
	tablePayload, _ := json.Marshal(map[string]string{"table": command.Table})
	if _, err := database.DecodeCommand("records.list", tablePayload); err != nil {
		return command, ErrInvalidWorkerRequest
	}
	switch operation {
	case "database.published.user.watch.open", "database.published.public.watch.open":
		if len(fields) != 1 {
			return command, ErrInvalidWorkerRequest
		}
	case "database.published.user.watch.poll", "database.published.public.watch.poll":
		if len(fields) != 3 || json.Unmarshal(fields["ticket"], &command.Ticket) != nil ||
			json.Unmarshal(fields["after"], &command.After) != nil || !watchTokenPattern.MatchString(command.After) ||
			!watchTokenPattern.MatchString(command.Ticket) {
			return command, ErrInvalidWorkerRequest
		}
	case "database.published.user.watch.renew", "database.published.public.watch.renew",
		"database.published.user.watch.close", "database.published.public.watch.close":
		if len(fields) != 2 || json.Unmarshal(fields["ticket"], &command.Ticket) != nil || !watchTokenPattern.MatchString(command.Ticket) {
			return command, ErrInvalidWorkerRequest
		}
	default:
		return command, ErrInvalidWorkerRequest
	}
	return command, nil
}

type databaseWatchBinding struct {
	ProjectID, Version, Table, Principal, SessionDigest string
	Scope                                               database.WatchScope
}

type databaseWatch struct {
	Digest     string
	Binding    databaseWatchBinding
	Generation string
	ExpiresAt  int64
}

type databaseWatchResponse struct {
	Table     string `json:"table"`
	Ticket    string `json:"ticket,omitempty"`
	Revision  string `json:"revision,omitempty"`
	Changed   *bool  `json:"changed,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Closed    bool   `json:"closed,omitempty"`
}

func (s *SQLiteStorage) initializeDatabaseWatches() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS plugin_database_watches (
project_id TEXT NOT NULL,plugin_version TEXT NOT NULL,table_name TEXT NOT NULL,
principal TEXT NOT NULL,session_digest TEXT NOT NULL,ticket_digest TEXT NOT NULL,
schema_revision INTEGER NOT NULL,fingerprint TEXT NOT NULL,mode TEXT NOT NULL CHECK(mode IN ('public','owner','authenticated')),
generation TEXT NOT NULL,expires_at INTEGER NOT NULL,
PRIMARY KEY(project_id,ticket_digest));
CREATE INDEX IF NOT EXISTS plugin_database_watch_table ON plugin_database_watches(project_id,plugin_version,table_name,expires_at);
CREATE INDEX IF NOT EXISTS plugin_database_watch_session ON plugin_database_watches(project_id,session_digest);
CREATE INDEX IF NOT EXISTS plugin_database_watch_expiry ON plugin_database_watches(expires_at);`)
	return err
}

func (s *SQLiteStorage) openDatabaseWatch(ctx context.Context, binding databaseWatchBinding, now time.Time) (databaseWatchResponse, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	defer tx.Rollback()
	result, err := openDatabaseWatchTx(ctx, tx, binding, now)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if err := tx.Commit(); err != nil {
		return databaseWatchResponse{}, err
	}
	return result, nil
}

func openDatabaseWatchTx(ctx context.Context, tx *sql.Tx, binding databaseWatchBinding, now time.Time) (databaseWatchResponse, error) {
	ticket, err := newModelRevision()
	if err != nil {
		return databaseWatchResponse{}, err
	}
	generation, err := newModelRevision()
	if err != nil {
		return databaseWatchResponse{}, err
	}
	expires := now.Add(databaseWatchTTL).UnixMilli()
	if _, err := tx.ExecContext(ctx, "DELETE FROM plugin_database_watches WHERE expires_at<=?", now.UnixMilli()); err != nil {
		return databaseWatchResponse{}, err
	}
	sessionCap := maxSessionDatabaseWatches
	if binding.Principal == "public" {
		sessionCap = maxProjectDatabaseWatches
	}
	// The guarded insert and cleanup serialize concurrent openings, including
	// when different tables or sessions contend for the same project limit.
	result, err := tx.ExecContext(ctx, `INSERT INTO plugin_database_watches
(project_id,plugin_version,table_name,principal,session_digest,ticket_digest,schema_revision,fingerprint,mode,generation,expires_at)
SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE
(SELECT count(*) FROM plugin_database_watches)<? AND
(SELECT count(*) FROM plugin_database_watches WHERE project_id=?)<? AND
(SELECT count(*) FROM plugin_database_watches WHERE project_id=? AND session_digest=?)<?`,
		binding.ProjectID, binding.Version, binding.Table, binding.Principal, binding.SessionDigest, authTokenDigest(ticket),
		binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode, generation, expires,
		maxDatabaseWatches, binding.ProjectID, maxProjectDatabaseWatches, binding.ProjectID, binding.SessionDigest, sessionCap)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if count != 1 {
		return databaseWatchResponse{}, ErrObservationCapacity
	}
	return databaseWatchResponse{Ticket: ticket, Revision: generation, ExpiresAt: expires}, nil
}

// The predicate binds the ticket to the actual live session, route, table
// and publication identity. Nothing from the client can replace a binding.
const databaseWatchPredicate = `project_id=? AND plugin_version=? AND table_name=? AND principal=? AND session_digest=? AND ticket_digest=? AND schema_revision=? AND fingerprint=? AND mode=? AND expires_at>?`

func watchArguments(binding databaseWatchBinding, ticket string, now time.Time) []any {
	return []any{binding.ProjectID, binding.Version, binding.Table, binding.Principal, binding.SessionDigest, authTokenDigest(ticket),
		binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode, now.UnixMilli()}
}

type databaseWatchExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *SQLiteStorage) pollDatabaseWatch(ctx context.Context, binding databaseWatchBinding, command databaseWatchCommand, now time.Time) (databaseWatchResponse, error) {
	return pollDatabaseWatch(ctx, s.db, binding, command, now)
}

func pollDatabaseWatch(ctx context.Context, db databaseWatchExecutor, binding databaseWatchBinding, command databaseWatchCommand, now time.Time) (databaseWatchResponse, error) {
	var result databaseWatchResponse
	err := db.QueryRowContext(ctx, "SELECT generation,expires_at FROM plugin_database_watches WHERE "+databaseWatchPredicate,
		watchArguments(binding, command.Ticket, now)...).Scan(&result.Revision, &result.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return databaseWatchResponse{}, ErrGrantDenied
	}
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if !watchTokenPattern.MatchString(result.Revision) {
		return databaseWatchResponse{}, ErrModelSchema
	}
	changed := command.After != result.Revision
	result.Changed = &changed
	// Do not consume an invalidation on read. A lost response can be
	// retried with the same previous revision; only the client acknowledges.
	return result, nil
}

func renewDatabaseWatch(ctx context.Context, db databaseWatchExecutor, binding databaseWatchBinding, command databaseWatchCommand, now time.Time) (databaseWatchResponse, error) {
	expires := now.Add(databaseWatchTTL).UnixMilli()
	args := append([]any{expires}, watchArguments(binding, command.Ticket, now)...)
	result, err := db.ExecContext(ctx, "UPDATE plugin_database_watches SET expires_at=? WHERE "+databaseWatchPredicate, args...)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if count != 1 {
		return databaseWatchResponse{}, ErrGrantDenied
	}
	var generation string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM plugin_database_watches WHERE "+databaseWatchPredicate,
		watchArguments(binding, command.Ticket, now)...).Scan(&generation); err != nil {
		return databaseWatchResponse{}, err
	}
	return databaseWatchResponse{Ticket: command.Ticket, Revision: generation, ExpiresAt: expires}, nil
}

func (s *SQLiteStorage) closeDatabaseWatch(ctx context.Context, binding databaseWatchBinding, command databaseWatchCommand, now time.Time) (databaseWatchResponse, error) {
	return closeDatabaseWatch(ctx, s.db, binding, command, now)
}

func closeDatabaseWatch(ctx context.Context, db databaseWatchExecutor, binding databaseWatchBinding, command databaseWatchCommand, now time.Time) (databaseWatchResponse, error) {
	result, err := db.ExecContext(ctx, "DELETE FROM plugin_database_watches WHERE "+databaseWatchPredicate,
		watchArguments(binding, command.Ticket, now)...)
	if err != nil {
		return databaseWatchResponse{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return databaseWatchResponse{}, err
	}
	if count != 1 {
		return databaseWatchResponse{}, ErrGrantDenied
	}
	return databaseWatchResponse{Closed: true}, nil
}

func (s *SQLiteStorage) activeDatabaseWatches(ctx context.Context, project, version, table string, now time.Time) ([]databaseWatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT principal,session_digest,ticket_digest,schema_revision,fingerprint,mode,generation,expires_at
FROM plugin_database_watches WHERE project_id=? AND plugin_version=? AND table_name=? AND expires_at>?
ORDER BY ticket_digest LIMIT ?`, project, version, table, now.UnixMilli(), maxProjectDatabaseWatches+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]databaseWatch, 0)
	for rows.Next() {
		watch := databaseWatch{Binding: databaseWatchBinding{ProjectID: project, Version: version, Table: table}}
		if err := rows.Scan(&watch.Binding.Principal, &watch.Binding.SessionDigest, &watch.Digest, &watch.Binding.Scope.Revision,
			&watch.Binding.Scope.Fingerprint, &watch.Binding.Scope.Mode, &watch.Generation, &watch.ExpiresAt); err != nil {
			return nil, err
		}
		validSession := durableObservationID.MatchString(watch.Binding.SessionDigest) ||
			(watch.Binding.Principal == "public" && watch.Binding.Scope.Mode == "public" && watch.Binding.SessionDigest == "")
		if len(result) == maxProjectDatabaseWatches || !durableObservationID.MatchString(watch.Digest) ||
			!validSession || !watchTokenPattern.MatchString(watch.Generation) {
			return nil, ErrModelSchema
		}
		result = append(result, watch)
	}
	return result, rows.Err()
}
