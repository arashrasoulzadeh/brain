package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"brain/internal/admin"
	"brain/internal/operator"
)

func TestFunctionStudioRollbackDeleteAndRunTelemetry(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})

	service := admin.NewLifecycleService(nil, nil)
	actor := operator.Actor{Kind: operator.ActorOperator, ID: "operator"}
	userActor := operator.Actor{Kind: operator.ActorUser, ID: "user-1"}
	const projectID = "studio-lifecycle"
	const fnName = "greeter"
	const v1Source = "export const config = { method: 'POST' }; export default (input) => ({ version: 1, input })"
	const v2Source = "export const config = { method: 'GET' }; export default () => ({ version: 2 })"

	if _, err := service.CreateFunctionDraft(actor, projectID, fnName, v1Source); err != nil {
		t.Fatalf("create draft: %v", err)
	}

	// Verify run telemetry fields are returned directly to Studio test runner.
	runResp, err := service.RunFunctionDraftContext(context.Background(), actor, projectID, fnName, v1Source, json.RawMessage(`{"hello":"world"}`))
	if err != nil {
		t.Fatalf("run draft: %v", err)
	}
	if runResp["valid"] != true {
		t.Fatalf("expected valid=true, got %+v", runResp)
	}
	if reqID, ok := runResp["request_id"].(string); !ok || reqID == "" {
		t.Fatalf("expected non-empty request_id, got %+v", runResp["request_id"])
	}
	if _, ok := runResp["duration_ms"].(int64); !ok {
		t.Fatalf("expected int64 duration_ms, got %T", runResp["duration_ms"])
	}
	if timings, ok := runResp["timings"].(map[string]float64); !ok || timings["invoke_ms"] < 0 {
		t.Fatalf("expected timings map, got %+v", runResp["timings"])
	}
	if steps, ok := runResp["steps"].([]admin.FunctionLogStep); !ok || len(steps) == 0 {
		t.Fatalf("expected non-empty steps, got %+v", runResp["steps"])
	}

	// Publish v1, update & publish v2.
	p1, err := service.PublishFunction(actor, projectID, fnName, "POST")
	if err != nil || p1.ActivePublication != 1 {
		t.Fatalf("publish v1: %+v %v", p1, err)
	}
	if _, err := service.UpdateFunctionDraft(actor, projectID, fnName, v2Source, 2); err != nil {
		t.Fatalf("update v2: %v", err)
	}
	p2, err := service.PublishFunction(actor, projectID, fnName, "GET")
	if err != nil || p2.ActivePublication != 2 || len(p2.PublishedVersions) != 2 {
		t.Fatalf("publish v2: %+v %v", p2, err)
	}

	// Rollback boundary checks.
	if _, err := service.RollbackFunction(userActor, projectID, fnName, 1); !errors.Is(err, admin.ErrFunctionDraftInvalid) {
		t.Fatalf("expected ErrFunctionDraftInvalid for non-operator, got %v", err)
	}
	if _, err := service.RollbackFunction(actor, projectID, fnName, 99); !errors.Is(err, admin.ErrFunctionVersionNotFound) {
		t.Fatalf("expected ErrFunctionVersionNotFound for missing version, got %v", err)
	}
	if _, err := service.RollbackFunction(actor, projectID, "missing", 1); !errors.Is(err, admin.ErrFunctionDraftInvalid) {
		t.Fatalf("expected ErrFunctionDraftInvalid for missing draft, got %v", err)
	}

	// Roll back active publication from v2 to v1 and verify live execution switches back to v1.
	rolled, err := service.RollbackFunction(actor, projectID, fnName, 1)
	if err != nil || rolled.ActivePublication != 1 || rolled.Method != "POST" {
		t.Fatalf("rollback to v1: %+v %v", rolled, err)
	}
	liveResp, err := service.PublicInvokeFunction(projectID, fnName, "POST", json.RawMessage(`{"ok":true}`))
	if err != nil {
		t.Fatalf("public invoke after rollback: %v", err)
	}
	resMap, ok := liveResp["result"].(map[string]any)
	if !ok || resMap["version"] != float64(1) {
		t.Fatalf("expected v1 result after rollback, got %+v", liveResp)
	}

	// Delete must fail closed while public visibility is enabled.
	if err := service.DeleteFunctionDraft(userActor, projectID, fnName); !errors.Is(err, admin.ErrFunctionDraftInvalid) {
		t.Fatalf("expected ErrFunctionDraftInvalid for non-operator delete, got %v", err)
	}
	if err := service.DeleteFunctionDraft(actor, projectID, fnName); !errors.Is(err, admin.ErrFunctionPublicDeleteDenied) {
		t.Fatalf("expected ErrFunctionPublicDeleteDenied while public, got %v", err)
	}

	// Disable public visibility, then delete succeeds and removes the draft.
	if err := service.UpdateFunctionPermissions(actor, projectID, fnName, nil, false); err != nil {
		t.Fatalf("disable public visibility: %v", err)
	}
	if err := service.DeleteFunctionDraft(actor, projectID, fnName); err != nil {
		t.Fatalf("delete private draft: %v", err)
	}
	if err := service.DeleteFunctionDraft(actor, projectID, fnName); !errors.Is(err, admin.ErrFunctionDraftInvalid) {
		t.Fatalf("expected ErrFunctionDraftInvalid after delete, got %v", err)
	}
	drafts, err := service.ListFunctionDrafts(actor, projectID)
	if err != nil || len(drafts) != 0 {
		t.Fatalf("expected empty drafts after delete, got %+v %v", drafts, err)
	}
}
