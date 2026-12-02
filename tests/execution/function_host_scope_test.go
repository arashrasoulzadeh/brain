package execution_test

import (
	"testing"

	"brain/internal/execution"
)

func TestFunctionHostCallProjectBinding(t *testing.T) {
	req := execution.Request{
		ProjectID: "alpha",
		Artifact:  execution.Artifact{ProjectID: "alpha", Entrypoint: "functions.call"},
		Runtime:   execution.Runtime{Kind: execution.UserFunctionRuntimeKind},
		Auth:      execution.Authorization{ProjectID: "alpha", Caller: "user:alpha:one", OriginalCaller: "user:alpha:one", Capability: "functions.call", Resource: "example"},
	}
	if !execution.FunctionHostCallAllowed(req, "database.records.insert") {
		t.Fatal("valid project user denied")
	}
	for _, bad := range []struct {
		name   string
		mutate func(*execution.Request)
	}{
		{"foreign authorization project", func(r *execution.Request) { r.Auth.ProjectID = "beta" }},
		{"missing authorization project", func(r *execution.Request) { r.Auth.ProjectID = "" }},
		{"foreign artifact", func(r *execution.Request) { r.Artifact.ProjectID = "beta" }},
		{"foreign principal", func(r *execution.Request) { r.Auth.Caller, r.Auth.OriginalCaller = "user:beta:one", "user:beta:one" }},
		{"empty user", func(r *execution.Request) { r.Auth.Caller, r.Auth.OriginalCaller = "user:alpha:", "user:alpha:" }},
		{"delegated caller", func(r *execution.Request) { r.Auth.OriginalCaller = "operator:root" }},
		{"nested function", func(r *execution.Request) { r.ParentID = "parent" }},
		{"missing resource", func(r *execution.Request) { r.Auth.Resource = "" }},
		{"wrong capability", func(r *execution.Request) { r.Auth.Capability = "functions.invoke" }},
		{"wrong runtime", func(r *execution.Request) { r.Runtime.Kind = "typescript" }},
		{"missing all project bindings", func(r *execution.Request) {
			r.ProjectID, r.Artifact.ProjectID, r.Auth.ProjectID = "", "", ""
			r.Auth.Caller, r.Auth.OriginalCaller = "public", "public"
		}},
	} {
		t.Run(bad.name, func(t *testing.T) {
			candidate := req
			bad.mutate(&candidate)
			if execution.FunctionHostCallAllowed(candidate, "database.records.get") {
				t.Fatal("invalid function scope admitted")
			}
		})
	}
	for _, actor := range []string{"public", "user:alpha:one"} {
		candidate := req
		candidate.Auth.Caller, candidate.Auth.OriginalCaller = actor, actor
		for _, op := range []string{"database.records.get", "database.records.list"} {
			if !execution.FunctionHostCallAllowed(candidate, op) {
				t.Fatalf("allowed read denied for %s: %s", actor, op)
			}
		}
		for _, op := range []string{"database.records.insert", "database.records.update", "database.records.delete"} {
			if execution.FunctionHostCallAllowed(candidate, op) != (actor != "public") {
				t.Fatalf("incorrect write admission for %s: %s", actor, op)
			}
		}
		for _, op := range []string{"database.records.transaction", "database.records.upsert", "files.inspect"} {
			if execution.FunctionHostCallAllowed(candidate, op) {
				t.Fatalf("undeclared published operation admitted: %s", op)
			}
		}
	}
	req.Artifact.Entrypoint, req.Auth.Capability = "functions.invoke", "functions.invoke"
	req.Auth.Caller, req.Auth.OriginalCaller = "operator:root", "operator:root"
	if !execution.FunctionHostCallAllowed(req, "files.inspect") {
		t.Fatal("valid operator draft denied")
	}
	req.Auth.ProjectID = "beta"
	if execution.FunctionHostCallAllowed(req, "files.inspect") {
		t.Fatal("foreign operator authorization admitted")
	}
}
