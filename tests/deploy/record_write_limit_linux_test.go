//go:build linux

package deploy_test

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"brain/internal/deploy"
)

func TestDeploymentRecordWriteFailurePreservesPreviousVersion(t *testing.T) {
	const child = "BRAIN_TEST_RECORD_WRITE_LIMIT_CHILD"
	if os.Getenv(child) != "1" {
		// The Go test runner may write its own file-access log concurrently.
		// Keep the process-wide file-size limit out of the parent test binary.
		args := []string{"-test.run=^TestDeploymentRecordWriteFailurePreservesPreviousVersion$", "-test.count=1"}
		if dir := os.Getenv("BRAIN_TEST_SUBPROCESS_COVERDIR"); dir != "" && testing.CoverMode() != "" {
			args = append(args, "-test.gocoverdir="+dir)
		}
		cmd := exec.Command(os.Args[0], args...)
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("record-write subprocess: %v\n%s", err, output)
		}
		return
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "deployed.sha")
	previous, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	if err := deploy.RecordDeployedVersion(path, previous); err != nil {
		t.Fatal(err)
	}
	// Restore the child process limit and signal handling before assertions
	// and coverage reporting, even when the injected write fails.
	var original syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &original); err != nil {
		t.Fatal(err)
	}
	limited := original
	limited.Cur = 16
	wasIgnored := signal.Ignored(syscall.SIGXFSZ)
	signal.Ignore(syscall.SIGXFSZ)
	defer func() {
		if !wasIgnored {
			signal.Reset(syscall.SIGXFSZ)
		}
	}()
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited); err != nil {
		t.Fatal(err)
	}
	writeErr := func() error {
		defer func() {
			if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &original); err != nil {
				t.Fatal(err)
			}
		}()
		return deploy.RecordDeployedVersion(path, next)
	}()
	if !errors.Is(writeErr, syscall.EFBIG) {
		t.Fatalf("expected file size limit error, got %v", writeErr)
	}
	if got, err := deploy.ReadDeployedVersion(path); err != nil || got != previous {
		t.Fatalf("failed write changed previous version: %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "deployed.sha" {
		t.Fatalf("failed write leaked temporary files: %v, %v", entries, err)
	}
	if err := deploy.RecordDeployedVersion(path, next); err != nil {
		t.Fatal(err)
	}
	if got, err := deploy.ReadDeployedVersion(path); err != nil || got != next {
		t.Fatalf("subsequent write failed: %q, %v", got, err)
	}
}
