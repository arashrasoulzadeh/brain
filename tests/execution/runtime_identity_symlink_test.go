package execution_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/execution"
)

func TestRuntimeSourceDigestRejectsSymlinkedParents(t *testing.T) {
	for _, directory := range []string{"scripts", "plugins"} {
		t.Run(directory, func(t *testing.T) {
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
			original, err := execution.RuntimeSourceDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			// The caller may use an alias for the distribution root itself.
			alias := filepath.Join(t.TempDir(), "root")
			if err := os.Symlink(root, alias); err != nil {
				t.Fatal(err)
			}
			if got, err := execution.RuntimeSourceDigest(alias); err != nil || got != original {
				t.Fatalf("root alias changed the digest: %s %v", got, err)
			}
			parent := filepath.Join(root, directory)
			external := filepath.Join(t.TempDir(), directory)
			if err := os.Rename(parent, external); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(external, parent); err != nil {
				t.Fatal(err)
			}
			if got, err := execution.RuntimeSourceDigest(root); !errors.Is(err, execution.ErrInvalidBundle) || got != "" {
				t.Fatalf("symlinked parent accepted: %s %v", got, err)
			}
		})
	}
}
