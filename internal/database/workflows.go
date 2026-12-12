package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const MaxWorkflowSteps = 32

var (
	ErrWorkflowInvalid  = errors.New("invalid durable workflow definition or transition")
	ErrApprovalConflict = errors.New("workflow approval requires distinct approver and pending state")
)

type WorkflowStepSpec struct {
	Name             string `json:"name"`
	Kind             string `json:"kind"` // "function" or "approval"
	FunctionName     string `json:"function_name,omitempty"`
	PublishedVersion int    `json:"published_version,omitempty"`
}

type WorkflowDefinition struct {
	WorkflowName string             `json:"workflow_name"`
	Version      int                `json:"version"`
	Steps        []WorkflowStepSpec `json:"steps"`
	Enabled      bool               `json:"enabled"`
}

type WorkflowRun struct {
	RunID           string          `json:"run_id"`
	WorkflowName    string          `json:"workflow_name"`
	WorkflowVersion int             `json:"workflow_version"`
	Requester       string          `json:"requester"`
	IdempotencyKey  string          `json:"idempotency_key"`
	State           string          `json:"state"`
	CurrentStep     int             `json:"current_step"`
	Input           json.RawMessage `json:"input"`
	Output          json.RawMessage `json:"output,omitempty"`
	ErrorCode       string          `json:"error_code,omitempty"`
}

type WorkflowStepRecord struct {
	RunID       string          `json:"run_id"`
	StepIndex   int             `json:"step_index"`
	StepName    string          `json:"step_name"`
	StepKind    string          `json:"step_kind"`
	State       string          `json:"state"`
	Input       json.RawMessage `json:"input,omitempty"`
	Output      json.RawMessage `json:"output,omitempty"`
	Attempt     int             `json:"attempt"`
	CompletedAt time.Time       `json:"completed_at,omitempty"`
}

type WorkflowApproval struct {
	ApprovalID string    `json:"approval_id"`
	RunID      string    `json:"run_id"`
	StepIndex  int       `json:"step_index"`
	Requester  string    `json:"requester"`
	Approver   string    `json:"approver,omitempty"`
	Decision   string    `json:"decision"`
	Reason     string    `json:"reason,omitempty"`
	DecidedAt  time.Time `json:"decided_at,omitempty"`
}

