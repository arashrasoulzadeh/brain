package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brain/internal/cli"
	"brain/internal/router"
)

type admissionDispatcher struct {
	requests []router.Request
	scope    router.Scope
	project  string
	auth     router.Auth
	lists    int
	err      error
}

func (d *admissionDispatcher) ListOperations(_ context.Context, scope router.Scope, project string, auth router.Auth) ([]router.Operation, error) {
	d.scope, d.project, d.auth = scope, project, auth
	d.lists++
	return []router.Operation{{Name: "fixture.read", Scope: scope}, {Name: "fixture.delete", Scope: scope, RequiresConfirmation: true}}, d.err
}

func (d *admissionDispatcher) Execute(_ context.Context, req router.Request) (router.Response, error) {
	d.requests = append(d.requests, req)
	return router.Response{NoContent: true}, d.err
}

func TestRunnerRejectsInvalidAdmissionBeforeDispatch(t *testing.T) {
	d := &admissionDispatcher{}
	r := cli.Runner{Dispatcher: d, Stdout: io.Discard, Stderr: io.Discard, Getenv: func(string) string { return "" }}
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, args := range [][]string{
		nil, {"unknown"}, {"ops", "--unknown"}, {"ops", "--scope", "other"},
		{"call"}, {"call", "fixture.read", "--unknown"}, {"call", "fixture.read", "--scope", "other"},
		{"call", "fixture.read", "--input", "{}", "--input-file", missing},
		{"call", "fixture.read", "--input-file", missing},
	} {
		if err := r.Run(context.Background(), args); cli.ExitCode(err) != 2 || d.lists != 0 || len(d.requests) != 0 {
			t.Fatalf("invalid admission %q: err=%v lists=%d calls=%d", args, err, d.lists, len(d.requests))
		}
	}
	r.Dispatcher = nil
	for _, args := range [][]string{{"ops"}, {"call", "fixture.read"}} {
		err := r.Run(context.Background(), args)
		typed, ok := router.AsError(err)
		if !ok || typed.Status != http.StatusServiceUnavailable || cli.ExitCode(err) != 1 {
			t.Fatalf("missing dispatcher %q: %v", args, err)
		}
	}
}

func TestRunnerPreservesScopeCredentialsAndFilePayload(t *testing.T) {
	d := &admissionDispatcher{}
	var out bytes.Buffer
	r := cli.Runner{Dispatcher: d, Stdout: &out, Stderr: io.Discard, Getenv: func(key string) string {
		return map[string]string{"BRAIN_OPERATOR_TOKEN": " operator-fixture ", "BRAIN_USER_TOKEN": " user-fixture "}[key]
	}}
	const payload = `{"n":9007199254740993}`
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(context.Background(), []string{"call", "--scope", " PROJECT ", "--project", "alpha", "--input-file", path, "--confirm", "--token", "explicit", "fixture.delete"}); err != nil {
		t.Fatal(err)
	}
	if len(d.requests) != 1 {
		t.Fatalf("expected one dispatch, got %d", len(d.requests))
	}
	got := d.requests[0]
	if got.Operation != "fixture.delete" || got.Scope != router.ScopeProject || got.ProjectID != "alpha" || got.Surface != "cli" || !got.Confirmed || string(got.Input) != payload || got.Auth.OperatorToken != "explicit" || got.Auth.UserToken != "user-fixture" {
		t.Fatal("CLI did not preserve the scoped request, confirmation, input or credentials")
	}
	out.Reset()
	if err := r.Run(context.Background(), []string{"list", "--scope", "system", "--json", "--user-token", "explicit-user"}); err != nil {
		t.Fatal(err)
	}
	var ops []router.Operation
	if json.Unmarshal(out.Bytes(), &ops) != nil || len(ops) != 2 || !ops[1].RequiresConfirmation || d.scope != router.ScopeSystem || d.project != "" || d.auth.OperatorToken != "operator-fixture" || d.auth.UserToken != "explicit-user" {
		t.Fatal("operation discovery lost scope, credentials or confirmation metadata")
	}
	out.Reset()
	if err := r.Run(context.Background(), []string{"ops", "--project", "alpha"}); err != nil || !strings.Contains(out.String(), "fixture.delete") || !strings.Contains(out.String(), "yes") || d.scope != router.ScopeProject || d.project != "alpha" {
		t.Fatalf("terminal discovery: %q, %v", out.String(), err)
	}
	d.err = errors.New("discovery unavailable")
	out.Reset()
	if err := r.Run(context.Background(), []string{"ops"}); !errors.Is(err, d.err) || out.Len() != 0 {
		t.Fatalf("discovery failure: %v", err)
	}
}

func TestExitCodeStableMappings(t *testing.T) {
	for _, tc := range []struct{ status, want int }{{400, 2}, {401, 3}, {403, 3}, {404, 4}, {409, 5}, {503, 1}} {
		if got := cli.ExitCode(&router.Error{Status: tc.status}); got != tc.want {
			t.Fatalf("HTTP %d: exit %d, want %d", tc.status, got, tc.want)
		}
	}
	if cli.ExitCode(nil) != 0 || cli.ExitCode(errors.New("unexpected")) != 1 {
		t.Fatal("unexpected generic exit code")
	}
}
