package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"brain/internal/project"
)

// ProjectPolicyPrincipal is reserved for the trusted host policy adapter.
// It is not a public route actor, worker identity or database login.
const ProjectPolicyPrincipal = "system:project-policy"

const maxProjectPolicyBytes = 1 << 20

var ErrProjectPolicy = errors.New("project policy unavailable or superseded")

// ProjectPolicySnapshot is a host-private, project-bound revision and
// policy document. The broker owns semantic validation of the document.
type ProjectPolicySnapshot struct {
	ProjectID string
	Revision  string
	Document  json.RawMessage
}

func projectPolicyPlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_project_policy")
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
	return []string{
		"CREATE TABLE IF NOT EXISTS " + table + " (singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton), revision UUID NOT NULL, document JSONB NOT NULL CHECK (jsonb_typeof(document)='object' AND octet_length(document::text)<=1048576))",
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_project_policy_host ON " + table,
		"CREATE POLICY _brain_project_policy_host ON " + table + " TO " + runtime + " USING (pg_catalog.current_setting('brain.actor_id',true)='" + ProjectPolicyPrincipal + "') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='" + ProjectPolicyPrincipal + "')",
		"REVOKE ALL ON " + table + " FROM PUBLIC, " + runtime + ", " + writer,
		"GRANT SELECT, INSERT ON " + table + " TO " + runtime,
		"GRANT UPDATE (revision,document) ON " + table + " TO " + runtime,
	}, nil
}

func validProjectPolicyDocument(document []byte) bool {
	body := bytes.TrimSpace(document)
	if len(document) > maxProjectPolicyBytes || len(body) == 0 || body[0] != '{' || !utf8.Valid(body) || !json.Valid(body) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	return uniqueCommandValue(decoder, commandJSONAny)
}

func readProjectPolicy(ctx context.Context, tx *sql.Tx, ns Namespace, projectID string, lock bool) (ProjectPolicySnapshot, error) {
	table, err := qualifiedRelation(ns, "_brain_project_policy")
	if err != nil {
		return ProjectPolicySnapshot{}, err
	}
	query := "SELECT revision,document FROM " + table + " WHERE singleton"
	if lock {
		query += " FOR SHARE"
	}
	var snapshot ProjectPolicySnapshot
	snapshot.ProjectID = projectID
	if err := tx.QueryRowContext(ctx, query).Scan(&snapshot.Revision, &snapshot.Document); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ProjectPolicySnapshot{}, ErrProjectPolicy
		}
		return ProjectPolicySnapshot{}, err
	}
	if !uuidPattern.MatchString(snapshot.Revision) || !validProjectPolicyDocument(snapshot.Document) {
		return ProjectPolicySnapshot{}, ErrProjectPolicy
	}
	return snapshot, nil
}

// LoadProjectPolicy is a point-in-time host-only read. An absent policy
// is denied, never synthesized from a process-local installation cache.
func (s *Store) LoadProjectPolicy(ctx context.Context, guard func() error) (ProjectPolicySnapshot, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ProjectPolicyPrincipal || guard == nil {
		return ProjectPolicySnapshot{}, ErrScopeRequired
	}
	if err := guard(); err != nil {
		return ProjectPolicySnapshot{}, err
	}
	var snapshot ProjectPolicySnapshot
	err := s.withinProject(ctx, sql.TxOptions{Isolation: sql.LevelReadCommitted}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		var err error
		snapshot, err = readProjectPolicy(ctx, tx, ns, caller.ProjectID, true)
		return err
	}, guard)
	if err != nil {
		return ProjectPolicySnapshot{}, err
	}
	return snapshot, nil
}

