package database_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyPostgresWatchStore(t *testing.T, ctx context.Context, admin *sql.DB, runtimeURL url.URL, cfg database.PoolConfig, first *database.Store, projectID string) {
	t.Helper()
	t.Run("postgres_cross_host_watch_store", func(t *testing.T) {
		allow := func() error { return nil }
		secondPool, err := database.OpenPool(ctx, runtimeURL.String(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer secondPool.Close()
		second, err := database.NewStore(secondPool, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}

		// Create a public table and an authenticated table with scoped capture enabled.
		for _, spec := range []struct {
			name string
			mode string
		}{
			{"ws_pub_items", "public"},
			{"ws_auth_items", "authenticated"},
		} {
			tbl := database.TableDefinition{
				Name:    spec.name,
				Columns: []database.ColumnDefinition{{Name: "title", Type: "string"}},
			}
			if err := database.ApplyTableDefinition(ctx, admin, projectID, tbl); err != nil {
				t.Fatal(err)
			}
			rev, _ := database.ReviewSchema(ctx, admin, projectID, tbl.Name)
			if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
				ID: spec.name + "-scoped", Version: 1, Table: tbl.Name, ExpectedFingerprint: rev.Fingerprint,
				Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}},
			}, "apply"); err != nil {
				t.Fatal(err)
			}
			rev, _ = database.ReviewSchema(ctx, admin, projectID, tbl.Name)
			if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
				ID: spec.name + "-expose", Version: 2, Table: tbl.Name, ExpectedFingerprint: rev.Fingerprint,
				ReadExposure: &database.ReadExposure{Mode: spec.mode, ReadColumns: []string{"id", "title"}},
			}, "apply"); err != nil {
				t.Fatal(err)
			}
		}

		// Verify WithPublishedWatch accepts public and authenticated callers.
		var pubScope, authScope database.WatchScope
		if err := first.WithPublishedWatch(project.WithCaller(ctx, projectID, "public"), "ws_pub_items", allow, func(_ context.Context, s database.WatchScope) error {
			pubScope = s
			return nil
		}); err != nil || pubScope.Mode != "public" {
			t.Fatalf("public WithPublishedWatch failed: %#v %v", pubScope, err)
		}
		// User caller cannot open public-mode watch; public caller cannot open authenticated-mode watch.
		if err := first.WithPublishedWatch(project.WithCaller(ctx, projectID, "public"), "ws_auth_items", allow, func(context.Context, database.WatchScope) error { return nil }); !errors.Is(err, database.ErrScopeRequired) {
			t.Fatalf("public caller admitted to authenticated watch: %v", err)
		}
		if err := first.WithPublishedWatch(project.WithCaller(ctx, projectID, "user:"+projectID+":alice"), "ws_auth_items", allow, func(_ context.Context, s database.WatchScope) error {
			authScope = s
			return nil
		}); err != nil || authScope.Mode != "authenticated" {
			t.Fatalf("authenticated WithPublishedWatch failed: %#v %v", authScope, err)
		}

		// Host 1 opens a public watch and an authenticated watch in PostgreSQL.
		watchCtx := project.WithCaller(ctx, projectID, database.WatchStorePrincipal)
		pubBinding := database.DurableWatchBinding{
			PluginVersion: "0.1.0", Table: "ws_pub_items", Principal: "public", SessionDigest: "", Scope: pubScope,
		}
		authBinding := database.DurableWatchBinding{
			PluginVersion: "0.1.0", Table: "ws_auth_items", Principal: "user:" + projectID + ":alice", SessionDigest: strings.Repeat("a", 64), Scope: authScope,
		}
		openedPub, err := first.OpenDatabaseWatch(watchCtx, pubBinding, time.Minute, allow)
		if err != nil {
			t.Fatal(err)
		}
		openedAuth, err := first.OpenDatabaseWatch(watchCtx, authBinding, time.Minute, allow)
		if err != nil {
			t.Fatal(err)
		}

		// Host 2 renews the public watch and verifies poll reports unchanged before write.
		renewed, err := second.RenewDatabaseWatch(watchCtx, pubBinding, openedPub.Ticket, 2*time.Minute, allow)
		if err != nil || renewed.ExpiresAt < openedPub.ExpiresAt {
			t.Fatalf("cross-host renew failed: %#v %v", renewed, err)
		}
		polled, err := second.PollDatabaseWatch(watchCtx, pubBinding, openedPub.Ticket, openedPub.Revision, allow)
		if err != nil || polled.Changed == nil || *polled.Changed {
			t.Fatalf("expected unchanged poll before rotation: %#v %v", polled, err)
		}

		// Host 2 rotates matching watches for a public change event; Host 1 observes changed=true!
		delivCtx := project.WithCaller(ctx, projectID, database.DeliveryPrincipal)
		pubEvent := database.ChangeLease{
			Table: "ws_pub_items", Operation: "INSERT", Scoped: true,
			ScopeRevision: pubScope.Revision, Fingerprint: pubScope.Fingerprint,
			NewScope: &database.ChangeScope{Mode: "public"},
		}
		rotated, err := second.RotateDatabaseWatchesForChange(delivCtx, "0.1.0", pubEvent, func(principal, _ string) error {
			return nil
		}, allow)
		if err != nil || rotated != 1 {
			t.Fatalf("expected 1 rotated public watch, got %d %v", rotated, err)
		}
		polledAfter, err := first.PollDatabaseWatch(watchCtx, pubBinding, openedPub.Ticket, openedPub.Revision, allow)
		if err != nil || polledAfter.Changed == nil || !*polledAfter.Changed || polledAfter.Revision == openedPub.Revision {
			t.Fatalf("Host 1 did not observe Host 2 watch rotation: %#v %v", polledAfter, err)
		}

		// Revoked authorization prevents rotation on authenticated watch.
		authEvent := database.ChangeLease{
			Table: "ws_auth_items", Operation: "INSERT", Scoped: true,
			ScopeRevision: authScope.Revision, Fingerprint: authScope.Fingerprint,
			NewScope: &database.ChangeScope{Mode: "authenticated"},
		}
		rotatedRevoked, err := second.RotateDatabaseWatchesForChange(delivCtx, "0.1.0", authEvent, func(principal, _ string) error {
			return errors.New("revoked")
		}, allow)
		if err != nil || rotatedRevoked != 0 {
			t.Fatalf("revoked watch was rotated: %d %v", rotatedRevoked, err)
		}

		// Closing removes the durable watch so subsequent poll fails with ErrConflict.
		if err := first.CloseDatabaseWatch(watchCtx, pubBinding, openedPub.Ticket, allow); err != nil {
			t.Fatal(err)
		}
		if _, err := second.PollDatabaseWatch(watchCtx, pubBinding, openedPub.Ticket, openedPub.Revision, allow); !errors.Is(err, database.ErrConflict) {
			t.Fatalf("closed watch remained pollable: %v", err)
		}
		_ = second.CloseDatabaseWatch(watchCtx, authBinding, openedAuth.Ticket, allow)
	})
}
