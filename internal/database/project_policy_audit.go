package database

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

// projectPolicyAuditPlan records committed policy revisions without copying
// configuration or access rules. The owner-controlled trigger also prevents
// a runtime writer from reusing a revision or changing a pinned document
// without changing its revision.
func projectPolicyAuditPlan(ns Namespace) ([]string, error) {
	policy, err := qualifiedRelation(ns, "_brain_project_policy")
	if err != nil {
		return nil, err
	}
	audit, err := qualifiedRelation(ns, "_brain_project_policy_audit")
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(ns, "_brain_capture_project_policy_audit")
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
		"CREATE TABLE IF NOT EXISTS " + audit + ` (
sequence BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
revision UUID NOT NULL UNIQUE,
previous_revision UUID,
action TEXT NOT NULL CHECK (action IN ('seed','baseline','replace')),
occurred_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
CHECK ((action='replace' AND previous_revision IS NOT NULL AND previous_revision<>revision)
OR (action IN ('seed','baseline') AND previous_revision IS NULL)))`,
		"REVOKE ALL ON " + audit + " FROM PUBLIC, " + runtime + ", " + writer,
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $brain$
BEGIN
  IF TG_TABLE_SCHEMA <> '` + ns.Schema + `' OR TG_TABLE_NAME <> '_brain_project_policy' THEN
    RAISE EXCEPTION 'invalid policy audit source';
  END IF;
  IF TG_OP = 'INSERT' THEN
    INSERT INTO ` + audit + ` (revision,action) VALUES (NEW.revision,'seed');
  ELSIF TG_OP = 'UPDATE' THEN
    IF NEW.revision = OLD.revision THEN
      RAISE EXCEPTION 'policy revision must change' USING ERRCODE='23514';
    END IF;
    -- Upgraded projects may have an existing revision that predates auditing.
    -- Record it once, without claiming to know its original creation time.
    IF NOT EXISTS (SELECT 1 FROM ` + audit + ` WHERE revision=OLD.revision) THEN
      INSERT INTO ` + audit + ` (revision,action) VALUES (OLD.revision,'baseline');
    END IF;
    INSERT INTO ` + audit + ` (revision,previous_revision,action)
      VALUES (NEW.revision,OLD.revision,'replace');
  END IF;
  RETURN NULL;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC, " + runtime + ", " + writer,
		"DROP TRIGGER IF EXISTS _brain_project_policy_audit ON " + policy,
		"CREATE TRIGGER _brain_project_policy_audit AFTER INSERT OR UPDATE ON " + policy + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
	}, nil
}

// ProjectPolicyAuditEvent contains only revision metadata. Sequence is a
// decimal string so JSON clients do not lose precision.
type ProjectPolicyAuditEvent struct {
	Sequence         string    `json:"sequence"`
	Revision         string    `json:"revision"`
	PreviousRevision string    `json:"previous_revision,omitempty"`
	Action           string    `json:"action"`
	OccurredAt       time.Time `json:"occurred_at"`
}

type ProjectPolicyAuditPage struct {
	Events []ProjectPolicyAuditEvent `json:"events"`
	Next   string                    `json:"next"`
	More   bool                      `json:"more"`
}

// ReviewProjectPolicyAudit is a trusted offline schema-owner read. It
// remains available for inactive projects, and never selects policy bodies.
func ReviewProjectPolicyAudit(ctx context.Context, migration *sql.DB, projectID string, after int64, limit int) (ProjectPolicyAuditPage, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return ProjectPolicyAuditPage{}, ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return ProjectPolicyAuditPage{}, err
	}
	defer tx.Rollback()
	audit, err := qualifiedRelation(ns, "_brain_project_policy_audit")
	if err != nil {
		return ProjectPolicyAuditPage{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT sequence,revision,COALESCE(previous_revision::text,''),action,occurred_at FROM "+audit+" WHERE sequence>$1 ORDER BY sequence LIMIT $2", after, limit+1)
	if err != nil {
		return ProjectPolicyAuditPage{}, ErrUnavailable
	}
	defer rows.Close()
	page := ProjectPolicyAuditPage{Events: make([]ProjectPolicyAuditEvent, 0, limit), Next: strconv.FormatInt(after, 10)}
	for rows.Next() {
		var event ProjectPolicyAuditEvent
		var sequence int64
		if err := rows.Scan(&sequence, &event.Revision, &event.PreviousRevision, &event.Action, &event.OccurredAt); err != nil {
			return ProjectPolicyAuditPage{}, ErrUnavailable
		}
		if len(page.Events) == limit {
			page.More = true
			break
		}
		event.Sequence = strconv.FormatInt(sequence, 10)
		event.OccurredAt = event.OccurredAt.UTC()
		page.Events = append(page.Events, event)
		page.Next = event.Sequence
	}
	if err := rows.Err(); err != nil {
		return ProjectPolicyAuditPage{}, ErrUnavailable
	}
	if err := rows.Close(); err != nil {
		return ProjectPolicyAuditPage{}, ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return ProjectPolicyAuditPage{}, ErrUnavailable
	}
	return page, nil
}
