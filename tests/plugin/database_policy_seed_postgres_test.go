package plugin_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyLegacyProjectPolicySeed(t *testing.T, ctx context.Context, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("legacy_project_policy_seed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy.sqlite")
		projects, err := project.NewSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		defer projects.Close()
		for _, id := range []string{projectID, "foreign"} {
			if err := projects.Create(id); err != nil {
				t.Fatal(err)
			}
		}
		r, _ := accessRegistryAtPath(t, path, manifest)
		for _, id := range []string{projectID, "foreign"} {
			installAccessTestPlugin(t, r, id, accessManifest(t), &contractWorker{ready: true})
			installAccessTestPlugin(t, r, id, manifest, &contractWorker{ready: true})
		}
		route, exists := manifest.Route("database.records.list")
		if !exists {
			t.Fatal("database list route missing")
		}
		if err := r.GrantResource(projectID, manifest.ID, manifest.Version, route.Capability, "items"); err != nil {
			t.Fatal(err)
		}
		createAccessRule(t, r, projectID, "allow", "operator:root", manifest, route, "items", true)
		createAccessRule(t, r, projectID, "deny", "operator:root", manifest, route, "*", false)
		revision := createAccessRule(t, r, projectID, "revoked", "operator:root", manifest, route, "items", true)
		revokeAccessRule(t, r, projectID, "revoked", revision)
		createAccessRule(t, r, "foreign", "foreign-rule", "operator:root", manifest, route, "*", true)
		// Inactive projects must migrate as inactive, not be reactivated.
		if err := projects.SetActive(projectID, false); err != nil {
			t.Fatal(err)
		}
		source, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		if _, err := plugin.PrepareLegacyProjectPolicy(ctx, source, "missing"); !errors.Is(err, plugin.ErrProjectInvalid) {
			t.Fatalf("missing source project admitted: %v", err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := plugin.PrepareLegacyProjectPolicy(ctx, source, projectID)
		if err != nil {
			t.Fatal(err)
		}
		allow := func() error { return nil }
		denied := errors.New("operator confirmation withdrawn")
		if _, err := prepared.Seed(ctx, store, func() error { return denied }); !errors.Is(err, denied) {
			t.Fatalf("denied policy import: %v", err)
		}
		caller := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		if _, err := store.LoadProjectPolicy(caller, allow); !errors.Is(err, database.ErrProjectPolicy) {
			t.Fatalf("denied import created authority: %v", err)
		}
		result, err := prepared.Seed(ctx, store, allow)
		if err != nil || result.Reused || result.Active || result.Installations != 2 || result.AccessRules != 3 || len(result.SHA256) != 64 {
			t.Fatalf("policy seed: %+v %v", result, err)
		}
		repeated, err := prepared.Seed(ctx, store, allow)
		if err != nil || !repeated.Reused || repeated.Revision != result.Revision || repeated.SHA256 != result.SHA256 {
			t.Fatalf("identical seed was not idempotent: %+v %v", repeated, err)
		}
		snapshot, err := store.LoadProjectPolicy(caller, allow)
		if err != nil || snapshot.Revision != result.Revision {
			t.Fatalf("policy readback: %v", err)
		}
		var document struct {
			ProjectID     string                         `json:"project_id"`
			Active        bool                           `json:"active"`
			Installations map[string]plugin.Installation `json:"installations"`
			AccessRules   []struct {
				ID     string
				State  string
				Fields map[string]any
			} `json:"access_rules"`
		}
		if err := json.Unmarshal(snapshot.Document, &document); err != nil || document.ProjectID != projectID || document.Active || len(document.AccessRules) != 3 {
			t.Fatalf("wrong policy projection: %v", err)
		}
		for _, installation := range document.Installations {
			if installation.ProjectID != projectID {
				t.Fatal("foreign installation migrated")
			}
		}
		installed := document.Installations[projectID+":"+manifest.ID+"@"+manifest.Version]
		if !installed.Resources[route.Capability]["items"] || !installed.Grants[route.Capability] {
			t.Fatal("resource grant was lost")
		}
		if document.AccessRules[0].ID != "allow" || document.AccessRules[0].Fields["allowed"] != true ||
			document.AccessRules[1].ID != "deny" || document.AccessRules[1].Fields["allowed"] != false ||
			document.AccessRules[2].ID != "revoked" || document.AccessRules[2].State != "revoked" {
			t.Fatal("allow, deny or revoked rule was lost")
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("policy seed modified the SQLite source")
		}
		if err := projects.SetActive(projectID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := prepared.Seed(ctx, store, allow); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("changed source reused stale snapshot: %v", err)
		}
		changed, err := plugin.PrepareLegacyProjectPolicy(ctx, source, projectID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := changed.Seed(ctx, store, allow); !errors.Is(err, database.ErrSnapshotConflict) {
			t.Fatalf("changed source replaced existing authority: %v", err)
		}
		still, err := store.LoadProjectPolicy(caller, allow)
		if err != nil || still.Revision != result.Revision {
			t.Fatal("conflicting import modified policy authority")
		}
	})
}
