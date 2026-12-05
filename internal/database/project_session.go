package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"brain/internal/project"
)

// ProjectSessionPrincipal is reserved for host access-session authority.
// It is not a public actor, database login or worker credential.
const ProjectSessionPrincipal = "system:project-session"

var ErrProjectSession = errors.New("project session denied or superseded")

type ProjectSessionBinding struct {
	ProjectID string
	Username  string
	digest    string
	expiresAt int64
}

func (b ProjectSessionBinding) ActorID() string {
	return "user:" + b.ProjectID + ":" + b.Username
}

func validSessionUsername(name string) bool {
	return len(name) <= 128 && project.ValidateID(name) == nil
}

func projectSessionPlan(ns Namespace) ([]string, error) {
	accounts, err := qualifiedRelation(ns, "_brain_session_accounts")
	if err != nil {
		return nil, err
	}
	sessions, err := qualifiedRelation(ns, "_brain_access_sessions")
	if err != nil {
		return nil, err
	}
	seed, err := qualifiedRelation(ns, "_brain_session_seed")
	if err != nil {
		return nil, err
	}
	transition, err := qualifiedRelation(ns, "_brain_session_revoke_fence")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	writer, err := QuoteIdentifier(ns.Writer)
	if err != nil {
		return nil, err
	}
	plan := []string{
		"CREATE TABLE IF NOT EXISTS " + accounts + ` (username TEXT COLLATE "C" PRIMARY KEY CHECK (username ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$'),suspended BOOLEAN NOT NULL DEFAULT false)`,
		"CREATE TABLE IF NOT EXISTS " + sessions + ` (digest TEXT COLLATE "C" PRIMARY KEY CHECK (digest ~ '^[0-9a-f]{64}$'),username TEXT NOT NULL REFERENCES ` + accounts + `(username),expires_at_ms BIGINT NOT NULL CHECK (expires_at_ms>0),revoked BOOLEAN NOT NULL DEFAULT false)`,
		"CREATE INDEX IF NOT EXISTS _brain_access_sessions_user ON " + sessions + " (username,digest)",
		"CREATE TABLE IF NOT EXISTS " + seed + " (singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),source_digest TEXT NOT NULL CHECK (source_digest ~ '^[0-9a-f]{64}$'))",
	}
	scope := "pg_catalog.current_setting('brain.actor_id',true)='" + ProjectSessionPrincipal + "'"
	for _, table := range []string{accounts, sessions, seed} {
		plan = append(plan,
			"ALTER TABLE "+table+" ENABLE ROW LEVEL SECURITY",
			"ALTER TABLE "+table+" FORCE ROW LEVEL SECURITY",
			"DROP POLICY IF EXISTS _brain_session_host ON "+table,
			"CREATE POLICY _brain_session_host ON "+table+" TO "+runtime+" USING ("+scope+") WITH CHECK ("+scope+")",
			"REVOKE ALL ON "+table+" FROM PUBLIC, "+runtime+", "+writer,
			"GRANT SELECT, INSERT ON "+table+" TO "+runtime)
	}
	return append(plan,
		"GRANT UPDATE (suspended) ON "+accounts+" TO "+runtime,
		"GRANT UPDATE (revoked) ON "+sessions+" TO "+runtime,
		"CREATE OR REPLACE FUNCTION "+transition+`() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog AS $brain$
BEGIN
  IF TG_TABLE_SCHEMA <> '`+ns.Schema+`' OR TG_TABLE_NAME <> '_brain_access_sessions' THEN
    RAISE EXCEPTION 'invalid access-session transition source';
  END IF;
  IF OLD.revoked AND NOT NEW.revoked THEN
    RAISE EXCEPTION 'revoked access session cannot be restored' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION "+transition+"() FROM PUBLIC, "+runtime+", "+writer,
		"DROP TRIGGER IF EXISTS _brain_session_revoke_fence ON "+sessions,
		"CREATE TRIGGER _brain_session_revoke_fence BEFORE UPDATE ON "+sessions+" FOR EACH ROW EXECUTE FUNCTION "+transition+"()"), nil
}

func sessionAuthorityLock(ctx context.Context, tx *sql.Tx, ns Namespace, exclusive bool) (string, error) {
	seed, err := qualifiedRelation(ns, "_brain_session_seed")
	if err != nil {
		return "", err
	}
	statement := "SELECT pg_catalog.pg_advisory_xact_lock_shared(pg_catalog.hashtextextended($1, 0))"
	if exclusive {
		statement = "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))"
	}
	if _, err := tx.ExecContext(ctx, statement, "brain:session:"+ns.Schema); err != nil {
		return "", err
	}
	return seed, nil
}

func requireSessionAuthority(ctx context.Context, tx *sql.Tx, ns Namespace) error {
	seed, err := sessionAuthorityLock(ctx, tx, ns, false)
	if err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT singleton FROM "+seed+" WHERE singleton").Scan(&exists); err != nil || !exists {
		return ErrProjectSession
	}
	return nil
}

func withSessionActor(ctx context.Context, tx *sql.Tx, work func() error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok {
		return ErrScopeRequired
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id',$1,true)", ProjectSessionPrincipal); err != nil {
		return err
	}
	if err := work(); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id',$1,true)", caller.ActorID)
	return err
}

func sessionExpiryGuard(ctx context.Context, tx *sql.Tx, expiry int64) error {
	var valid bool
	err := tx.QueryRowContext(ctx, "SELECT $1::bigint > EXTRACT(epoch FROM pg_catalog.clock_timestamp())*1000", expiry).Scan(&valid)
	if err != nil || !valid {
		return ErrProjectSession
	}
	return nil
}

// Lock the account before the session, matching account-wide revocation.
// The initial digest lookup is not authority: the locked session must still
// have the same username, be live and remain within its original expiry.
func lockProjectSession(ctx context.Context, tx *sql.Tx, ns Namespace, digest string) (ProjectSessionBinding, error) {
	caller, _ := project.CallerFromContext(ctx)
	var binding ProjectSessionBinding
	err := withSessionActor(ctx, tx, func() error {
		if err := requireSessionAuthority(ctx, tx, ns); err != nil {
			return err
		}
		accounts, err := qualifiedRelation(ns, "_brain_session_accounts")
		if err != nil {
			return err
		}
		sessions, err := qualifiedRelation(ns, "_brain_access_sessions")
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT username FROM "+sessions+" WHERE digest=$1 AND NOT revoked", digest).Scan(&binding.Username); err != nil || !validSessionUsername(binding.Username) {
			return ErrProjectSession
		}
		var suspended bool
		if err := tx.QueryRowContext(ctx, "SELECT suspended FROM "+accounts+" WHERE username=$1 FOR SHARE", binding.Username).Scan(&suspended); err != nil || suspended {
			return ErrProjectSession
		}
		if err := tx.QueryRowContext(ctx, "SELECT expires_at_ms FROM "+sessions+" WHERE digest=$1 AND username=$2 AND NOT revoked FOR SHARE", digest, binding.Username).Scan(&binding.expiresAt); err != nil {
			return ErrProjectSession
		}
		return sessionExpiryGuard(ctx, tx, binding.expiresAt)
	})
	if err != nil {
		return ProjectSessionBinding{}, err
	}
	binding.ProjectID, binding.digest = caller.ProjectID, digest
	return binding, nil
}

// AuthenticateProjectSession returns a host-only binding, never a token.
// Subsequent effects must pin it again; authentication alone is not authority.
func (s *Store) AuthenticateProjectSession(ctx context.Context, expected ProjectPolicySnapshot, digest string, authorize func(ProjectPolicySnapshot) error) (ProjectSessionBinding, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ProjectSessionPrincipal || !validCredentialHex(digest, 32) || authorize == nil {
		return ProjectSessionBinding{}, ErrScopeRequired
	}
	var binding ProjectSessionBinding
	var expiry func() error
	err := s.WithinProjectPolicy(ctx, expected, func(current ProjectPolicySnapshot) error {
		if err := authorize(current); err != nil {
			return err
		}
		if expiry != nil {
			return expiry()
		}
		return nil
	}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		var err error
		binding, err = lockProjectSession(ctx, tx, ns, digest)
		if err == nil {
			expiry = func() error { return sessionExpiryGuard(ctx, tx, binding.expiresAt) }
		}
		return err
	})
	if err != nil {
		return ProjectSessionBinding{}, err
	}
	return binding, nil
}

type projectSessionContextKey struct{}

// WithPinnedProjectSession binds an authenticated session to the exact
// original user and project. A PostgreSQL policy pin is independently
// required when this context reaches a Store transaction.
func WithPinnedProjectSession(ctx context.Context, binding ProjectSessionBinding) (context.Context, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ProjectID != binding.ProjectID || caller.ActorID != binding.ActorID() ||
		!validSessionUsername(binding.Username) || !validCredentialHex(binding.digest, 32) || binding.expiresAt <= 0 ||
		ctx.Value(projectSessionContextKey{}) != nil {
		return nil, ErrScopeRequired
	}
	return context.WithValue(ctx, projectSessionContextKey{}, binding), nil
}

func lockPinnedProjectSession(ctx context.Context, tx *sql.Tx, ns Namespace, binding ProjectSessionBinding) (func() error, error) {
	current, err := lockProjectSession(ctx, tx, ns, binding.digest)
	if err != nil {
		return nil, err
	}
	if current != binding {
		return nil, ErrProjectSession
	}
	return func() error { return sessionExpiryGuard(ctx, tx, binding.expiresAt) }, nil
}

// RevokeProjectUserSessions atomically revokes every access session belonging
// to one account and optionally suspends the account. It is an independently
// authenticated operator operation under a reviewed durable policy revision.
func (s *Store) RevokeProjectUserSessions(ctx context.Context, expected ProjectPolicySnapshot, username string, suspend bool, authorize func(ProjectPolicySnapshot) error) (int64, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || !strings.HasPrefix(caller.ActorID, "operator:") || len(caller.ActorID) == len("operator:") || len(caller.ActorID) > 512 || !validSessionUsername(username) || (suspend && strings.HasPrefix(username, "guest-")) || authorize == nil {
		return 0, ErrScopeRequired
	}
	var revoked int64
	err := s.WithinProjectPolicy(ctx, expected, authorize, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		return withSessionActor(ctx, tx, func() error {
			if err := requireSessionAuthority(ctx, tx, ns); err != nil {
				return err
			}
			accounts, err := qualifiedRelation(ns, "_brain_session_accounts")
			if err != nil {
				return err
			}
			sessions, err := qualifiedRelation(ns, "_brain_access_sessions")
			if err != nil {
				return err
			}
			var suspended bool
			err = tx.QueryRowContext(ctx, "SELECT suspended FROM "+accounts+" WHERE username=$1 FOR UPDATE", username).Scan(&suspended)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrProjectSession
			}
			if err != nil {
				return err
			}
			if suspend && !suspended {
				if _, err := tx.ExecContext(ctx, "UPDATE "+accounts+" SET suspended=true WHERE username=$1", username); err != nil {
					return err
				}
			}
			result, err := tx.ExecContext(ctx, "UPDATE "+sessions+" SET revoked=true WHERE username=$1 AND NOT revoked", username)
			if err != nil {
				return err
			}
			revoked, err = result.RowsAffected()
			if err != nil {
				return err
			}
			return appendProjectSessionAudit(ctx, tx, ns, expected.Revision, caller.ActorID, username, suspend, revoked)
		})
	})
	if err != nil {
		return 0, err
	}
	return revoked, nil
}
