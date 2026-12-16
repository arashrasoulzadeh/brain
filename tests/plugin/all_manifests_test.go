package plugin_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brain/internal/plugin"
)

func TestEveryPluginManifestAuthorizesItsSources(t *testing.T) {
	entries, err := os.ReadDir("../../plugins")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "sdk-typescript" {
			continue
		}
		pluginDirectory := filepath.Join("../../plugins", entry.Name())
		manifestPath := filepath.Join(pluginDirectory, "plugin.yaml")
		if _, err := os.Stat(manifestPath); err != nil {
			t.Errorf("plugin %q has no manifest: %v", entry.Name(), err)
			continue
		}
		manifest, err := plugin.LoadManifest(manifestPath)
		if err != nil {
			t.Errorf("plugin %q manifest: %v", entry.Name(), err)
			continue
		}
		if err := plugin.ValidatePluginSources(pluginDirectory, manifest); err != nil {
			t.Errorf("plugin %q sources: %v", entry.Name(), err)
		}
		declaredSources := map[string]bool{}
		for _, source := range manifest.SourceFiles {
			declaredSources[source] = true
		}
		if err := filepath.WalkDir(pluginDirectory, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".ts") {
				return nil
			}
			relative, err := filepath.Rel(pluginDirectory, path)
			if err != nil {
				return err
			}
			if !declaredSources[filepath.ToSlash(relative)] {
				t.Errorf("plugin %q has undeclared TypeScript source %q", manifest.ID, relative)
			}
			return nil
		}); err != nil {
			t.Errorf("plugin %q source inventory: %v", entry.Name(), err)
		}
		if strings.TrimSpace(manifest.Title) == "" || strings.TrimSpace(manifest.Description) == "" {
			t.Errorf("plugin %q must declare title and description", entry.Name())
		}
		capabilities := map[string]bool{}
		for _, capability := range manifest.Capabilities {
			capabilities[capability] = true
		}
		for _, route := range manifest.Routes {
			if !capabilities[route.Capability] {
				t.Errorf("plugin %q route %q lacks declared capability %q", entry.Name(), route.Operation, route.Capability)
			}
		}
	}
}

func TestDocumentationIncludesObservationContract(t *testing.T) {
	manifest, err := plugin.LoadManifest("../../plugins/analytics/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	docs := plugin.Documentation(manifest)
	for _, fragment := range []string{"analytics.captured", "rooms.connected", "observeRoomConnected", "observe.rooms.connected", "persist: true"} {
		if !strings.Contains(docs, fragment) {
			t.Errorf("missing observation contract %q", fragment)
		}
	}
}

func TestBundledPluginAdminWorkspaceInventory(t *testing.T) {
	aliases := map[string]string{
		"access-management": "access-management",
		"analytics":         "analytics",
		"arena":             "arena",
		"auth":              "auth",
		"files":             "files",
		"functions":         "workflows",
		"games":             "games",
		"invites":           "invitations",
		"leaderboards":      "leaderboards",
		"matchmaking":       "matchmaking",
		"pvp":               "pvp",
		"rooms":             "rooms",
		"subscriptions":     "subscriptions",
		"tables":            "database",
	}
	entries, err := os.ReadDir("../../plugins")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "sdk-typescript" {
			continue
		}
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			m, err := plugin.LoadManifest(filepath.Join("../../plugins", name, "plugin.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if name == "dashboard" {
				// Trusted lifecycle operations already have dedicated host pages.
				return
			}
			spec := m.AdminForOperator()
			if spec == nil || len(spec.Pages) == 0 {
				t.Fatal("plugin has no operator workspace")
			}
			if name == "database" {
				// Native PostgreSQL has its own manifest-generated workspace.
				// The legacy database alias remains owned by Tables.
				for _, page := range spec.Pages {
					if page.ID == "records" && page.LegacyRoute == "relational-database" && page.Inventory != nil && len(page.Actions) > 0 {
						return
					}
				}
				t.Fatal("native relational records workspace missing or collides with legacy Tables")
			}
			if name == "template" {
				// The example exposes its generated model editor.
				for _, page := range spec.Pages {
					if page.Model != nil {
						return
					}
				}
				t.Fatal("template model editor missing")
			}
			alias, ok := aliases[name]
			if !ok {
				t.Fatal("new bundled plugin needs an explicit admin workspace decision")
			}
			for _, page := range spec.Pages {
				if page.LegacyRoute == alias && len(page.Actions) > 0 {
					return
				}
			}
			t.Fatalf("missing admin workspace alias %q", alias)
		})
	}
}
