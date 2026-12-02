package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/plugin"
)

func TestPublishedFunctionDatabaseAdapterAdmission(t *testing.T) {
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := accessRegistry(t, m)
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	allow := func(string, string) bool { return true }
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	const list = "database.records.list"
	const payload = `{"table":"items"}`
	const user = "user:alpha:alice"
	for _, tc := range []struct {
		name      string
		ctx       context.Context
		function  string
		principal string
		token     string
		operation string
		payload   string
		allow     func(string, string) bool
		want      error
	}{
		{"cancelled", cancelled, "sample", "public", "", list, payload, allow, plugin.ErrActorDenied},
		{"missing permission check", ctx, "sample", "public", "", list, payload, nil, plugin.ErrActorDenied},
		{"empty function", ctx, "", "public", "", list, payload, allow, plugin.ErrActorDenied},
		{"operator principal", ctx, "sample", "operator:root", "", list, payload, allow, plugin.ErrActorDenied},
		{"cross project user", ctx, "sample", "user:beta:alice", "token", list, payload, allow, plugin.ErrActorDenied},
		{"missing user session", ctx, "sample", user, "", list, payload, allow, plugin.ErrActorDenied},
		{"oversized user session", ctx, "sample", user, strings.Repeat("x", 1025), list, payload, allow, plugin.ErrActorDenied},
		{"public with session", ctx, "sample", "public", "token", list, payload, allow, plugin.ErrActorDenied},
		{"unrelated operation", ctx, "sample", "public", "", "database.tables.list", payload, allow, plugin.ErrGrantDenied},
		{"unsupported operation", ctx, "sample", "public", "", "database.records.aggregate", payload, allow, plugin.ErrGrantDenied},
		{"public write", ctx, "sample", "public", "", "database.records.insert", payload, allow, plugin.ErrActorDenied},
		{"malformed payload", ctx, "sample", "public", "", list, "{", allow, plugin.ErrInvalidWorkerRequest},
		{"null payload", ctx, "sample", "public", "", list, "null", allow, plugin.ErrInvalidWorkerRequest},
		{"camel project override", ctx, "sample", "public", "", list, `{"table":"items","projectId":"beta"}`, allow, plugin.ErrInvalidWorkerRequest},
		{"snake project override", ctx, "sample", "public", "", list, `{"table":"items","project_id":"alpha"}`, allow, plugin.ErrInvalidWorkerRequest},
		{"invalid read", ctx, "sample", "public", "", list, `{"table":"items","fields":{}}`, allow, plugin.ErrInvalidWorkerRequest},
		{"missing installation", ctx, "sample", "public", "", list, payload, allow, plugin.ErrGrantDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(tc.payload)
			err := r.CheckPublishedFunctionDatabase(tc.ctx, "alpha", tc.function, tc.principal, tc.token, tc.operation, raw, tc.allow)
			if !errors.Is(err, tc.want) {
				t.Fatalf("admission: got %v, want %v", err, tc.want)
			}
			response, err := r.InvokePublishedFunctionDatabase(tc.ctx, "alpha", tc.function, tc.principal, tc.token, tc.operation, raw, tc.allow)
			if !errors.Is(err, tc.want) || response.Success || len(response.Payload) != 0 {
				t.Fatalf("invocation: got %+v %v, want %v", response, err, tc.want)
			}
		})
	}
	installAccessTestPlugin(t, r, "alpha", m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
		t.Fatal("denied publication reached the database worker")
		return plugin.WorkerResponse{}
	}})
	route, exists := m.Route("database.published.public.list")
	if !exists {
		t.Fatal("published read route missing")
	}
	calls := 0
	deny := func(capability, table string) bool {
		calls++
		if capability != route.Capability || table != "items" {
			t.Fatalf("permission check lost exact resource scope: %s %s", capability, table)
		}
		return false
	}
	if err := r.CheckPublishedFunctionDatabase(ctx, "alpha", "sample", "public", "", list, json.RawMessage(payload), deny); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("permission denial: %v", err)
	}
	if response, err := r.InvokePublishedFunctionDatabase(ctx, "alpha", "sample", "public", "", list, json.RawMessage(payload), deny); !errors.Is(err, plugin.ErrGrantDenied) || response.Success || len(response.Payload) != 0 || calls != 2 {
		t.Fatalf("permission denial dispatched: %+v %v checks=%d", response, err, calls)
	}
}
