package database

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

func projectSessionAuditPlan(ns Namespace) ([]string, error) {
	table, err := qualifiedRelation(ns, "_brain_session_audit")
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
		"CREATE TABLE IF NOT EXISTS " + table + ` (
sequence BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
policy_revision UUID NOT NULL,
operator_id TEXT NOT NULL CHECK (operator_id LIKE 'operator:%' AND length(operator_id)>9 AND octet_length(operator_id)<=512),
username TEXT NOT NULL CHECK (username ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$'),
action TEXT NOT NULL CHECK (action IN ('revoke','suspend')),
revoked BIGINT NOT NULL CHECK (revoked>=0),
occurred_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS _brain_session_audit_append ON " + table,
		"CREATE POLICY _brain_session_audit_append ON " + table + " FOR INSERT TO " + runtime + " WITH CHECK (pg_catalog.current_setting('brain.actor_id',true)='" + ProjectSessionPrincipal + "')",
		"REVOKE ALL ON " + table + " FROM PUBLIC, " + runtime + ", " + writer,
		"GRANT INSERT (policy_revision,operator_id,username,action,revoked) ON " + table + " TO " + runtime,
	}, nil
}

func appendProjectSessionAudit(ctx context.Context, tx *sql.Tx, ns Namespace, revision, actor, username string, suspend bool, revoked int64) error {
	table, err := qualifiedRelation(ns, "_brain_session_audit")
	if err != nil {
		return err
	}
	action := "revoke"
	if suspend {
		action = "suspend"
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO "+table+" (policy_revision,operator_id,username,action,revoked) VALUES ($1::uuid,$2,$3,$4,$5)", revision, actor, username, action, revoked)
	return err
}

type ProjectSessionAuditEvent struct {
	Sequence       string    `json:"sequence"`
	PolicyRevision string    `json:"policy_revision"`
	OperatorID     string    `json:"operator_id"`
	Username       string    `json:"username"`
	Action         string    `json:"action"`
	Revoked        string    `json:"revoked"`
	OccurredAt     time.Time `json:"occurred_at"`
}

type ProjectSessionAuditPage struct {
	Events []ProjectSessionAuditEvent `json:"events"`
	Next   string                     `json:"next"`
	More   bool                       `json:"more"`
}

// ReviewProjectSessionAudit is a trusted schema-owner review, including for
// inactive projects. No session digest or bearer is stored in this journal.
func ReviewProjectSessionAudit(ctx context.Context, migration *sql.DB, projectID string, after int64, limit int) (ProjectSessionAuditPage, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return ProjectSessionAuditPage{}, ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return ProjectSessionAuditPage{}, err
	}
	defer tx.Rollback()
	table, err := qualifiedRelation(ns, "_brain_session_audit")
	if err != nil {
		return ProjectSessionAuditPage{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT sequence,policy_revision,operator_id,username,action,revoked,occurred_at FROM "+table+" WHERE sequence>$1 ORDER BY sequence LIMIT $2", after, limit+1)
	if err != nil {
		return ProjectSessionAuditPage{}, ErrUnavailable
	}
	defer rows.Close()
	page := ProjectSessionAuditPage{Events: make([]ProjectSessionAuditEvent, 0, limit), Next: strconv.FormatInt(after, 10)}
	for rows.Next() {
		var event ProjectSessionAuditEvent
		var sequence, revoked int64
		if err := rows.Scan(&sequence, &event.PolicyRevision, &event.OperatorID, &event.Username, &event.Action, &revoked, &event.OccurredAt); err != nil {
			return ProjectSessionAuditPage{}, ErrUnavailable
		}
		if len(page.Events) == limit {
			page.More = true
			break
		}
		event.Sequence, event.Revoked = strconv.FormatInt(sequence, 10), strconv.FormatInt(revoked, 10)
		event.OccurredAt = event.OccurredAt.UTC()
		page.Events = append(page.Events, event)
		page.Next = event.Sequence
	}
	if err := rows.Err(); err != nil {
		return ProjectSessionAuditPage{}, ErrUnavailable
	}
	if err := rows.Close(); err != nil {
		return ProjectSessionAuditPage{}, ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return ProjectSessionAuditPage{}, ErrUnavailable
	}
	return page, nil
}
