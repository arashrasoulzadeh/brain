package database

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"brain/internal/project"
)

// ServerCredentialPrincipal is reserved for trusted host storage adapters.
// It is not a public route actor, a PostgreSQL login or a function principal.
const ServerCredentialPrincipal = "host:database-server-credentials"

var ErrServerCredential = errors.New("database server credential denied")

type ServerCredentialGrant struct {
	Database     string   `json:"database"`
	Table        string   `json:"table"`
	Operation    string   `json:"operation"`
	ReadColumns  []string `json:"read_columns,omitempty"`
	WriteColumns []string `json:"write_columns,omitempty"`
}

// ServerCredentialBinding contains only host-private, non-secret references.
// It is never authority by itself; check the current durable row on every use.
type ServerCredentialBinding struct {
	ProjectID  string
	ID         string
	Generation int64
}

func serverCredentialPlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	owner, err := QuoteIdentifier(ns.Owner)
	if err != nil {
		return nil, err
	}
	writer, err := QuoteIdentifier(ns.Writer)
	if err != nil {
		return nil, err
	}
	return []string{
		"CREATE TABLE IF NOT EXISTS " + table + " (id TEXT PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'), digest TEXT NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'), generation BIGINT NOT NULL CHECK (generation>0), scope JSONB NOT NULL CHECK (jsonb_typeof(scope)='array' AND octet_length(scope::text)<=65536), expires_at TIMESTAMPTZ NOT NULL, revoked BOOLEAN NOT NULL DEFAULT false)",
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_credential_host ON " + table,
		"CREATE POLICY _brain_credential_host ON " + table + " TO " + runtime + " USING (pg_catalog.current_setting('brain.actor_id',true)='" + ServerCredentialPrincipal + "') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='" + ServerCredentialPrincipal + "')",
		"DROP POLICY IF EXISTS _brain_credential_retired_owner ON " + table,
		"CREATE POLICY _brain_credential_retired_owner ON " + table + " FOR SELECT TO " + owner + " USING (revoked)",
		"DROP POLICY IF EXISTS _brain_credential_inventory_owner ON " + table,
		"CREATE POLICY _brain_credential_inventory_owner ON " + table + " FOR SELECT TO " + owner + " USING (true)",
		"DROP POLICY IF EXISTS _brain_credential_revoke_owner ON " + table,
		"CREATE POLICY _brain_credential_revoke_owner ON " + table + " FOR UPDATE TO " + owner + " USING (NOT revoked) WITH CHECK (revoked)",
		"REVOKE ALL ON " + table + " FROM PUBLIC, " + runtime + ", " + writer,
		"GRANT SELECT, INSERT ON " + table + " TO " + runtime,
		"GRANT UPDATE (digest,generation,expires_at,revoked) ON " + table + " TO " + runtime,
	}, nil
}

func validServerCredentialGrant(g ServerCredentialGrant) bool {
	if (g.Database != "database" && g.Database != "tables") || !identifier.MatchString(g.Table) || strings.HasPrefix(g.Table, "_brain_") {
		return false
	}
	switch g.Operation {
	case "read":
		if len(g.ReadColumns) == 0 || len(g.WriteColumns) != 0 {
			return false
		}
	case "insert", "update":
		if len(g.WriteColumns) == 0 {
			return false
		}
	case "delete":
		if len(g.WriteColumns) != 0 {
			return false
		}
	default:
		return false
	}
	for _, columns := range [][]string{g.ReadColumns, g.WriteColumns} {
		if len(columns) > 128 {
			return false
		}
		seen := map[string]bool{}
		for _, column := range columns {
			if !identifier.MatchString(column) || seen[column] {
				return false
			}
			seen[column] = true
		}
	}
	for _, column := range g.WriteColumns {
		if column == "id" || strings.HasPrefix(column, "_brain_") {
			return false
		}
	}
	return true
}

