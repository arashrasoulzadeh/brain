package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"brain/internal/cli"
	"brain/internal/router"
)

const mcpDeleteRequest = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fixture_delete","arguments":{"confirmed":true,"n":9007199254740993}}}`

func TestRunnerMCPRejectsInvalidAdmissionBeforeReading(t *testing.T) {
	d := &admissionDispatcher{}
	r := cli.Runner{Dispatcher: d, Stdout: io.Discard, Stderr: io.Discard, Getenv: func(string) string { return "" }}
	for _, args := range [][]string{{"mcp", "--unknown"}, {"mcp", "--scope", "other"}, {"mcp", "--server", "file:///tmp/fixture"}} {
		if err := r.Run(context.Background(), args); cli.ExitCode(err) != 2 || d.lists != 0 || len(d.requests) != 0 {
			t.Fatalf("invalid admission %q: err=%v lists=%d calls=%d", args, err, d.lists, len(d.requests))
		}
	}
	r.Dispatcher = nil
	if err := r.Run(context.Background(), []string{"mcp"}); cli.ExitCode(err) != 1 {
		t.Fatalf("missing dispatcher: %v", err)
	}
}

func TestRunnerMCPLocalStdioAndFailurePropagation(t *testing.T) {
	d := &admissionDispatcher{}
	var out bytes.Buffer
	r := cli.Runner{Dispatcher: d, Stdin: strings.NewReader("\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" + mcpDeleteRequest + "\n"), Stdout: &out, Stderr: io.Discard, Getenv: func(key string) string {
		if key == "BRAIN_USER_TOKEN" {
			return " user-fixture "
		}
		return ""
	}}
	args := []string{"mcp", "--project", "alpha", "--token", "operator-fixture"}
	if err := r.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if d.lists != 1 || len(d.requests) != 1 || bytes.Count(out.Bytes(), []byte("\n")) != 1 || !json.Valid(out.Bytes()) {
		t.Fatalf("unexpected dispatch or reply: lists=%d calls=%d output=%q", d.lists, len(d.requests), out.String())
	}
	got := d.requests[0]
	if got.Operation != "fixture.delete" || got.ProjectID != "alpha" || got.Scope != router.ScopeProject || got.Surface != "mcp" || !got.Confirmed || got.Auth.OperatorToken != "operator-fixture" || got.Auth.UserToken != "user-fixture" || string(got.Input) != `{"confirmed":true,"n":9007199254740993}` {
		t.Fatal("MCP dispatch lost trusted scope, credentials, confirmation or input")
	}
	fault := errors.New("stdio output unavailable")
	r.Stdin = strings.NewReader(mcpDeleteRequest + "\n")
	r.Stdout = failedOutput{fault}
	if err := r.Run(context.Background(), args); !errors.Is(err, fault) || len(d.requests) != 2 {
		t.Fatalf("stdio output failure: err=%v calls=%d", err, len(d.requests))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.Stdin = strings.NewReader(mcpDeleteRequest + "\n")
	if err := r.Run(ctx, args); !errors.Is(err, context.Canceled) || len(d.requests) != 2 {
		t.Fatalf("cancelled execution: err=%v calls=%d", err, len(d.requests))
	}
}

func TestRunnerMCPRemoteHTTPPreservesRequestAndResponse(t *testing.T) {
	var lists, calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer operator-fixture" || req.Header.Get("X-Brain-User-Token") != "user-fixture" {
			t.Error("remote credential headers lost")
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "GET /alpha/router/operations":
			lists.Add(1)
			_, _ = io.WriteString(w, `[{"name":"fixture.delete","scope":"project","requires_confirmation":true}]`)
		case "POST /alpha/router/dispatch":
			calls.Add(1)
			var payload struct {
				Operation string          `json:"operation"`
				Input     json.RawMessage `json:"input"`
				Confirmed bool            `json:"confirmed"`
			}
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || payload.Operation != "fixture.delete" || !payload.Confirmed || string(payload.Input) != `{"confirmed":true,"n":9007199254740993}` || req.Header.Get("X-Brain-Surface") != "mcp" {
				t.Error("unexpected remote dispatch")
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"n":9007199254740993}`)
		default:
			t.Errorf("unexpected endpoint: %s %s", req.Method, req.URL.Path)
			http.NotFound(w, req)
		}
	}))
	defer srv.Close()
	var out bytes.Buffer
	local := &admissionDispatcher{}
	r := cli.Runner{Dispatcher: local, HTTPClient: srv.Client(), Stdin: strings.NewReader(mcpDeleteRequest + "\n"), Stdout: &out, Stderr: io.Discard, Getenv: func(key string) string {
		return map[string]string{"BRAIN_URL": " " + srv.URL + " ", "BRAIN_OPERATOR_TOKEN": "operator-fixture", "BRAIN_USER_TOKEN": "user-fixture"}[key]
	}}
	if err := r.Run(context.Background(), []string{"mcp", "--project", "alpha"}); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result struct {
			IsError           bool            `json:"isError"`
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(out.Bytes(), &reply) != nil || len(reply.Error) != 0 || reply.Result.IsError || string(reply.Result.StructuredContent) != `{"n":9007199254740993}` || lists.Load() != 1 || calls.Load() != 1 || local.lists != 0 || len(local.requests) != 0 {
		t.Fatalf("unexpected remote response or fallback: %s", out.String())
	}
}

func TestRunnerCallPropagatesSerializationError(t *testing.T) {
	d := &outputDispatcher{response: router.Response{Data: make(chan int)}}
	var out bytes.Buffer
	r := cli.Runner{Dispatcher: d, Stdout: &out, Stderr: io.Discard, Getenv: func(string) string { return "" }}
	var unsupported *json.UnsupportedTypeError
	if err := r.Run(context.Background(), []string{"call", "fixture.write"}); !errors.As(err, &unsupported) || cli.ExitCode(err) != 1 || out.Len() != 0 || d.calls != 1 {
		t.Fatalf("serialization error: err=%v calls=%d output=%q", err, d.calls, out.String())
	}
}
