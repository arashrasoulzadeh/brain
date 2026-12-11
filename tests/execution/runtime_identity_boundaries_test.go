package execution_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/execution"
)

func TestRuntimeSourceDigestRejectsInvalidDistributions(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*testing.T, string)
		want   error
	}{
		{"missing scripts", func(t *testing.T, root string) {
			if err := os.RemoveAll(filepath.Join(root, "scripts")); err != nil {
				t.Fatal(err)
			}
		}, os.ErrNotExist},
		{"missing SDK", func(t *testing.T, root string) {
			if err := os.RemoveAll(filepath.Join(root, "plugins", "sdk-typescript")); err != nil {
				t.Fatal(err)
			}
		}, os.ErrNotExist},
		{"oversized source", func(t *testing.T, root string) {
			if err := os.Truncate(filepath.Join(root, "package.json"), execution.MaxBundleBytes+1); err != nil {
				t.Fatal(err)
			}
		}, execution.ErrInvalidBundle},
		{"ambiguous SDK path", func(t *testing.T, root string) {
			path := filepath.Join(root, "plugins", "sdk-typescript", "invalid name.ts")
			if err := os.WriteFile(path, []byte("export {}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, execution.ErrInvalidBundle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			if digest, err := execution.RuntimeSourceDigest(root); err != nil || digest == "" {
				t.Fatalf("valid distribution: %q, %v", digest, err)
			}
			tc.mutate(t, root)
			if digest, err := execution.RuntimeSourceDigest(root); !errors.Is(err, tc.want) || digest != "" {
				t.Fatalf("invalid distribution: %q, %v; want %v", digest, err, tc.want)
			}
		})
	}
	if digest, err := execution.RuntimeSourceDigest(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) || digest != "" {
		t.Fatalf("missing root: %q, %v", digest, err)
	}
}
