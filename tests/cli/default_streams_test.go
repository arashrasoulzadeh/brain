package cli_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brain/internal/cli"
	"brain/internal/router"
)

func TestRunnerDefaultStreamsAndEnvironment(t *testing.T) {
	t.Setenv("BRAIN_URL", "")
	t.Setenv("BRAIN_OPERATOR_TOKEN", " operator-fixture ")
	t.Setenv("BRAIN_USER_TOKEN", " user-fixture ")
	dir := t.TempDir()
	inputPath := filepath.Join(dir, "stdin")
	if err := os.WriteFile(inputPath, []byte(mcpDeleteRequest+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	diagnostics, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer diagnostics.Close()
	// This test is intentionally not parallel: exercise the OS stream defaults.
	originalIn, originalOut, originalErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = in, out, diagnostics
	defer func() { os.Stdin, os.Stdout, os.Stderr = originalIn, originalOut, originalErr }()
	d := &admissionDispatcher{}
	r := cli.Runner{Dispatcher: d}
	if err := r.Run(context.Background(), []string{"mcp", "--project", "alpha"}); err != nil {
		t.Fatal(err)
	}
	const payload = `{"n":9007199254740993}`
	if err := r.Run(context.Background(), []string{"call", "fixture.read", "--input", payload}); err != nil {
		t.Fatal(err)
	}
	if len(d.requests) != 2 || d.requests[1].Scope != router.ScopeSystem || string(d.requests[1].Input) != payload {
		t.Fatal("default system scope or inline payload lost")
	}
	for _, got := range d.requests {
		if got.Auth.OperatorToken != "operator-fixture" || got.Auth.UserToken != "user-fixture" {
			t.Fatal("environment credentials lost")
		}
	}
	if err := r.Run(context.Background(), []string{"ops", "--invalid"}); cli.ExitCode(err) != 2 {
		t.Fatalf("invalid flag: %v", err)
	}
	stdout, err := os.ReadFile(out.Name())
	if err != nil || !strings.Contains(string(stdout), `"structuredContent":{"status":"success"}`) || !strings.HasSuffix(string(stdout), "ok\n") {
		t.Fatalf("unexpected default output: %q, %v", stdout, err)
	}
	stderr, err := os.ReadFile(diagnostics.Name())
	if err != nil || !strings.Contains(string(stderr), "flag provided but not defined") {
		t.Fatalf("unexpected default diagnostics: %q, %v", stderr, err)
	}
}
