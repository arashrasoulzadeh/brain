package plugin_test

import (
	"errors"
	"testing"

	"brain/internal/plugin"
)

func TestRegistryRestoresInstallationLifecycleFromSQLite(t *testing.T) {
	path := t.TempDir() + "/lifecycle.sqlite"
	storage, err := plugin.OpenSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	manifest := plugin.Manifest{ID: "sample", Title: "Sample", Version: "1.0.0", HostAPI: 1, Capabilities: []string{"sample.read"}}
	first := plugin.NewRegistry(1)
	if err := first.Register(manifest); err != nil {
		t.Fatal(err)
	}
	first.BindSQLiteStorage(storage)
	if err := first.Install("dev", manifest.ID, manifest.Version); err != nil {
		t.Fatal(err)
	}
	if err := first.SetReadiness(manifest.ID, manifest.Version, true); err != nil {
		t.Fatal(err)
	}
	if err := first.Grant("dev", manifest.ID, manifest.Version, "sample.read"); err != nil {
		t.Fatal(err)
	}
	if err := first.Enable("dev", manifest.ID, manifest.Version); err != nil {
		t.Fatal(err)
	}

	second := plugin.NewRegistry(1)
	if err := second.Register(manifest); err != nil {
		t.Fatal(err)
	}
	second.BindSQLiteStorage(storage)
	status, err := second.Status("dev", manifest.ID, manifest.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Ready || !status.Enabled || len(status.Grants) != 1 || status.Grants[0] != "sample.read" {
		t.Fatalf("restored status = %#v", status)
	}
}

func TestRegistryRebindDoesNotRepublishRemovedInstallation(t *testing.T) {
	storage, err := plugin.OpenSQLiteStorage(t.TempDir() + "/lifecycle.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	m := plugin.Manifest{ID: "sample", Version: "1.0.0", HostAPI: 1, Capabilities: []string{"read"}}
	restore := func() *plugin.Registry {
		t.Helper()
		r := plugin.NewRegistry(1)
		if err := r.Register(m); err != nil {
			t.Fatal(err)
		}
		if err := r.BindRegistryStorage(storage); err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := restore()
	for _, change := range []func() error{
		func() error { return first.Install("alpha", m.ID, m.Version) },
		func() error { return first.SetReadiness(m.ID, m.Version, true) },
		func() error { return first.Grant("alpha", m.ID, m.Version, "read") },
		func() error { return first.Enable("alpha", m.ID, m.Version) },
	} {
		if err := change(); err != nil {
			t.Fatal(err)
		}
	}
	second := restore()
	if err := second.Remove("alpha", m.ID, m.Version); err != nil {
		t.Fatal(err)
	}
	if err := first.BindRegistryStorage(storage); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Status("alpha", m.ID, m.Version); !errors.Is(err, plugin.ErrNotInstalled) {
		t.Fatalf("removed installation survived restore: %v", err)
	}
	if err := first.FlushLifecycleState(); err != nil {
		t.Fatal(err)
	}
	third := restore()
	if _, err := third.Status("alpha", m.ID, m.Version); !errors.Is(err, plugin.ErrNotInstalled) {
		t.Fatalf("removed installation republished: %v", err)
	}
}

func TestRegistryRejectsMismatchedDurableInstallationIdentity(t *testing.T) {
	storage, err := plugin.OpenSQLiteStorage(t.TempDir() + "/lifecycle.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	m := plugin.Manifest{ID: "sample", Version: "1.0.0", HostAPI: 1, Capabilities: []string{"read"}}
	r := plugin.NewRegistry(1)
	if err := r.Register(m); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveRegistryState(map[string]plugin.Installation{
		"alpha:sample@1.0.0": {ProjectID: "beta", PluginID: m.ID, Version: m.Version, Enabled: true, Grants: map[string]bool{"read": true}},
	}, map[string]bool{"sample@1.0.0": true}); err != nil {
		t.Fatal(err)
	}
	if err := r.BindRegistryStorage(storage); !errors.Is(err, plugin.ErrLifecycleStorage) {
		t.Fatalf("mismatched installation accepted: %v", err)
	}
	if _, err := r.Status("alpha", m.ID, m.Version); !errors.Is(err, plugin.ErrNotInstalled) {
		t.Fatalf("invalid restore exposed foreign installation: %v", err)
	}
}
