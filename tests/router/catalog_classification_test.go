package router_test

import (
	"context"
	"testing"

	"brain/internal/router"
)

func TestAdminCatalogClassificationMatchesDiscovery(t *testing.T) {
	h := newParityHarness(t)
	auth := router.Auth{OperatorToken: h.operatorToken}
	for _, scope := range []router.Scope{router.ScopeSystem, router.ScopeProject} {
		projectID := ""
		if scope == router.ScopeProject {
			projectID = "alpha"
		}
		ops, err := h.server.Router().ListOperations(context.Background(), scope, projectID, auth)
		if err != nil {
			t.Fatal(err)
		}
		if len(ops) == 0 {
			t.Fatalf("no discovered operations in %s", scope)
		}
		for _, op := range ops {
			spec, builtin := router.LookupBuiltin(op.Name)
			if !builtin {
				continue
			}
			if spec.Scope != scope || router.IsSystemAdminOperation(op.Name) != (scope == router.ScopeSystem) {
				t.Errorf("namespace classification differs from canonical catalog for %s", op.Name)
			}
			if router.RequiresAdminConfirmation(op.Name) != op.RequiresConfirmation {
				t.Errorf("confirmation classification differs from canonical catalog for %s", op.Name)
			}
		}
	}
	const unknown = "fixture.unknown.operation"
	if _, ok := router.LookupBuiltin(unknown); ok || router.IsSystemAdminOperation(unknown) || router.RequiresAdminConfirmation(unknown) {
		t.Fatal("unknown operation classified as a built-in admin action")
	}
}
