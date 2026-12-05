package plugin_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresMultiHostObservationDispatcher(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, dbManifest, authManifest, fnManifest plugin.Manifest) {
	t.Helper()
	t.Run("multi_host_postgres_observation_handoff_and_drain", func(t *testing.T) {
		allow := func() error { return nil }
		ns, err := database.Names(projectID)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := database.QuoteIdentifier(ns.Schema)
		if err != nil {
			t.Fatal(err)
		}

		// Create a dedicated table with owner exposure + scoped capture so shared fixture tables remain untouched.
		tbl := database.TableDefinition{
			Name: "mh_obs_items",
			Columns: []database.ColumnDefinition{
				{Name: "owner", Type: "string"},
				{Name: "name", Type: "string"},
			},
		}
		if err := database.ApplyTableDefinition(ctx, admin, projectID, tbl); err != nil {
			t.Fatal(err)
		}
		rev1, err := database.ReviewSchema(ctx, admin, projectID, tbl.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "mh-obs-items-policy", Version: 1, Table: tbl.Name, ExpectedFingerprint: rev1.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "owner", OwnerColumn: "owner", ReadColumns: []string{"id", database.VersionColumn, "name"}},
		}, "apply"); err != nil {
			t.Fatal(err)
		}
		rev2, err := database.ReviewSchema(ctx, admin, projectID, tbl.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: "mh-obs-items-capture", Version: 2, Table: tbl.Name, ExpectedFingerprint: rev2.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}},
		}, "apply"); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
			t.Fatal(err)
		}

		obsManifest := plugin.Manifest{
			ID:           "pg_obs_sink",
			Version:      "1.0.0",
			HostAPI:      1,
			Entry:        "index.ts",
			SourceFiles:  []string{"index.ts"},
			Capabilities: []string{"observe.database.tableChanged"},
			Routes: []plugin.Route{
				{Operation: "pg_obs_sink.ping", Function: "ping", Capability: "observe.database.tableChanged"},
			},
			Observers: []plugin.ObserverSpec{
				{Plugin: "database", Event: "tableChanged", Function: "onTableChanged", Capability: "observe.database.tableChanged"},
			},
		}

		// Save and restore _brain_project_policy so subsequent subtests are unaffected.
		policyCtx := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		original, err := store.LoadProjectPolicy(policyCtx, allow)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cur, err := store.LoadProjectPolicy(policyCtx, allow); err == nil {
				_, _ = store.ReplaceProjectPolicy(policyCtx, cur.Revision, original.Document, allow)
			}
		}()

		setObserverPolicy := func(obsEnabled bool) {
			t.Helper()
			cur, err := store.LoadProjectPolicy(policyCtx, allow)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(original.Document, &doc); err != nil {
				t.Fatal(err)
			}
			doc["active"] = true
			readiness := doc["readiness"].(map[string]any)
			readiness[dbManifest.ID+"@"+dbManifest.Version] = true
			readiness[obsManifest.ID+"@"+obsManifest.Version] = true
			installations := doc["installations"].(map[string]any)
			dbGrants := map[string]any{}
			for _, capName := range dbManifest.Capabilities {
				dbGrants[capName] = true
			}
			dbKey := projectID + ":" + dbManifest.ID + "@" + dbManifest.Version
			if dbInst, ok := installations[dbKey].(map[string]any); ok {
				dbInst["Enabled"] = true
				dbInst["Draining"] = false
				dbInst["Grants"] = dbGrants
				dbInst["Resources"] = map[string]any{
					"database.changes.read": map[string]bool{tbl.Name: true},
				}
				dbInst["Config"] = map[string]any{
					"observationDelivery": true,
				}
			}
			obsKey := projectID + ":" + obsManifest.ID + "@" + obsManifest.Version
			installations[obsKey] = map[string]any{
				"ProjectID": projectID,
				"PluginID":  obsManifest.ID,
				"Version":   obsManifest.Version,
				"Enabled":   obsEnabled,
				"Draining":  false,
				"Promoted":  true,
				"Grants":    map[string]bool{"observe.database.tableChanged": true},
				"Resources": map[string]any{},
				"Config":    map[string]any{},
			}
			doc["access_rules"] = []any{
				map[string]any{
					"id":       "allow-host-changes-mh-obs",
					"revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
					"state":    "active",
					"fields": map[string]any{
						"principal":  "host",
						"plugin":     dbManifest.ID,
						"version":    dbManifest.Version,
						"operation":  "database.changes.list",
						"capability": "database.changes.read",
						"resource":   tbl.Name,
						"allowed":    true,
					},
				},
			}
			encoded, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.ReplaceProjectPolicy(policyCtx, cur.Revision, encoded, allow); err != nil {
				t.Fatal(err)
			}
		}
		setObserverPolicy(true)

		// Build two independent Registry hosts sharing ONLY the PostgreSQL store!
		hostA := plugin.NewRegistry(1)
		hostB := plugin.NewRegistry(1)
		acc := accessManifest(t)
		for _, host := range []*plugin.Registry{hostA, hostB} {
			for _, m := range []plugin.Manifest{dbManifest, authManifest, fnManifest, acc, obsManifest} {
				if err := host.Register(m); err != nil {
					t.Fatal(err)
				}
				if err := host.SetReadiness(m.ID, m.Version, true); err != nil {
					t.Fatal(err)
				}
			}
		}

		var hostBReceived int
		var emitRecursive bool
		if err := hostB.BindWorker(projectID, obsManifest.ID, obsManifest.Version, step6FuncWorker{
			readyFn: func() bool { return true },
			invokeFn: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				hostBReceived++
				resp := plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: json.RawMessage(`{"ok":true}`)}
				if emitRecursive {
					resp.Observations = []plugin.ObservationIntent{{Event: "tableChanged", Payload: json.RawMessage(`{"table":"mh_obs_items"}`)}}
				}
				return resp
			},
		}); err != nil {
			t.Fatal(err)
		}

		// Open a PostgreSQL watch on mh_obs_items so we verify watch rotation during handoff.
		revAfter, err := database.ReviewSchema(ctx, admin, projectID, tbl.Name)
		if err != nil {
			t.Fatal(err)
		}
		sessDigest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		watchBinding := database.DurableWatchBinding{
			PluginVersion: dbManifest.Version,
			Table:         tbl.Name,
			Principal:     "user:" + projectID + ":alice",
			SessionDigest: sessDigest,
			Scope: database.WatchScope{
				Revision:    revAfter.Version,
				Fingerprint: revAfter.Fingerprint,
				Mode:        "owner",
			},
		}
		watchCtx := project.WithCaller(ctx, projectID, database.WatchStorePrincipal)
		opened, err := store.OpenDatabaseWatch(watchCtx, watchBinding, time.Minute, allow)
		if err != nil {
			t.Fatalf("open watch failed: %v", err)
		}

		// Commit a write to mh_obs_items (creating a scoped _brain_outbox event).
		insertItem := func(key, name string) {
			cmd, err := database.DecodeCommand("records.insert", []byte(`{"table":"`+tbl.Name+`","fields":{"owner":"`+projectID+`:alice","name":"`+name+`"},"idempotency_key":"`+key+`"}`))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
				_, err := cmd.Execute(ctx, tx, ns, "operator:root")
				return err
			}, allow); err != nil {
				t.Fatalf("insert %s failed: %v", key, err)
			}
		}
		insertItem("mh-obs-1", "first")

		// Host A performs outbox -> watch rotation + PostgreSQL observation queue handoff.
		handedOff, err := hostA.HandoffPostgresDatabaseChanges(ctx, store, projectID, dbManifest.Version, 10, time.Minute)
		if err != nil || handedOff < 1 {
			t.Fatalf("hostA handoff failed: count=%d err=%v", handedOff, err)
		}
		polled, err := store.PollDatabaseWatch(watchCtx, watchBinding, opened.Ticket, opened.Revision, allow)
		if err != nil || polled.Changed == nil || !*polled.Changed {
			t.Fatalf("expected PostgreSQL watch to be rotated on handoff, got polled=%+v err=%v", polled, err)
		}

		// Host B drains from PostgreSQL _brain_observation_queue (cross-host transfer).
		drained, err := hostB.DrainPostgresObservations(ctx, store, projectID, 10, 30*time.Second)
		if err != nil || drained < 1 || hostBReceived < 1 {
			t.Fatalf("hostB drain failed: drained=%d received=%d err=%v", drained, hostBReceived, err)
		}

		// Recursion prevention: observer returning Observations is dead-lettered!
		emitRecursive = true
		insertItem("mh-obs-2", "second")
		if _, err := hostA.HandoffPostgresDatabaseChanges(ctx, store, projectID, dbManifest.Version, 10, time.Minute); err != nil {
			t.Fatalf("hostA second handoff failed: %v", err)
		}
		drained2, err := hostB.DrainPostgresObservations(ctx, store, projectID, 10, 30*time.Second)
		if err != nil || drained2 != 0 {
			t.Fatalf("expected recursive observation NOT to count as delivered, got drained=%d err=%v", drained2, err)
		}
		obsCtx := project.WithCaller(ctx, projectID, database.ObservationQueuePrincipal)
		dead, err := store.ListDeadLetterObservations(obsCtx, 10, allow)
		if err != nil || len(dead) == 0 {
			t.Fatalf("expected dead-lettered recursive observation, got dead=%+v err=%v", dead, err)
		}

		// Policy revocation fencing: disabling observer in _brain_project_policy prevents hostB from delivering!
		emitRecursive = false
		prevReceived := hostBReceived
		insertItem("mh-obs-3", "third")
		if _, err := hostA.HandoffPostgresDatabaseChanges(ctx, store, projectID, dbManifest.Version, 10, time.Minute); err != nil {
			t.Fatalf("hostA third handoff failed: %v", err)
		}
		setObserverPolicy(false)
		drained3, err := hostB.DrainPostgresObservations(ctx, store, projectID, 10, 30*time.Second)
		if err != nil || drained3 != 0 || hostBReceived != prevReceived {
			t.Fatalf("revoked observer still ran: drained=%d before=%d after=%d err=%v", drained3, prevReceived, hostBReceived, err)
		}
	})
}
