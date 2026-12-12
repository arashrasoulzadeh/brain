//go:build linux

package execution_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/execution"
)

func TestRuntimeSourceDigestFailsClosedOnUnreadableFile(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"package.json", "package-lock.json", "tsconfig.json", "scripts/typescript-worker.mjs", "scripts/function-worker.mjs", "scripts/run-sandboxed-typescript-worker.sh", "plugins/sdk-typescript/src/index.ts"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := execution.RuntimeSourceDigest(root)
	if err != nil || before == "" {
		t.Fatalf("valid distribution: %q, %v", before, err)
	}
	path := filepath.Join(root, "package.json")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("current process can bypass file permissions")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unexpected fixture read error: %v", err)
	}
	if got, err := execution.RuntimeSourceDigest(root); !errors.Is(err, os.ErrPermission) || got != "" {
		t.Fatalf("unreadable distribution admitted: %q, %v", got, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := execution.RuntimeSourceDigest(root); err != nil || got != before {
		t.Fatalf("restored distribution changed digest: %q, %v", got, err)
	}
}

func TestRuntimeSourceDigestRejectsRelativeRootFromRemovedWorkingDirectory(t *testing.T) {
	// The working directory is process-wide. Keep this test serial and
	// restore it immediately after exercising the missing-directory path.
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	removed := filepath.Join(t.TempDir(), "working")
	if err := os.Mkdir(removed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(removed); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(original); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	}()
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	got, digestErr := execution.RuntimeSourceDigest(".")
	if err := os.Chdir(original); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(digestErr, os.ErrNotExist) || got != "" {
		t.Fatalf("missing working directory admitted: %q, %v", got, digestErr)
	}
}
