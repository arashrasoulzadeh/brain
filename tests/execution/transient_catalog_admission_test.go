package execution_test

import (
	"errors"
	"testing"

	"brain/internal/execution"
)

func TestTransientCatalogRejectsSharedScopeAndPreservesCapacity(t *testing.T) {
	bundle, err := execution.BuildBundle([]execution.BundleFile{{Path: "main.ts", Data: []byte("export {}")}}, 4096)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := execution.NewCatalog(1, int64(len(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	reg := execution.Registration{
		Key:         execution.ArtifactKey{ID: "invocation", Version: "1"},
		Runtime:     execution.Runtime{Kind: "typescript", Profile: "sandboxed"},
		Entrypoints: []string{"functions.call"}, Bundle: bundle,
	}
	if release, err := catalog.RegisterTransient(reg); release != nil || !errors.Is(err, execution.ErrInvalidRequest) {
		t.Fatalf("shared transient admission: %v", err)
	}
	if _, _, err := catalog.Resolve(reg.Key, "functions.call"); !errors.Is(err, execution.ErrArtifactNotFound) {
		t.Fatalf("denied shared artifact became visible: %v", err)
	}
	reg.Key.ProjectID = "project-a"
	release, err := catalog.RegisterTransient(reg)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	other := reg
	other.Key.ProjectID = "project-b"
	if rejected, err := catalog.RegisterTransient(other); rejected != nil || !errors.Is(err, execution.ErrCatalogLimit) {
		t.Fatalf("capacity exhaustion: %v", err)
	}
	if _, _, err := catalog.Resolve(other.Key, "functions.call"); !errors.Is(err, execution.ErrArtifactNotFound) {
		t.Fatalf("denied artifact became visible: %v", err)
	}
	release()
	second, err := catalog.RegisterTransient(other)
	if err != nil {
		t.Fatalf("released capacity not reusable: %v", err)
	}
	defer second()
	if _, _, err := catalog.Resolve(reg.Key, "functions.call"); !errors.Is(err, execution.ErrArtifactNotFound) {
		t.Fatalf("released artifact remained visible: %v", err)
	}
	artifact, _, err := catalog.Resolve(other.Key, "functions.call")
	if err != nil || artifact.ProjectID != other.Key.ProjectID || artifact.Digest != execution.ArtifactDigest(bundle) {
		t.Fatalf("incorrect replacement artifact: %+v, %v", artifact, err)
	}
}
