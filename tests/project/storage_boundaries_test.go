package project_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"brain/internal/project"
)

func TestSQLiteProjectStorageHealthAndLegacyImport(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "projects.json")
	if err := os.WriteFile(legacy, []byte(`[{"ID":"z","Active":false},{"ID":"a","Active":true},{"ID":"bad id","Active":true}]`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CheckHealth(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := store.List(); len(got) != 2 || got[0].ID != "a" || got[1].ID != "z" {
		t.Fatalf("legacy projects = %+v", got)
	}
	if _, err := store.Resolve("z"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("inactive project: %v", err)
	}
	if _, err := store.Resolve("missing"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("missing project: %v", err)
	}
	if err := store.SetActive("missing", true); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("missing update: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckHealth(context.Background()); err == nil {
		t.Fatal("closed store reported healthy")
	}
	if _, err := store.Resolve("a"); err == nil {
		t.Fatal("closed store resolved a project")
	}
	if err := store.SetActive("a", false); err == nil {
		t.Fatal("closed store changed a project")
	}
	if got := store.List(); got != nil {
		t.Fatalf("closed store returned %+v", got)
	}
	if err := store.Create("new"); err == nil {
		t.Fatal("closed store created a project")
	}
	reopened, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Create("a"); !errors.Is(err, project.ErrDuplicate) {
		t.Fatalf("duplicate persisted project: %v", err)
	}
	if got, err := reopened.Resolve("a"); err != nil || !got.Active {
		t.Fatalf("reopened project = %+v, %v", got, err)
	}
}

func TestProjectStorageFailureBoundaries(t *testing.T) {
	ctx := context.Background()
	for _, store := range []*project.Store{nil, project.NewStore()} {
		if err := store.CheckHealth(ctx); err == nil {
			t.Fatal("non-durable store reported healthy")
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.json")
	if err := os.WriteFile(path, []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := project.NewPersistentStore(path); err == nil {
		t.Fatal("invalid persistence accepted")
	}
	if _, err := project.NewPersistentStore(dir); err == nil {
		t.Fatal("directory accepted as persistent file")
	}
	if _, err := project.NewSQLiteStore(filepath.Join(dir, "missing", "db")); err == nil {
		t.Fatal("unavailable SQLite path accepted")
	}
	store := project.NewStore(project.Project{ID: "bad id"}, project.Project{ID: "z"}, project.Project{ID: "a"})
	if got := store.List(); len(got) != 2 || got[0].ID != "a" {
		t.Fatalf("validated sorted list: %+v", got)
	}
	if err := store.SetActive("bad id", true); !errors.Is(err, project.ErrInvalidID) {
		t.Fatalf("invalid update: %v", err)
	}
	if err := store.Create("a"); !errors.Is(err, project.ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
}

// A policy transaction can hold the SQLite writer reservation while resolving
// the project's committed state. A pending project write must not hold a
// process lock needed by that authorization read.
func TestSQLiteProjectReadDuringReservedWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.sqlite")
	store, err := project.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Create("alpha"); err != nil {
		t.Fatal(err)
	}
	policy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer policy.Close()
	tx, err := policy.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE projects SET active=active WHERE id='alpha'"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	written := make(chan error, 1)
	go func() {
		close(started)
		written <- store.SetActive("alpha", false)
	}()
	<-started
	select {
	case err := <-written:
		t.Fatalf("project write bypassed the reserved writer: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	read := make(chan error, 1)
	go func() {
		model, err := store.Resolve("alpha")
		if err != nil {
			read <- err
			return
		}
		if !model.Active {
			read <- errors.New("uncommitted project deactivation became visible")
			return
		}
		models := store.List()
		if len(models) != 1 || models[0].ID != "alpha" || !models[0].Active {
			read <- errors.New("committed project inventory unavailable")
			return
		}
		read <- nil
	}()
	select {
	case err := <-read:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("project reads waited for a writer blocked by the shared policy reservation")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("project deactivation did not finish after releasing the policy reservation")
	}
	if _, err := store.Resolve("alpha"); !errors.Is(err, project.ErrInactive) {
		t.Fatalf("deactivation not visible after commit: %v", err)
	}
}