func workflowPlan(ns Namespace) ([]string, error) {
	defs, err := qualifiedRelation(ns, "_brain_workflows")
	if err != nil {
		return nil, err
	}
	runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
	if err != nil {
		return nil, err
	}
	steps, err := qualifiedRelation(ns, "_brain_workflow_steps")
	if err != nil {
		return nil, err
	}
	approvals, err := qualifiedRelation(ns, "_brain_workflow_approvals")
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
	policyCond := `pg_catalog.current_setting('brain.actor_id',true)='` + FunctionTriggerPrincipal + `'`
	plan := []string{
		"CREATE TABLE IF NOT EXISTS " + defs + ` (
 workflow_name TEXT NOT NULL CHECK (workflow_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 version INTEGER NOT NULL CHECK (version > 0),
 definition_json JSONB NOT NULL CHECK (jsonb_typeof(definition_json)='object' AND octet_length(definition_json::text)<=65536),
 enabled BOOLEAN NOT NULL DEFAULT true,
 created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
 PRIMARY KEY (workflow_name, version))`,
		"CREATE TABLE IF NOT EXISTS " + runs + ` (
 run_id TEXT PRIMARY KEY CHECK (run_id ~ '^[0-9a-f-]{16,64}$'),
 workflow_name TEXT NOT NULL CHECK (workflow_name ~ '^[A-Za-z0-9_-]{1,64}$'),
 workflow_version INTEGER NOT NULL CHECK (workflow_version > 0),
 requester TEXT NOT NULL CHECK (length(requester) BETWEEN 1 AND 256),
 idempotency_key TEXT NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 1 AND 160),
 state TEXT NOT NULL CHECK (state IN ('running','awaiting_approval','completed','failed','rejected','cancelled')),
 current_step INTEGER NOT NULL DEFAULT 0 CHECK (current_step >= 0),
 input_json JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(input_json)='object' AND octet_length(input_json::text)<=65536),
 output_json JSONB CHECK (output_json IS NULL OR octet_length(output_json::text)<=65536),
 error_code TEXT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp())`,
		"CREATE TABLE IF NOT EXISTS " + steps + ` (
 run_id TEXT NOT NULL REFERENCES ` + runs + ` (run_id) ON DELETE CASCADE,
 step_index INTEGER NOT NULL CHECK (step_index >= 0 AND step_index < 32),
 step_name TEXT NOT NULL CHECK (length(step_name) BETWEEN 1 AND 64),
 step_kind TEXT NOT NULL CHECK (step_kind IN ('function','approval')),
 state TEXT NOT NULL CHECK (state IN ('pending','completed','failed','rejected')),
 input_json JSONB NOT NULL DEFAULT '{}'::jsonb,
 output_json JSONB,
 attempt INTEGER NOT NULL DEFAULT 1 CHECK (attempt >= 1),
 completed_at TIMESTAMPTZ,
 PRIMARY KEY (run_id, step_index))`,
		"CREATE TABLE IF NOT EXISTS " + approvals + ` (
 approval_id TEXT PRIMARY KEY CHECK (approval_id ~ '^[0-9a-f-]{16,64}$'),
 run_id TEXT NOT NULL REFERENCES ` + runs + ` (run_id) ON DELETE CASCADE,
 step_index INTEGER NOT NULL CHECK (step_index >= 0 AND step_index < 32),
 requester TEXT NOT NULL CHECK (length(requester) BETWEEN 1 AND 256),
 approver TEXT,
 decision TEXT NOT NULL DEFAULT 'pending' CHECK (decision IN ('pending','approved','rejected')),
 reason TEXT,
 decided_at TIMESTAMPTZ,
 UNIQUE (run_id, step_index))`,
	}
	for _, rel := range []string{defs, runs, steps, approvals} {
		plan = append(plan,
			"ALTER TABLE "+rel+" ENABLE ROW LEVEL SECURITY",
			"ALTER TABLE "+rel+" FORCE ROW LEVEL SECURITY",
			"DROP POLICY IF EXISTS _brain_workflow_host ON "+rel,
			"CREATE POLICY _brain_workflow_host ON "+rel+" TO "+runtime+" USING ("+policyCond+") WITH CHECK ("+policyCond+")",
			"REVOKE ALL ON "+rel+" FROM PUBLIC, "+runtime+", "+writer,
			"GRANT SELECT, INSERT, UPDATE, DELETE ON "+rel+" TO "+runtime,
		)
	}
	return plan, nil
}

func validateWorkflowDefinition(def WorkflowDefinition) error {
	if !keyPattern.MatchString(def.WorkflowName) || def.Version < 1 || len(def.Steps) == 0 || len(def.Steps) > MaxWorkflowSteps {
		return ErrWorkflowInvalid
	}
	seen := map[string]bool{}
	for _, s := range def.Steps {
		if !keyPattern.MatchString(s.Name) || seen[s.Name] {
			return ErrWorkflowInvalid
		}
		seen[s.Name] = true
		switch s.Kind {
		case "function":
			if !keyPattern.MatchString(s.FunctionName) || s.PublishedVersion < 1 {
				return ErrWorkflowInvalid
			}
		case "approval":
		default:
			return ErrWorkflowInvalid
		}
	}
	return nil
}

