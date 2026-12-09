package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"brain/internal/router"
)

func TestDatabaseAdminRequiresConfiguredStore(t *testing.T) {
	h := newParityHarness(t)
	ctx := context.Background()
	rt := h.server.Router()
	auth := router.Auth{OperatorToken: h.operatorToken}
	operations := []string{
		"project.database.credentials.list",
		"project.database.credentials.issue",
		"project.database.credentials.rotate",
		"project.database.credentials.revoke",
		"project.database.schema.inspect",
		"project.database.migrations.preview",
		"project.database.migrations.audit",
		"project.database.migrations.suspend",
		"project.database.migrations.apply",
		"project.database.migrations.rollback",
		"project.database.migrations.republish",
		"project.functions.schedules.list",
		"project.functions.schedules.upsert",
		"project.functions.schedules.delete",
		"project.functions.triggers.list",
		"project.functions.triggers.upsert",
		"project.functions.triggers.delete",
		"project.functions.jobs.dead-letter.list",
		"project.functions.jobs.dead-letter.requeue",
		"project.workflows.runs.list",
		"project.workflows.runs.get",
		"project.workflows.runs.start",
		"project.workflows.runs.replay",
		"project.workflows.approvals.list",
		"project.workflows.approvals.decide",
		"project.database.watches.list",
		"project.database.watches.health",
		"project.database.watches.revoke",
		"project.database.health",
		"project.database.imports.list",
	}
	for _, operation := range operations {
		t.Run(operation, func(t *testing.T) {
			req := router.Request{
				Scope:     router.ScopeProject,
				ProjectID: "alpha",
				Operation: operation,
				Input:     json.RawMessage("{}"),
				Auth:      auth,
				Confirmed: true,
			}
			res, err := rt.Execute(ctx, req)
			typed, ok := router.AsError(err)
			if !ok || typed.Status != http.StatusServiceUnavailable || typed.Code != "unavailable" || res.Data != nil {
				t.Fatalf("operation must fail closed without relational storage: %+v, %v", res, err)
			}
			req.Auth = router.Auth{UserToken: h.userToken}
			res, err = rt.Execute(ctx, req)
			typed, ok = router.AsError(err)
			if !ok || typed.Status != http.StatusForbidden || typed.Code != "forbidden" || res.Data != nil {
				t.Fatalf("user cannot invoke operator operation: %+v, %v", res, err)
			}
		})
	}
}

func TestDatabaseAdminConfirmationAndProjectBinding(t *testing.T) {
	h := newParityHarness(t)
	ctx := context.Background()
	rt := h.server.Router()
	for _, operation := range []string{
		"project.database.credentials.issue",
		"project.database.credentials.rotate",
		"project.database.credentials.revoke",
		"project.database.migrations.apply",
		"project.functions.schedules.delete",
		"project.functions.triggers.delete",
		"project.functions.jobs.dead-letter.requeue",
		"project.workflows.runs.replay",
		"project.workflows.approvals.decide",
		"project.database.watches.revoke",
	} {
		t.Run(operation, func(t *testing.T) {
			req := router.Request{
				Scope:     router.ScopeProject,
				ProjectID: "alpha",
				Operation: operation,
				Input:     json.RawMessage("{}"),
				Auth:      router.Auth{OperatorToken: h.operatorToken},
			}
			_, err := rt.Execute(ctx, req)
			if typed, ok := router.AsError(err); !ok || typed.Code != "confirmation_required" || typed.Status != http.StatusBadRequest {
				t.Fatalf("missing confirmation: %v", err)
			}
			req.Confirmed = true
			req.Input = json.RawMessage(`{"project_id":"proj-beta"}`)
			_, err = rt.Execute(ctx, req)
			if typed, ok := router.AsError(err); !ok || typed.Code != "bad_request" || typed.Status != http.StatusBadRequest {
				t.Fatalf("cross-project input must be rejected: %v", err)
			}
			req.Input = json.RawMessage("{}")
			req.Scope = router.ScopeSystem
			_, err = rt.Execute(ctx, req)
			if typed, ok := router.AsError(err); !ok || typed.Code != "forbidden" || typed.Status != http.StatusForbidden {
				t.Fatalf("wrong namespace must be rejected: %v", err)
			}
		})
	}
}
