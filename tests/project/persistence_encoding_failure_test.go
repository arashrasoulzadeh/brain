package project_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/project"
)

var errProjectSettingsEncoding = errors.New("project settings encoding failed")

type switchableProjectSetting struct {
	fail bool
}

func (s *switchableProjectSetting) MarshalJSON() ([]byte, error) {
	if s.fail {
		return nil, errProjectSettingsEncoding
	}
	return []byte(`"ready"`), nil
}

func TestPersistentProjectEncodingFailureKeepsActivationDenied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store, err := project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	setting := &switchableProjectSetting{}
	if err := store.CreateWithDetails("alpha", "Alpha", "alpha-public", map[string]any{"state": setting}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create("beta"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	setting.fail = true
	if err := store.SetActive("alpha", false); !errors.Is(err, errProjectSettingsEncoding) {
		t.Fatalf("failed durable deactivation: %v", err)
	}
	if _, err := store.ResolveNamespace("alpha-public"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("failed deactivation must deny in-memory access: %v", err)
	}
	if err := store.SetActive("alpha", true); !errors.Is(err, errProjectSettingsEncoding) {
		t.Fatalf("failed durable activation: %v", err)
	}
	if _, err := store.Resolve("alpha"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("failed activation must not restore access: %v", err)
	}
	if p, err := store.Resolve("beta"); err != nil || p.ID != "beta" {
		t.Fatalf("unrelated project unavailable: %#v, %v", p, err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("failed encoding changed durable snapshot: %v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed encoding left a temporary snapshot: %v", err)
	}

	setting.fail = false
	if err := store.SetActive("alpha", false); err != nil {
		t.Fatal(err)
	}
	reopened, err := project.NewPersistentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ResolveNamespace("alpha-public"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("repaired persistence did not retain denial: %v", err)
	}
	if p, err := reopened.Resolve("beta"); err != nil || p.ID != "beta" {
		t.Fatalf("unrelated project unavailable after reopen: %#v, %v", p, err)
	}
}