func (s *Store) SaveWorkflowDefinition(ctx context.Context, def WorkflowDefinition, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil {
		return ErrScopeRequired
	}
	if err := validateWorkflowDefinition(def); err != nil {
		return err
	}
	raw, err := json.Marshal(def)
	if err != nil {
		return ErrWorkflowInvalid
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		defs, err := qualifiedRelation(ns, "_brain_workflows")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO `+defs+` (workflow_name,version,definition_json,enabled)
 VALUES ($1,$2,$3::jsonb,$4)
 ON CONFLICT (workflow_name,version) DO UPDATE SET definition_json=EXCLUDED.definition_json, enabled=EXCLUDED.enabled`,
			def.WorkflowName, def.Version, string(raw), def.Enabled)
		return err
	}, guard)
}

func (s *Store) GetWorkflowDefinition(ctx context.Context, name string, version int, guard func() error) (WorkflowDefinition, error) {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(name) || version < 1 {
		return WorkflowDefinition{}, ErrWorkflowInvalid
	}
	var out WorkflowDefinition
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		defs, err := qualifiedRelation(ns, "_brain_workflows")
		if err != nil {
			return err
		}
		var raw string
		var enabled bool
		err = tx.QueryRowContext(ctx, "SELECT definition_json::text, enabled FROM "+defs+" WHERE workflow_name=$1 AND version=$2", name, version).Scan(&raw, &enabled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return ErrSchemaDrift
		}
		out.Enabled = enabled
		return nil
	}, guard)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	return out, nil
}

func normalizeWorkflowInput(input json.RawMessage) (json.RawMessage, error) {
	if len(input) == 0 {
		return json.RawMessage(`{}`), nil
	}
	trimmed := bytes.TrimSpace(input)
	if len(input) > 65536 || len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, ErrWorkflowInvalid
	}
	return input, nil
}

// StartWorkflowRun starts or idempotently returns a durable workflow run.
func (s *Store) StartWorkflowRun(ctx context.Context, workflowName string, version int, requester, idempotencyKey string, input json.RawMessage, guard func() error) (WorkflowRun, error) {
	if !functionTriggerContext(ctx) || guard == nil || !keyPattern.MatchString(workflowName) || version < 1 ||
		strings.TrimSpace(requester) == "" || idempotencyKey == "" || len(idempotencyKey) > 160 {
		return WorkflowRun{}, ErrWorkflowInvalid
	}
	input, err := normalizeWorkflowInput(input)
	if err != nil {
		return WorkflowRun{}, err
	}
	runID, err := newBulkRecordID()
	if err != nil {
		return WorkflowRun{}, err
	}
	var out WorkflowRun
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		defs, err := qualifiedRelation(ns, "_brain_workflows")
		if err != nil {
			return err
		}
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		var enabled bool
		if err := tx.QueryRowContext(ctx, "SELECT enabled FROM "+defs+" WHERE workflow_name=$1 AND version=$2", workflowName, version).Scan(&enabled); err != nil || !enabled {
			return ErrConflict
		}
		var inputText string
		var outText, errCode sql.NullString
		err = tx.QueryRowContext(ctx, `INSERT INTO `+runs+` AS existing
 (run_id,workflow_name,workflow_version,requester,idempotency_key,state,current_step,input_json)
 VALUES ($1,$2,$3,$4,$5,'running',0,$6::jsonb)
 ON CONFLICT (idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key
 WHERE existing.workflow_name=EXCLUDED.workflow_name AND existing.workflow_version=EXCLUDED.workflow_version
   AND existing.requester=EXCLUDED.requester AND existing.input_json=EXCLUDED.input_json
 RETURNING run_id,workflow_name,workflow_version,requester,idempotency_key,state,current_step,input_json::text,output_json::text,error_code`,
			runID, workflowName, version, requester, idempotencyKey, string(input)).
			Scan(&out.RunID, &out.WorkflowName, &out.WorkflowVersion, &out.Requester, &out.IdempotencyKey, &out.State, &out.CurrentStep, &inputText, &outText, &errCode)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrIdempotency
		}
		if err != nil {
			return err
		}
		out.Input = json.RawMessage(inputText)
		if outText.Valid {
			out.Output = json.RawMessage(outText.String)
		}
		if errCode.Valid {
			out.ErrorCode = errCode.String
		}
		return nil
	}, guard)
	if err != nil {
		return WorkflowRun{}, err
	}
	return out, nil
}

func (s *Store) GetWorkflowRun(ctx context.Context, runID string, guard func() error) (WorkflowRun, []WorkflowStepRecord, error) {
	if !functionTriggerContext(ctx) || guard == nil || runID == "" {
		return WorkflowRun{}, nil, ErrWorkflowInvalid
	}
	var run WorkflowRun
	var steps []WorkflowStepRecord
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		stepsTbl, err := qualifiedRelation(ns, "_brain_workflow_steps")
		if err != nil {
			return err
		}
		var inputText string
		var outText, errCode sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT run_id,workflow_name,workflow_version,requester,idempotency_key,state,current_step,input_json::text,output_json::text,error_code
 FROM `+runs+` WHERE run_id=$1`, runID).
			Scan(&run.RunID, &run.WorkflowName, &run.WorkflowVersion, &run.Requester, &run.IdempotencyKey, &run.State, &run.CurrentStep, &inputText, &outText, &errCode)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		run.Input = json.RawMessage(inputText)
		if outText.Valid {
			run.Output = json.RawMessage(outText.String)
		}
		if errCode.Valid {
			run.ErrorCode = errCode.String
		}
		rows, err := tx.QueryContext(ctx, `SELECT run_id,step_index,step_name,step_kind,state,input_json::text,output_json::text,attempt,completed_at
 FROM `+stepsTbl+` WHERE run_id=$1 ORDER BY step_index ASC`, runID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var st WorkflowStepRecord
			var sIn string
			var sOut sql.NullString
			var comp sql.NullTime
			if err := rows.Scan(&st.RunID, &st.StepIndex, &st.StepName, &st.StepKind, &st.State, &sIn, &sOut, &st.Attempt, &comp); err != nil {
				return err
			}
			st.Input = json.RawMessage(sIn)
			if sOut.Valid {
				st.Output = json.RawMessage(sOut.String)
			}
			if comp.Valid {
				st.CompletedAt = comp.Time.UTC()
			}
			steps = append(steps, st)
		}
		return rows.Err()
	}, guard)
	if err != nil {
		return WorkflowRun{}, nil, err
	}
	return run, steps, nil
}

