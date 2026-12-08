package router

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"brain/internal/admin"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
)

func isStudioFunctionOp(name string) bool {
	switch name {
	case "project.functions.get",
		"project.functions.create",
		"project.functions.update",
		"project.functions.permissions",
		"project.functions.test",
		"project.functions.run",
		"project.functions.publish",
		"project.functions.rollback",
		"project.functions.delete":
		return true
	default:
		return false
	}
}

func mapStudioFunctionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, plugin.ErrActorDenied) {
		return newError(http.StatusForbidden, "forbidden", err.Error())
	}
	if errors.Is(err, admin.ErrFunctionVersionNotFound) {
		return newError(http.StatusNotFound, "not_found", err.Error())
	}
	if errors.Is(err, admin.ErrFunctionPublicDeleteDenied) {
		return newError(http.StatusConflict, "conflict", err.Error())
	}
	return newError(http.StatusBadRequest, "bad_request", err.Error())
}

func (r *Router) executeStudioFunctionOp(
	ctx context.Context,
	spec Operation,
	actor operator.Actor,
	bound project.Project,
	rawInput json.RawMessage,
) (Response, bool, error) {
	if !isStudioFunctionOp(spec.Name) {
		return Response{}, false, nil
	}
	if err := r.service.RequireEnabledPlugin(actor, bound.ID, "functions"); err != nil {
		return Response{}, true, newError(http.StatusForbidden, "forbidden", err.Error())
	}
	var cmd struct {
		Name            string          `json:"name"`
		Source          string          `json:"source"`
		Input           json.RawMessage `json:"input"`
		FunctionVersion int             `json:"function_version"`
		Public          bool            `json:"public"`
		Permissions     []string        `json:"permissions"`
		Method          string          `json:"method"`
	}
	if err := decodeStrictJSON(rawInput, &cmd); err != nil {
		return Response{}, true, err
	}
	name := strings.TrimSpace(cmd.Name)
	switch spec.Name {
	case "project.functions.get":
		if name == "" {
			return Response{}, true, newError(http.StatusBadRequest, "bad_request", "function name is required")
		}
		drafts, err := r.service.ListFunctionDrafts(actor, bound.ID)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		for _, draft := range drafts {
			if draft.Name == name {
				return Response{Data: draft}, true, nil
			}
		}
		return Response{}, true, newError(http.StatusNotFound, "not_found", "function not found")

	case "project.functions.create":
		draft, err := r.service.CreateFunctionDraftWithSettings(actor, bound.ID, name, cmd.Source, cmd.FunctionVersion, cmd.Public, cmd.Permissions, cmd.Method)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: draft}, true, nil

	case "project.functions.update":
		draft, err := r.service.UpdateFunctionDraft(actor, bound.ID, name, cmd.Source, cmd.FunctionVersion)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: draft}, true, nil

	case "project.functions.permissions":
		if err := r.service.UpdateFunctionPermissions(actor, bound.ID, name, cmd.Permissions, cmd.Public); err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: map[string]any{"updated": true, "project_id": bound.ID, "name": name, "public": cmd.Public, "permissions": cmd.Permissions}}, true, nil

	case "project.functions.test":
		res, err := r.service.TestFunctionDraft(actor, bound.ID, name, cmd.Source)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: res}, true, nil

	case "project.functions.run":
		res, err := r.service.RunFunctionDraftContext(ctx, actor, bound.ID, name, cmd.Source, cmd.Input)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: res}, true, nil

	case "project.functions.publish":
		draft, err := r.service.PublishFunction(actor, bound.ID, name, cmd.Method)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: map[string]any{
			"published":    true,
			"project_id":   bound.ID,
			"name":         draft.Name,
			"version":      draft.ActivePublication,
			"method":       draft.Method,
			"published_at": draft.PublishedAt,
		}}, true, nil

	case "project.functions.rollback":
		draft, err := r.service.RollbackFunction(actor, bound.ID, name, cmd.FunctionVersion)
		if err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: map[string]any{
			"rolled_back":  true,
			"project_id":   bound.ID,
			"name":         draft.Name,
			"version":      draft.ActivePublication,
			"method":       draft.Method,
			"published_at": draft.PublishedAt,
		}}, true, nil

	case "project.functions.delete":
		if err := r.service.DeleteFunctionDraft(actor, bound.ID, name); err != nil {
			return Response{}, true, mapStudioFunctionError(err)
		}
		return Response{Data: map[string]any{"deleted": true, "project_id": bound.ID, "name": name}}, true, nil
	}
	return Response{}, false, nil
}
