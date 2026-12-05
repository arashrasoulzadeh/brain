package database

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"brain/internal/project"
)

const (
	WatchStorePrincipal       = "system:database-watch"
	MaxProjectPostgresWatches = 256
	MaxSessionPostgresWatches = 16
	DefaultPostgresWatchTTL   = 2 * time.Minute
	MaxPostgresWatchTTL       = 10 * time.Minute
)

var postgresWatchTokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type DurableWatchResult struct {
	Table     string `json:"table"`
	Ticket    string `json:"ticket,omitempty"`
	Revision  string `json:"revision,omitempty"`
	Changed   *bool  `json:"changed,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Closed    bool   `json:"closed,omitempty"`
}

type DurableWatchBinding struct {
	PluginVersion string
	Table         string
	Principal     string
	SessionDigest string
	Scope         WatchScope
}

func watchStorePlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_database_watches")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	cond := `pg_catalog.current_setting('brain.actor_id',true) IN ('` + WatchStorePrincipal + `','` + DeliveryPrincipal + `')`
	return []string{
		"CREATE TABLE IF NOT EXISTS " + table + ` (
 ticket_digest TEXT PRIMARY KEY CHECK (length(ticket_digest)=64),
 plugin_version TEXT NOT NULL CHECK (length(plugin_version) BETWEEN 1 AND 64),
 table_name TEXT NOT NULL CHECK (length(table_name) BETWEEN 1 AND 63),
 principal TEXT NOT NULL CHECK (length(principal) BETWEEN 1 AND 256),
 session_digest TEXT NOT NULL CHECK (session_digest='' OR length(session_digest)=64),
 schema_revision BIGINT NOT NULL CHECK (schema_revision>=0),
 fingerprint TEXT NOT NULL CHECK (length(fingerprint)=64),
 mode TEXT NOT NULL CHECK (mode IN ('public','owner','authenticated')),
 generation TEXT NOT NULL CHECK (length(generation)=32),
 expires_at TIMESTAMPTZ NOT NULL)`,
		"CREATE INDEX IF NOT EXISTS _brain_database_watches_table ON " + table + ` (plugin_version, table_name, expires_at)`,
		"CREATE INDEX IF NOT EXISTS _brain_database_watches_session ON " + table + ` (session_digest, expires_at)`,
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_database_watches_host ON " + table,
		"CREATE POLICY _brain_database_watches_host ON " + table + " TO " + runtime + " USING (" + cond + ") WITH CHECK (" + cond + ")",
		"REVOKE ALL ON " + table + " FROM PUBLIC, " + runtime,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON " + table + " TO " + runtime,
	}, nil
}

func randomWatchToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", ErrUnavailable
	}
	return hex.EncodeToString(raw[:]), nil
}

func watchTicketDigest(ticket string) string {
	sum := sha256.Sum256([]byte(ticket))
	return hex.EncodeToString(sum[:])
}

func validDurableWatchBinding(projectID string, b DurableWatchBinding) bool {
	if b.PluginVersion == "" || len(b.PluginVersion) > 64 || strings.HasPrefix(b.Table, "_brain_") {
		return false
	}
	if _, err := QuoteIdentifier(b.Table); err != nil {
		return false
	}
	if !validFingerprint(b.Scope.Fingerprint) || b.Scope.Revision < 0 {
		return false
	}
	switch b.Scope.Mode {
	case "public":
		return b.Principal == "public" && b.SessionDigest == ""
	case "owner", "authenticated":
		return strings.HasPrefix(b.Principal, "user:"+projectID+":") && len(b.SessionDigest) == 64
	default:
		return false
	}
}

func (s *Store) OpenDatabaseWatch(ctx context.Context, binding DurableWatchBinding, ttl time.Duration, guard func() error) (DurableWatchResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != WatchStorePrincipal || guard == nil || !validDurableWatchBinding(caller.ProjectID, binding) {
		return DurableWatchResult{}, ErrScopeRequired
	}
	if ttl <= 0 || ttl > MaxPostgresWatchTTL {
		ttl = DefaultPostgresWatchTTL
	}
	ticket, err := randomWatchToken()
	if err != nil {
		return DurableWatchResult{}, err
	}
	generation, err := randomWatchToken()
	if err != nil {
		return DurableWatchResult{}, err
	}
	var result DurableWatchResult
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE expires_at <= pg_catalog.clock_timestamp()"); err != nil {
			return err
		}
		sessionCap := MaxSessionPostgresWatches
		if binding.Scope.Mode == "public" {
			sessionCap = MaxProjectPostgresWatches
		}
		var expiresAt time.Time
		err = tx.QueryRowContext(ctx, `INSERT INTO `+table+`
 (ticket_digest,plugin_version,table_name,principal,session_digest,schema_revision,fingerprint,mode,generation,expires_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,pg_catalog.clock_timestamp() + ($10::bigint * interval '1 millisecond')
 WHERE (SELECT count(*) FROM `+table+`) < $11
 AND (SELECT count(*) FROM `+table+` WHERE session_digest=$5) < $12
 RETURNING expires_at`,
			watchTicketDigest(ticket), binding.PluginVersion, binding.Table, binding.Principal, binding.SessionDigest,
			binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode, generation,
			ttl.Milliseconds(), MaxProjectPostgresWatches, sessionCap).Scan(&expiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		result = DurableWatchResult{Table: binding.Table, Ticket: ticket, Revision: generation, ExpiresAt: expiresAt.UTC().UnixMilli()}
		return nil
	}, guard)
	if err != nil {
		return DurableWatchResult{}, err
	}
	return result, nil
}

func (s *Store) PollDatabaseWatch(ctx context.Context, binding DurableWatchBinding, ticket, after string, guard func() error) (DurableWatchResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != WatchStorePrincipal || guard == nil || !validDurableWatchBinding(caller.ProjectID, binding) ||
		!postgresWatchTokenPattern.MatchString(ticket) || !postgresWatchTokenPattern.MatchString(after) {
		return DurableWatchResult{}, ErrScopeRequired
	}
	var result DurableWatchResult
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		var generation string
		var expiresAt time.Time
		err = tx.QueryRowContext(ctx, `SELECT generation, expires_at FROM `+table+`
 WHERE ticket_digest=$1 AND plugin_version=$2 AND table_name=$3 AND principal=$4 AND session_digest=$5
 AND schema_revision=$6 AND fingerprint=$7 AND mode=$8 AND expires_at > pg_catalog.clock_timestamp()`,
			watchTicketDigest(ticket), binding.PluginVersion, binding.Table, binding.Principal, binding.SessionDigest,
			binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode).Scan(&generation, &expiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		changed := after != generation
		result = DurableWatchResult{Table: binding.Table, Revision: generation, Changed: &changed, ExpiresAt: expiresAt.UTC().UnixMilli()}
		return nil
	}, guard)
	if err != nil {
		return DurableWatchResult{}, err
	}
	return result, nil
}

func (s *Store) RenewDatabaseWatch(ctx context.Context, binding DurableWatchBinding, ticket string, ttl time.Duration, guard func() error) (DurableWatchResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != WatchStorePrincipal || guard == nil || !validDurableWatchBinding(caller.ProjectID, binding) ||
		!postgresWatchTokenPattern.MatchString(ticket) {
		return DurableWatchResult{}, ErrScopeRequired
	}
	if ttl <= 0 || ttl > MaxPostgresWatchTTL {
		ttl = DefaultPostgresWatchTTL
	}
	var result DurableWatchResult
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		var generation string
		var expiresAt time.Time
		err = tx.QueryRowContext(ctx, `UPDATE `+table+`
 SET expires_at = pg_catalog.clock_timestamp() + ($9::bigint * interval '1 millisecond')
 WHERE ticket_digest=$1 AND plugin_version=$2 AND table_name=$3 AND principal=$4 AND session_digest=$5
 AND schema_revision=$6 AND fingerprint=$7 AND mode=$8 AND expires_at > pg_catalog.clock_timestamp()
 RETURNING generation, expires_at`,
			watchTicketDigest(ticket), binding.PluginVersion, binding.Table, binding.Principal, binding.SessionDigest,
			binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode, ttl.Milliseconds()).Scan(&generation, &expiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		result = DurableWatchResult{Table: binding.Table, Ticket: ticket, Revision: generation, ExpiresAt: expiresAt.UTC().UnixMilli()}
		return nil
	}, guard)
	if err != nil {
		return DurableWatchResult{}, err
	}
	return result, nil
}

func (s *Store) CloseDatabaseWatch(ctx context.Context, binding DurableWatchBinding, ticket string, guard func() error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != WatchStorePrincipal || guard == nil || !validDurableWatchBinding(caller.ProjectID, binding) ||
		!postgresWatchTokenPattern.MatchString(ticket) {
		return ErrScopeRequired
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM `+table+`
 WHERE ticket_digest=$1 AND plugin_version=$2 AND table_name=$3 AND principal=$4 AND session_digest=$5`,
			watchTicketDigest(ticket), binding.PluginVersion, binding.Table, binding.Principal, binding.SessionDigest)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return ErrConflict
		}
		return nil
	}, guard)
}