// RecordWorkflowStepResult persists an idempotent workflow step outcome in the
// durable step ledger. Completed steps are never overwritten on replay.
func (s *Store) RecordWorkflowStepResult(ctx context.Context, runID string, stepIndex int, stepName, stepKind, state string, input, output json.RawMessage, nextRunState string, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || runID == "" || stepIndex < 0 || stepIndex >= MaxWorkflowSteps {
		return ErrWorkflowInvalid
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		stepsTbl, err := qualifiedRelation(ns, "_brain_workflow_steps")
		if err != nil {
			return err
		}
		var outArg any
		if len(output) > 0 {
			outArg = string(output)
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO `+stepsTbl+` AS existing (run_id,step_index,step_name,step_kind,state,input_json,output_json,attempt,completed_at)
 VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,1,CASE WHEN $5='completed' THEN pg_catalog.clock_timestamp() ELSE NULL END)
 ON CONFLICT (run_id,step_index) DO UPDATE SET
 state=EXCLUDED.state,
 output_json=EXCLUDED.output_json,
 attempt=existing.attempt+1,
 completed_at=EXCLUDED.completed_at
 WHERE existing.state<>'completed'`,
			runID, stepIndex, stepName, stepKind, state, string(input), outArg)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		// A completed step is immutable. A delayed result must not
		// change the parent workflow state, cursor, or final output.
		if changed == 0 {
			return nil
		}
		nextStep := stepIndex
		if state == "completed" {
			nextStep = stepIndex + 1
		}
		_, err = tx.ExecContext(ctx, `UPDATE `+runs+` SET state=$2, current_step=$3, output_json=COALESCE($4::jsonb, output_json), updated_at=pg_catalog.clock_timestamp() WHERE run_id=$1`,
			runID, nextRunState, nextStep, outArg)
		return err
	}, guard)
}

// RequestWorkflowApproval pauses a workflow run at an approval step and creates
// a durable approval record bound to the run's original requester.
func (s *Store) RequestWorkflowApproval(ctx context.Context, runID string, stepIndex int, stepName string, guard func() error) (WorkflowApproval, error) {
	if !functionTriggerContext(ctx) || guard == nil || runID == "" || stepIndex < 0 || stepIndex >= MaxWorkflowSteps {
		return WorkflowApproval{}, ErrWorkflowInvalid
	}
	approvalID, err := newBulkRecordID()
	if err != nil {
		return WorkflowApproval{}, err
	}
	var out WorkflowApproval
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		stepsTbl, err := qualifiedRelation(ns, "_brain_workflow_steps")
		if err != nil {
			return err
		}
		approvals, err := qualifiedRelation(ns, "_brain_workflow_approvals")
		if err != nil {
			return err
		}
		var requester string
		if err := tx.QueryRowContext(ctx, "SELECT requester FROM "+runs+" WHERE run_id=$1 FOR UPDATE", runID).Scan(&requester); err != nil {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+stepsTbl+` (run_id,step_index,step_name,step_kind,state,input_json)
 VALUES ($1,$2,$3,'approval','pending','{}'::jsonb)
 ON CONFLICT (run_id,step_index) DO NOTHING`, runID, stepIndex, stepName); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO `+approvals+` (approval_id,run_id,step_index,requester,decision)
 VALUES ($1,$2,$3,$4,'pending')
 ON CONFLICT (run_id,step_index) DO UPDATE SET run_id=EXCLUDED.run_id
 RETURNING approval_id,run_id,step_index,requester,decision`,
			approvalID, runID, stepIndex, requester).Scan(&out.ApprovalID, &out.RunID, &out.StepIndex, &out.Requester, &out.Decision)
		if err != nil {
			return err
		}
		if out.Decision != "pending" {
			return ErrApprovalConflict
		}
		_, err = tx.ExecContext(ctx, "UPDATE "+runs+" SET state='awaiting_approval', current_step=$2, updated_at=pg_catalog.clock_timestamp() WHERE run_id=$1", runID, stepIndex)
		return err
	}, guard)
	if err != nil {
		return WorkflowApproval{}, err
	}
	return out, nil
}