func validateServerCredentialScope(scope []ServerCredentialGrant) bool {
	if len(scope) == 0 || len(scope) > 128 {
		return false
	}
	seen := map[[3]string]bool{}
	for _, grant := range scope {
		key := [3]string{grant.Database, grant.Table, grant.Operation}
		if !validServerCredentialGrant(grant) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// Both the stored and requested scopes have already been validated.
func serverCredentialContains(scope []ServerCredentialGrant, request ServerCredentialGrant) bool {
	for _, grant := range scope {
		if grant.Database != request.Database || grant.Table != request.Table || grant.Operation != request.Operation {
			continue
		}
		for _, column := range request.ReadColumns {
			if !slices.Contains(grant.ReadColumns, column) {
				return false
			}
		}
		for _, column := range request.WriteColumns {
			if !slices.Contains(grant.WriteColumns, column) {
				return false
			}
		}
		return true
	}
	return false
}

// The durable JSONB representation must use the exact issued grant keys.
// Go's struct decoder otherwise ignores unknown fields and accepts case
// aliases, which can interpret corrupt storage as an authorized grant.
func decodeStoredServerCredentialScope(encoded []byte) []ServerCredentialGrant {
	if len(encoded) > 65536 {
		return nil
	}
	var fields []map[string]json.RawMessage
	if json.Unmarshal(encoded, &fields) != nil || len(fields) == 0 || len(fields) > 128 {
		return nil
	}
	for _, grant := range fields {
		for key := range grant {
			switch key {
			case "database", "table", "operation", "read_columns", "write_columns":
			default:
				return nil
			}
		}
	}
	var scope []ServerCredentialGrant
	if json.Unmarshal(encoded, &scope) != nil || !validateServerCredentialScope(scope) {
		return nil
	}
	return scope
}

func allowsStoredServerCredentialScope(encoded []byte, requests []ServerCredentialGrant) bool {
	scope := decodeStoredServerCredentialScope(encoded)
	if scope == nil || !validateServerCredentialScope(requests) {
		return false
	}
	for _, request := range requests {
		if !serverCredentialContains(scope, request) {
			return false
		}
	}
	return true
}

func credentialHex(size int) (string, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return "", ErrUnavailable
	}
	return hex.EncodeToString(data), nil
}

func validCredentialHex(value string, size int) bool {
	if len(value) != size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

func serverCredentialDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func validServerCredentialTTL(ttl time.Duration) bool {
	return ttl >= time.Second && ttl <= 90*24*time.Hour && ttl%time.Second == 0
}

func (s *Store) withServerCredentials(ctx context.Context, readOnly bool, guard func() error, work func(context.Context, *sql.Tx, string) error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ServerCredentialPrincipal || guard == nil {
		return ErrScopeRequired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := guard(); err != nil {
		return err
	}
	// Authorization can take time or cancel the caller itself. Do not
	// acquire a database connection once that authority has ended.
	if err := ctx.Err(); err != nil {
		return err
	}
	var recheck func() error
	// Credential rechecks must observe changes committed after admission, even
	// when the pool defaults to repeatable read or serializable isolation.
	return s.withinProject(ctx, sql.TxOptions{ReadOnly: readOnly, Isolation: sql.LevelReadCommitted}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_server_credentials")
		if err != nil {
			return err
		}
		if err := work(ctx, tx, table); err != nil {
			return err
		}
		// Read-only credential operations must see the current durable row
		// again after the external commit guard has run. Never replay writes.
		if readOnly {
			recheck = func() error { return work(ctx, tx, table) }
		}
		return nil
	}, func() error {
		if err := guard(); err != nil {
			return err
		}
		if recheck != nil {
			return recheck()
		}
		return nil
	})
}

// IssueServerCredential returns the bearer once, only after durable commit.
// The caller must be a trusted host adapter with an independent operator guard.
func (s *Store) IssueServerCredential(ctx context.Context, scope []ServerCredentialGrant, ttl time.Duration, guard func() error) (ServerCredentialBinding, string, error) {
	if !validServerCredentialTTL(ttl) || !validateServerCredentialScope(scope) {
		return ServerCredentialBinding{}, "", ErrServerCredential
	}
	encoded, err := json.Marshal(scope)
	if err != nil || len(encoded) > 60000 {
		return ServerCredentialBinding{}, "", ErrServerCredential
	}
	id, err := credentialHex(16)
	if err != nil {
		return ServerCredentialBinding{}, "", err
	}
	secret, err := credentialHex(32)
	if err != nil {
		return ServerCredentialBinding{}, "", err
	}
	token := id + "." + secret
	err = s.withServerCredentials(ctx, false, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" (id,digest,generation,scope,expires_at) VALUES ($1,$2,1,$3::jsonb,pg_catalog.clock_timestamp()+$4*interval '1 second')", id, serverCredentialDigest(token), string(encoded), int64(ttl/time.Second))
		if err != nil {
			return ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return ServerCredentialBinding{}, "", err
	}
	caller, _ := project.CallerFromContext(ctx)
	return ServerCredentialBinding{ProjectID: caller.ProjectID, ID: id, Generation: 1}, token, nil
}

func (s *Store) AuthenticateServerCredential(ctx context.Context, token string, guard func() error) (ServerCredentialBinding, error) {
	id, secret, ok := strings.Cut(token, ".")
	if !ok || !validCredentialHex(id, 16) || !validCredentialHex(secret, 32) {
		return ServerCredentialBinding{}, ErrServerCredential
	}
	var generation int64
	err := s.withServerCredentials(ctx, true, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		var digest string
		err := tx.QueryRowContext(ctx, "SELECT digest,generation FROM "+table+" WHERE id=$1 AND NOT revoked AND expires_at>pg_catalog.clock_timestamp()", id).Scan(&digest, &generation)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrServerCredential
		}
		if err != nil {
			return ErrUnavailable
		}
		if subtle.ConstantTimeCompare([]byte(digest), []byte(serverCredentialDigest(token))) != 1 {
			return ErrServerCredential
		}
		return nil
	})
	if err != nil {
		return ServerCredentialBinding{}, err
	}
	caller, _ := project.CallerFromContext(ctx)
	return ServerCredentialBinding{ProjectID: caller.ProjectID, ID: id, Generation: generation}, nil
}

