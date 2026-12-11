package cli_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"brain/internal/cli"
)

func TestRunnerRejectsUnparsedArgumentsBeforeDispatch(t *testing.T) {
	for _, args := range [][]string{
		{"ops", "extra"},
		{"ops", "extra", "--project", "alpha"},
		{"mcp", "extra"},
		{"call", "fixture.delete", "extra"},
		{"call", "--project", "alpha", "fixture.delete", "extra"},
		{"call", "--project", "alpha", "fixture.delete", "--confirm"},
		{"call", "fixture.delete", "extra", "--project", "alpha"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			d := &admissionDispatcher{}
			r := cli.Runner{Dispatcher: d, Stdin: strings.NewReader(mcpDeleteRequest + "\n"), Stdout: io.Discard, Stderr: io.Discard, Getenv: func(string) string { return "" }}
			if err := r.Run(context.Background(), args); cli.ExitCode(err) != 2 || d.lists != 0 || len(d.requests) != 0 {
				t.Fatalf("unparsed arguments admitted: err=%v lists=%d calls=%d", err, d.lists, len(d.requests))
			}
		})
	}
}
