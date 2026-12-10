package database_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
	"brain/internal/router"
)

func verifyRouterWatchManagement(t *testing.T, ctx context.Context, store *database.Store, alpha, beta string, call func(string, string, any) (router.Response, error)) {
	t.Helper()
	t.Run("watch_router_management", func(t *testing.T) {
		caller := project.WithCaller(ctx, beta, database.WatchStorePrincipal)
		allow := func() error { return nil }
		denied := errors.New("fixture authorization revoked")
		deny := func() error { return denied }
		binding := database.DurableWatchBinding{
			PluginVersion: "1.0.0", Table: "items", Principal: "public",
			Scope: database.WatchScope{Mode: "public", Fingerprint: strings.Repeat("a", 64)},
		}
		opened, err := store.OpenDatabaseWatch(caller, binding, time.Minute, allow)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(opened.Ticket))
		digest := hex.EncodeToString(sum[:])
		const prefix = "project.database.watches."
		list := func(pid string, input any, want int) []database.DatabaseWatchSummary {
			t.Helper()
			res, err := call(pid, prefix+"list", input)
			if err != nil {
				t.Fatal(err)
			}
			rows := res.Data.(map[string]any)["watches"].([]database.DatabaseWatchSummary)
			if len(rows) != want || rows == nil {
				t.Fatalf("watch inventory: got %d, want %d", len(rows), want)
			}
			raw, err := res.MarshalJSONBytes()
			if err != nil || strings.Contains(string(raw), opened.Ticket) {
				t.Fatal("inventory exposed raw ticket")
			}
			return rows
		}
		if rows := list(beta, map[string]any{}, 1); rows[0].TicketDigest != digest || !rows[0].Active {
			t.Fatal("watch missing from inventory")
		}
		list(beta, map[string]any{"table": " items "}, 1)
		list(beta, map[string]any{"table": "other"}, 0)
		list(alpha, map[string]any{}, 0)
		res, err := call(beta, prefix+"health", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		health := res.Data.(database.DatabaseWatchHealthSnapshot)
		if health.ActiveCount != 1 || health.PublicCount != 1 || health.ExpiredCount != 0 {
			t.Fatalf("incorrect watch health: %+v", health)
		}
		if snap, err := store.DatabaseWatchHealth(caller, deny); !errors.Is(err, denied) || snap != (database.DatabaseWatchHealthSnapshot{}) {
			t.Fatalf("denied health exposed a snapshot: %v", err)
		}
		if removed, err := store.RevokeDatabaseWatchByDigest(caller, digest, deny); !errors.Is(err, denied) || removed {
			t.Fatalf("denied revoke reported success: %v", err)
		}
		list(beta, map[string]any{}, 1)
		if _, err := store.PollDatabaseWatch(caller, binding, opened.Ticket, opened.Revision, allow); err != nil {
			t.Fatalf("denied revoke removed watch: %v", err)
		}
		in := map[string]any{"ticket_digest": digest}
		res, err = call(alpha, prefix+"revoke", in)
		if err != nil || res.Data.(map[string]any)["revoked"] != false {
			t.Fatalf("foreign project could revoke watch: %v", err)
		}
		for _, invalid := range []string{"invalid", strings.Repeat("a", 128), strings.Repeat("A", 64), strings.Repeat("g", 64)} {
			res, err = call(beta, prefix+"revoke", map[string]any{"ticket_digest": invalid})
			if typed, ok := router.AsError(err); !ok || typed.Status != http.StatusBadRequest || res.Data != nil {
				t.Fatalf("invalid digest accepted: %v", err)
			}
		}
		res, err = call(beta, prefix+"revoke", in)
		if err != nil || res.Data.(map[string]any)["revoked"] != true {
			t.Fatalf("watch revoke failed: %v", err)
		}
		list(beta, map[string]any{}, 0)
		if _, err := store.PollDatabaseWatch(caller, binding, opened.Ticket, opened.Revision, allow); !errors.Is(err, database.ErrConflict) {
			t.Fatalf("revoked watch remains usable: %v", err)
		}
		res, err = call(beta, prefix+"revoke", in)
		if err != nil || res.Data.(map[string]any)["revoked"] != false {
			t.Fatalf("repeated revoke reported a deletion: %v", err)
		}
	})
}