func validServerCredentialBinding(ctx context.Context, binding ServerCredentialBinding) bool {
	caller, ok := project.CallerFromContext(ctx)
	return ok && caller.ProjectID == binding.ProjectID && validCredentialHex(binding.ID, 16) && binding.Generation > 0
}

// CheckServerCredential checks a complete, host-derived column footprint.
// This is a point-in-time check, not an atomic fence for another transaction.
func (s *Store) CheckServerCredential(ctx context.Context, binding ServerCredentialBinding, request ServerCredentialGrant, guard func() error) error {
	if !validServerCredentialBinding(ctx, binding) || !validServerCredentialGrant(request) {
		return ErrServerCredential
	}
	requests := cloneServerCredentialScope([]ServerCredentialGrant{request})
	return s.withServerCredentials(ctx, true, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		return checkServerCredentialRow(ctx, tx, table, binding, requests, false)
	})
}

func readServerCredentialRow(ctx context.Context, tx *sql.Tx, table string, binding ServerCredentialBinding, lock bool) ([]byte, error) {
	query := "SELECT scope FROM " + table + " WHERE id=$1 AND generation=$2 AND NOT revoked AND expires_at>pg_catalog.clock_timestamp()"
	if lock {
		query += " FOR SHARE"
	}
	var encoded []byte
	err := tx.QueryRowContext(ctx, query, binding.ID, binding.Generation).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServerCredential
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	return encoded, nil
}

func checkServerCredentialRow(ctx context.Context, tx *sql.Tx, table string, binding ServerCredentialBinding, requests []ServerCredentialGrant, lock bool) error {
	encoded, err := readServerCredentialRow(ctx, tx, table, binding, lock)
	if err != nil {
		return err
	}
	if !allowsStoredServerCredentialScope(encoded, requests) {
		return ErrServerCredential
	}
	return nil
}

// RotateServerCredential replaces the secret and generation atomically.
// The initial primitive deliberately has no overlap window.
func (s *Store) RotateServerCredential(ctx context.Context, binding ServerCredentialBinding, ttl time.Duration, guard func() error) (ServerCredentialBinding, string, error) {
	if !validServerCredentialBinding(ctx, binding) || !validServerCredentialTTL(ttl) {
		return ServerCredentialBinding{}, "", ErrServerCredential
	}
	secret, err := credentialHex(32)
	if err != nil {
		return ServerCredentialBinding{}, "", err
	}
	token := binding.ID + "." + secret
	err = s.withServerCredentials(ctx, false, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		err := tx.QueryRowContext(ctx, "UPDATE "+table+" SET digest=$1,generation=generation+1,expires_at=pg_catalog.clock_timestamp()+$2*interval '1 second' WHERE id=$3 AND generation=$4 AND NOT revoked AND expires_at>pg_catalog.clock_timestamp() RETURNING generation", serverCredentialDigest(token), int64(ttl/time.Second), binding.ID, binding.Generation).Scan(&binding.Generation)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrServerCredential
		}
		if err != nil {
			return ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return ServerCredentialBinding{}, "", err
	}
	return binding, token, nil
}

// RevokeServerCredential revokes the logical credential across all generations.
func (s *Store) RevokeServerCredential(ctx context.Context, id string, guard func() error) error {
	if !validCredentialHex(id, 16) {
		return ErrServerCredential
	}
	return s.withServerCredentials(ctx, false, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		result, err := tx.ExecContext(ctx, "UPDATE "+table+" SET revoked=true WHERE id=$1", id)
		if err != nil {
			return ErrUnavailable
		}
		count, err := result.RowsAffected()
		if err != nil {
			return ErrUnavailable
		}
		if count != 1 {
			return ErrServerCredential
		}
		return nil
	})
}
