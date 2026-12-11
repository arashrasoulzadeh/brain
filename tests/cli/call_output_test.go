package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"brain/internal/cli"
	"brain/internal/router"
)

type outputDispatcher struct {
	response router.Response
	err      error
	calls    int
}

func (*outputDispatcher) ListOperations(context.Context, router.Scope, string, router.Auth) ([]router.Operation, error) {
	return nil, nil
}

func (d *outputDispatcher) Execute(context.Context, router.Request) (router.Response, error) {
	d.calls++
	return d.response, d.err
}

type failedOutput struct{ err error }

func (w failedOutput) Write([]byte) (int, error) { return 0, w.err }

func TestCallReportsOutputFailureWithoutRepeatingDispatch(t *testing.T) {
	fault := errors.New("output unavailable")
	for _, tc := range []struct {
		name     string
		response router.Response
		json     bool
		want     string
	}{
		{"no content text", router.Response{NoContent: true}, false, "ok\n"},
		{"no content JSON", router.Response{NoContent: true}, true, "{\"status\":\"success\"}\n"},
		{"compact JSON", router.Response{RawJSON: []byte(`{"n":9007199254740993}`)}, true, "{\"n\":9007199254740993}\n"},
		{"pretty JSON", router.Response{RawJSON: []byte(`{"n":9007199254740993}`)}, false, "{\n  \"n\": 9007199254740993\n}\n"},
		{"raw fallback", router.Response{RawJSON: []byte("not JSON")}, false, "not JSON\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"call", "fixture.write"}
			if tc.json {
				args = append(args, "--json")
			}
			d := &outputDispatcher{response: tc.response}
			r := cli.Runner{Dispatcher: d, Stdout: failedOutput{fault}, Stderr: io.Discard, Getenv: func(string) string { return "" }}
			if err := r.Run(context.Background(), args); !errors.Is(err, fault) || cli.ExitCode(err) != 1 || d.calls != 1 {
				t.Fatalf("output failure: err=%v calls=%d", err, d.calls)
			}
			var out bytes.Buffer
			r.Stdout = &out
			if err := r.Run(context.Background(), args); err != nil || out.String() != tc.want || d.calls != 2 {
				t.Fatalf("successful output: %q err=%v calls=%d", out.String(), err, d.calls)
			}
		})
	}
}

func TestCallPreservesDispatchErrorWhenDiagnosticOutputFails(t *testing.T) {
	denied := &router.Error{Code: "forbidden", Status: http.StatusForbidden, Message: "denied"}
	d := &outputDispatcher{err: denied}
	var out bytes.Buffer
	r := cli.Runner{Dispatcher: d, Stdout: &out, Stderr: failedOutput{errors.New("diagnostic output unavailable")}, Getenv: func(string) string { return "" }}
	if err := r.Run(context.Background(), []string{"call", "fixture.write", "--json"}); !errors.Is(err, denied) || cli.ExitCode(err) != 3 || d.calls != 1 || out.Len() != 0 {
		t.Fatalf("dispatch failure: err=%v calls=%d output=%q", err, d.calls, out.String())
	}
}