// DecideWorkflowApproval approves or rejects a pending workflow approval step.
// Enforces distinct requester != approver, single-decision fencing, and the
// caller's recent-auth / policy-revocation guard before resuming the workflow.
func (s *Store) DecideWorkflowApproval(ctx context.Context, approvalID, approver, decision, reason string, guard func() error) (WorkflowApproval, error) {
	if !functionTriggerContext(ctx) || guard == nil || approvalID == "" || strings.TrimSpace(approver) == "" ||
		(decision != "approved" && decision != "rejected") {
		return WorkflowApproval{}, ErrWorkflowInvalid
	}
	var out WorkflowApproval
	err := s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		stepsTbl, err := qualifiedRelation(ns, "_brain_workflow_steps")
		if err != nil {
			return err
		}
		approvals, err := qualifiedRelation(ns, "_brain_workflow_approvals")
		if err != nil {
			return err
		}
		var currentDecision string
		err = tx.QueryRowContext(ctx, "SELECT approval_id,run_id,step_index,requester,decision FROM "+approvals+" WHERE approval_id=$1 FOR UPDATE", approvalID).
			Scan(&out.ApprovalID, &out.RunID, &out.StepIndex, &out.Requester, &currentDecision)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		// Enforce distinct requester != approver and single terminal decision.
		if currentDecision != "pending" || strings.EqualFold(strings.TrimSpace(out.Requester), strings.TrimSpace(approver)) {
			return ErrApprovalConflict
		}
		var decidedAt time.Time
		if err := tx.QueryRowContext(ctx, `UPDATE `+approvals+` SET approver=$2, decision=$3, reason=$4, decided_at=pg_catalog.clock_timestamp()
 WHERE approval_id=$1 RETURNING decided_at`, approvalID, approver, decision, reason).Scan(&decidedAt); err != nil {
			return err
		}
		out.Approver = approver
		out.Decision = decision
		out.Reason = reason
		out.DecidedAt = decidedAt.UTC()

		approvalOut, _ := json.Marshal(map[string]any{"approval_id": approvalID, "approver": approver, "decision": decision, "reason": reason})
		if decision == "approved" {
			if _, err := tx.ExecContext(ctx, `UPDATE `+stepsTbl+` SET state='completed', output_json=$3::jsonb, completed_at=pg_catalog.clock_timestamp()
 WHERE run_id=$1 AND step_index=$2`, out.RunID, out.StepIndex, string(approvalOut)); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE `+runs+` SET state='running', current_step=$2, updated_at=pg_catalog.clock_timestamp() WHERE run_id=$1`, out.RunID, out.StepIndex+1)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+stepsTbl+` SET state='rejected', output_json=$3::jsonb, completed_at=pg_catalog.clock_timestamp()
 WHERE run_id=$1 AND step_index=$2`, out.RunID, out.StepIndex, string(approvalOut)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE `+runs+` SET state='rejected', error_code='approval_rejected', updated_at=pg_catalog.clock_timestamp() WHERE run_id=$1`, out.RunID)
		return err
	}, guard)
	if err != nil {
		return WorkflowApproval{}, err
	}
	return out, nil
}

// ResetFailedWorkflowRunForReplay transitions a failed run back to 'running'
// without clearing already-completed steps in _brain_workflow_steps so replay
// deterministically reuses completed ledger outputs and only re-runs incomplete steps.
func (s *Store) ResetFailedWorkflowRunForReplay(ctx context.Context, runID string, guard func() error) error {
	if !functionTriggerContext(ctx) || guard == nil || runID == "" {
		return ErrWorkflowInvalid
	}
	return s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		runs, err := qualifiedRelation(ns, "_brain_workflow_runs")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE `+runs+` SET state='running', error_code=NULL, updated_at=pg_catalog.clock_timestamp() WHERE run_id=$1 AND state='failed'`, runID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			return ErrConflict
		}
		return nil
	}, guard)
}
