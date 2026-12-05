package admin

import (
	"context"
	"encoding/json"

	"brain/internal/database"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
)

// RestrictPostgresProjectPolicy is the trusted operator-service entry point.
// The store is supplied by the host, never a request. No public transport is
// enabled here; the legacy lifecycle service remains unchanged until cutover.
func (s *LifecycleService) RestrictPostgresProjectPolicy(ctx context.Context, actor operator.Actor, store *database.Store, projectID, expected string, restriction plugin.ProjectPolicyRestriction) (string, error) {
	if s == nil || s.operators == nil || s.registry == nil || store == nil {
		return "", operator.ErrInvalidOperatorAction
	}
	action := restriction.Action
	switch action {
	case "project.deactivate", "plugin.revoke", "plugin.stop-immediate":
	default:
		return "", operator.ErrInvalidOperatorAction
	}
	var revision string
	err := s.execute(actor, action, func() error {
		var err error
		revision, err = s.registry.RestrictPostgresProjectPolicy(project.WithCaller(ctx, projectID, "operator:"+actor.ID), store, expected, restriction, func() error {
			return s.operators.AuthorizeAction(actor, action)
		})
		return err
	})
	return revision, err
}

// ExecutePostgresAccessRuleCommand binds the existing authenticated operator
// service to the native model adapter and rechecks session authorization at
// each storage admission and commit. The reviewed revision is not inferred.
func (s *LifecycleService) ExecutePostgresAccessRuleCommand(ctx context.Context, actor operator.Actor, store *database.Store, projectID, expected, operation string, payload json.RawMessage) (plugin.ProjectPolicyRuleResult, error) {
	if s == nil || s.operators == nil || s.registry == nil || store == nil {
		return plugin.ProjectPolicyRuleResult{}, operator.ErrInvalidOperatorAction
	}
	switch operation {
	case "access.rules.create", "access.rules.revoke", "access.rules.read", "access.rules.list":
	default:
		return plugin.ProjectPolicyRuleResult{}, operator.ErrInvalidOperatorAction
	}
	var result plugin.ProjectPolicyRuleResult
	err := s.execute(actor, operation, func() error {
		var err error
		result, err = s.registry.ExecutePostgresAccessRuleCommand(project.WithCaller(ctx, projectID, "operator:"+actor.ID), store, expected, operation, payload, func() error {
			return s.operators.AuthorizeAction(actor, operation)
		})
		return err
	})
	return result, err
}

// RestrictPostgresAccessSessions uses the authenticated operator service.
// It rechecks the operator at the native transaction boundary and returns
// only the username and affected-session count, never credential material.
func (s *LifecycleService) RestrictPostgresAccessSessions(ctx context.Context, actor operator.Actor, store *database.Store, projectID, expected, operation, username string) (plugin.PostgresSessionRestrictionResult, error) {
	if s == nil || s.operators == nil || s.registry == nil || store == nil ||
		(operation != "auth.admin.sessions.revoke" && operation != "auth.admin.accounts.suspend") {
		return plugin.PostgresSessionRestrictionResult{}, operator.ErrInvalidOperatorAction
	}
	var result plugin.PostgresSessionRestrictionResult
	err := s.execute(actor, operation, func() error {
		var err error
		result, err = s.registry.RestrictPostgresAccessSessions(project.WithCaller(ctx, projectID, "operator:"+actor.ID), store, expected, operation, username, func() error {
			return s.operators.AuthorizeAction(actor, operation)
		})
		return err
	})
	return result, err
}