// RotateDatabaseWatchesForChange advances the opaque generation on every active
// PostgreSQL watch matching event and passing authorize, inside one transaction.
func (s *Store) RotateDatabaseWatchesForChange(ctx context.Context, version string, event ChangeLease, authorize func(principal, sessionDigest string) error, guard func() error) (int, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || (caller.ActorID != DeliveryPrincipal && caller.ActorID != WatchStorePrincipal) || guard == nil || authorize == nil {
		return 0, ErrScopeRequired
	}
	rotated := 0
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_database_watches")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT ticket_digest, principal, session_digest, schema_revision, fingerprint, mode
 FROM `+table+`
 WHERE plugin_version=$1 AND table_name=$2 AND expires_at > pg_catalog.clock_timestamp()
 ORDER BY ticket_digest FOR UPDATE`, version, event.Table)
		if err != nil {
			return err
		}
		type candidate struct {
			digest, principal, sessionDigest string
			scope                            WatchScope
		}
		var matches []candidate
		for rows.Next() {
			var c candidate
			if err := rows.Scan(&c.digest, &c.principal, &c.sessionDigest, &c.scope.Revision, &c.scope.Fingerprint, &c.scope.Mode); err != nil {
				rows.Close()
				return err
			}
			if WatchMatchesChange(caller.ProjectID, c.principal, c.scope, event) && authorize(c.principal, c.sessionDigest) == nil {
				matches = append(matches, c)
			}
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, m := range matches {
			gen, err := randomWatchToken()
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET generation=$1 WHERE ticket_digest=$2", gen, m.digest); err != nil {
				return err
			}
			rotated++
		}
		return nil
	}, guard)
	if err != nil {
		return 0, err
	}
	return rotated, nil
}