// ReplaceProjectPolicy creates the initial snapshot only when expected is
// empty and no snapshot exists. Otherwise it performs a revision CAS. Never
// silently overwrite another host's lifecycle or grant update.
func (s *Store) ReplaceProjectPolicy(ctx context.Context, expected string, document json.RawMessage, guard func() error) (ProjectPolicySnapshot, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID != ProjectPolicyPrincipal || guard == nil {
		return ProjectPolicySnapshot{}, ErrScopeRequired
	}
	if (expected != "" && !uuidPattern.MatchString(expected)) || !validProjectPolicyDocument(document) {
		return ProjectPolicySnapshot{}, ErrProjectPolicy
	}
	document = bytes.Clone(document)
	if err := guard(); err != nil {
		return ProjectPolicySnapshot{}, err
	}
	revision, err := newBulkRecordID()
	if err != nil {
		return ProjectPolicySnapshot{}, err
	}
	var snapshot ProjectPolicySnapshot
	err = s.withinProject(ctx, sql.TxOptions{Isolation: sql.LevelReadCommitted}, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := qualifiedRelation(ns, "_brain_project_policy")
		if err != nil {
			return err
		}
		snapshot.ProjectID = caller.ProjectID
		if expected == "" {
			err = tx.QueryRowContext(ctx, "INSERT INTO "+table+" (revision,document) VALUES ($1::uuid,$2::jsonb) ON CONFLICT (singleton) DO NOTHING RETURNING revision,document", revision, string(document)).Scan(&snapshot.Revision, &snapshot.Document)
		} else {
			err = tx.QueryRowContext(ctx, "UPDATE "+table+" SET revision=$1::uuid,document=$2::jsonb WHERE singleton AND revision=$3::uuid RETURNING revision,document", revision, string(document), expected).Scan(&snapshot.Revision, &snapshot.Document)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return ErrProjectPolicy
		}
		return err
	}, guard)
	if err != nil {
		return ProjectPolicySnapshot{}, err
	}
	return snapshot, nil
}

type projectPolicyContextKey struct{}

type projectPolicyPin struct {
	caller    project.Caller
	revision  string
	authorize func(ProjectPolicySnapshot) error
}

// WithPinnedProjectPolicy binds an already loaded policy revision to trusted
// host transaction context. All Store transactions using this context check
// the pinned revision before work and at commit. A pin cannot be rebound to
// a different project or actor, and is never decoded from an RPC payload.
func WithPinnedProjectPolicy(ctx context.Context, expected ProjectPolicySnapshot, authorize func(ProjectPolicySnapshot) error) (context.Context, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || caller.ActorID == ProjectPolicyPrincipal || caller.ProjectID != expected.ProjectID || !uuidPattern.MatchString(expected.Revision) || authorize == nil {
		return nil, ErrScopeRequired
	}
	if ctx.Value(projectPolicyContextKey{}) != nil {
		return nil, ErrScopeRequired
	}
	return context.WithValue(ctx, projectPolicyContextKey{}, projectPolicyPin{caller: caller, revision: expected.Revision, authorize: authorize}), nil
}

func (pin projectPolicyPin) lock(ctx context.Context, tx *sql.Tx, ns Namespace) (func() error, error) {
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id',$1,true)", ProjectPolicyPrincipal); err != nil {
		return nil, err
	}
	snapshot, err := readProjectPolicy(ctx, tx, ns, pin.caller.ProjectID, true)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_catalog.set_config('brain.actor_id',$1,true)", pin.caller.ActorID); err != nil {
		return nil, err
	}
	if snapshot.Revision != pin.revision {
		return nil, ErrProjectPolicy
	}
	recheck := func() error {
		copy := snapshot
		copy.Document = bytes.Clone(snapshot.Document)
		return pin.authorize(copy)
	}
	if err := recheck(); err != nil {
		return nil, err
	}
	return recheck, nil
}

// WithinProjectPolicy checks a pinned project revision and holds a shared
// row lock through the application effect and final broker authorization.
// Independent policy writers must wait for that transaction to finish.
// The SQL actor is restored before application work runs. This callback
// is trusted host code, not a worker RPC or arbitrary application SQL API.
func (s *Store) WithinProjectPolicy(ctx context.Context, expected ProjectPolicySnapshot, authorize func(ProjectPolicySnapshot) error, work func(context.Context, *sql.Tx, Namespace) error) error {
	if work == nil {
		return ErrScopeRequired
	}
	pinned, err := WithPinnedProjectPolicy(ctx, expected, authorize)
	if err != nil {
		return err
	}
	return s.WithinProject(pinned, false, work, func() error { return nil })
}
