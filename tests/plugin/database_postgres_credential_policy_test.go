package plugin_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	adminservice "brain/internal/admin"
	"brain/internal/database"
	operatorstore "brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
)

func verifyPostgresCredentialPolicy(t *testing.T, ctx context.Context, admin *sql.DB, store *database.Store, projectID string, manifest plugin.Manifest) {
	t.Helper()
	t.Run("postgres_credential_policy", func(t *testing.T) {
		allow := func() error { return nil }
		policy := project.WithCaller(ctx, projectID, database.ProjectPolicyPrincipal)
		snapshot, err := store.LoadProjectPolicy(policy, allow)
		if err != nil {
			t.Fatal(err)
		}
		// Independent catalog-only brokers share neither registry state nor SQLite.
		catalog := func() *plugin.Registry {
			r := plugin.NewRegistry(1)
			for _, m := range []plugin.Manifest{accessManifest(t), manifest} {
				if err := r.Register(m); err != nil {
					t.Fatal(err)
				}
			}
			return r
		}
		first, second := catalog(), catalog()
		const table = "policy_items"
		if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: table, Columns: []database.ColumnDefinition{{Name: "name", Type: "string"}}}); err != nil {
			t.Fatal(err)
		}
		review, err := database.ReviewSchema(ctx, admin, projectID, table)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{ID: "policy-items", Version: 1, Table: table, ExpectedFingerprint: review.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: "private", ServerReads: true, ServerWrites: []string{"insert"}}}, "apply"); err != nil {
			t.Fatal(err)
		}
		credential := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		_, bearer, err := store.IssueServerCredential(credential, []database.ServerCredentialGrant{
			{Database: "database", Table: table, Operation: "read", ReadColumns: []string{"id", "name"}},
			{Database: "database", Table: table, Operation: "insert", ReadColumns: []string{"id", database.VersionColumn}, WriteColumns: []string{"name"}},
		}, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		insert := json.RawMessage(`{"table":"policy_items","fields":{"name":"one"},"idempotency_key":"policy-one"}`)
		run := func(r *plugin.Registry, kind string, body json.RawMessage) (json.RawMessage, error) {
			return r.ExecutePostgresServerCredentialCommand(ctx, store, projectID, bearer, kind, body)
		}
		if raw, err := run(first, "records.insert", insert); !errors.Is(err, plugin.ErrProjectInvalid) || raw != nil {
			t.Fatalf("inactive policy admitted: %v", err)
		}
		var document map[string]any
		if err := json.Unmarshal(snapshot.Document, &document); err != nil {
			t.Fatal(err)
		}
		document["active"] = true
		installation := document["installations"].(map[string]any)[projectID+":"+manifest.ID+"@"+manifest.Version].(map[string]any)
		installation["Config"] = map[string]any{"publishedReads": true, "publishedWrites": true}
		resources := map[string]any{}
		rules := document["access_rules"].([]any)
		for _, kind := range []string{"list", "insert"} {
			route, exists := manifest.Route("database.records." + kind)
			if !exists {
				t.Fatal("credential route missing")
			}
			resources[route.Capability] = map[string]bool{table: true}
			rules = append(rules, map[string]any{"id": "host-" + kind, "revision": strings.Repeat("a", 32), "state": "active", "fields": map[string]any{
				"principal": "host", "plugin": manifest.ID, "version": manifest.Version, "operation": route.Operation, "capability": route.Capability, "resource": table, "allowed": true,
			}})
		}
		installation["Resources"] = resources
		document["access_rules"] = rules
		save := func() {
			t.Helper()
			encoded, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err = store.ReplaceProjectPolicy(policy, snapshot.Revision, encoded, allow)
			if err != nil {
				t.Fatal(err)
			}
		}
		save()
		raw, err := run(first, "records.insert", insert)
		var initial struct{ Record map[string]string }
		if err != nil || json.Unmarshal(raw, &initial) != nil || initial.Record["id"] == "" {
			t.Fatalf("authoritative credential write failed: %v", err)
		}
		replay, err := run(second, "records.insert", insert)
		var repeated struct{ Record map[string]string }
		if err != nil || json.Unmarshal(replay, &repeated) != nil || repeated.Record["id"] != initial.Record["id"] {
			t.Fatalf("independent host replay failed: %v", err)
		}
		read := json.RawMessage(`{"table":"policy_items","columns":["name"]}`)
		page, err := run(second, "records.list", read)
		var rows struct{ Rows []map[string]any }
		if err != nil || json.Unmarshal(page, &rows) != nil || len(rows.Rows) != 1 || rows.Rows[0]["name"] != "one" {
			t.Fatalf("credential read failed: %v", err)
		}
		// Manage the authoritative rules through the existing manifest model
		// contract, without replacing arbitrary policy documents.
		operator := project.WithCaller(ctx, projectID, "operator:root")
		command := func(expected, operation string, payload json.RawMessage) (plugin.ProjectPolicyRuleResult, error) {
			return first.ExecutePostgresAccessRuleCommand(operator, store, expected, operation, payload, allow)
		}
		pageResult, err := command("", "access.rules.list", json.RawMessage(`{}`))
		if err != nil || pageResult.Revision != snapshot.Revision {
			t.Fatalf("authoritative list failed: %v", err)
		}
		route, _ := manifest.Route("database.records.insert")
		denyInput, err := json.Marshal(map[string]any{"id": "deny-host-insert", "fields": map[string]any{
			"principal": "host", "plugin": manifest.ID, "version": manifest.Version, "operation": route.Operation, "capability": route.Capability, "resource": "*", "allowed": false,
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := first.ExecutePostgresAccessRuleCommand(ctx, store, snapshot.Revision, "access.rules.create", denyInput, allow); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("unbound operator admitted: %v", err)
		}
		if _, err := command("", "access.rules.create", denyInput); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("unreviewed policy revision admitted: %v", err)
		}
		if _, err := command("00000000-0000-4000-8000-000000000001", "access.rules.create", denyInput); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale policy revision admitted: %v", err)
		}
		denial := plugin.ErrActorDenied
		calls := 0
		if _, err := first.ExecutePostgresAccessRuleCommand(operator, store, snapshot.Revision, "access.rules.create", denyInput, func() error {
			calls++
			if calls >= 5 {
				return denial
			}
			return nil
		}); !errors.Is(err, denial) {
			t.Fatalf("failed final management authorization: %v", err)
		}
		// The denied write must not consume the reviewed revision.
		created, err := command(snapshot.Revision, "access.rules.create", denyInput)
		if err != nil || created.Revision == snapshot.Revision {
			t.Fatalf("authoritative rule creation failed: %v", err)
		}
		var denyRecord struct {
			Revision string
			State    string
		}
		if json.Unmarshal(created.Result, &denyRecord) != nil || denyRecord.Revision == "" || denyRecord.State != "active" {
			t.Fatal("invalid created rule")
		}
		readResult, err := second.ExecutePostgresAccessRuleCommand(operator, store, created.Revision, "access.rules.read", json.RawMessage(`{"id":"deny-host-insert"}`), allow)
		if err != nil || readResult.Revision != created.Revision || !bytes.Equal(readResult.Result, created.Result) {
			t.Fatalf("independent host rule read failed: %v", err)
		}
		for _, host := range []*plugin.Registry{first, second} {
			if raw, err := run(host, "records.insert", insert); !errors.Is(err, plugin.ErrActorDenied) || raw != nil {
				t.Fatalf("revoked receipt replay admitted: %v", err)
			}
		}
		revokeInput, err := json.Marshal(map[string]string{"id": "deny-host-insert", "revision": denyRecord.Revision})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := command(snapshot.Revision, "access.rules.revoke", revokeInput); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale management write admitted: %v", err)
		}
		revoked, err := second.ExecutePostgresAccessRuleCommand(operator, store, created.Revision, "access.rules.revoke", revokeInput, allow)
		if err != nil || revoked.Revision == created.Revision {
			t.Fatalf("authoritative rule revocation failed: %v", err)
		}
		if _, err := command(revoked.Revision, "access.rules.revoke", revokeInput); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale rule revision admitted: %v", err)
		}
		raw, err = run(first, "records.insert", insert)
		var restored struct{ Record map[string]string }
		if err != nil || json.Unmarshal(raw, &restored) != nil || restored.Record["id"] != initial.Record["id"] {
			t.Fatalf("revoked deny did not restore authorized receipt replay: %v", err)
		}
		// The existing operator service must authenticate the actor rather
		// than trusting a project-scoped context constructed by a caller.
		operators := &operatorstore.Store{}
		digest := func(value string) string { return value }
		if _, err := operators.Bootstrap("root", "secret", digest); err != nil {
			t.Fatal(err)
		}
		token, err := operators.AuthenticateSession("root", "secret", digest, func() string { return "operator-policy-session" })
		if err != nil {
			t.Fatal(err)
		}
		actor, ok := operators.ValidateSession(token)
		if !ok {
			t.Fatal("operator session missing")
		}
		service := adminservice.NewLifecycleService(operators, first)
		revokeGrant := plugin.ProjectPolicyRestriction{Action: "plugin.revoke", PluginID: manifest.ID, Version: manifest.Version, Capability: route.Capability}
		if _, err := service.RestrictPostgresProjectPolicy(ctx, operatorstore.Actor{ID: "root", Kind: operatorstore.ActorOperator}, store, projectID, revoked.Revision, revokeGrant); !errors.Is(err, operatorstore.ErrOperatorRequired) {
			t.Fatalf("forged operator admitted: %v", err)
		}
		if _, err := service.RestrictPostgresProjectPolicy(ctx, actor, store, projectID, created.Revision, revokeGrant); !errors.Is(err, plugin.ErrModelConflict) {
			t.Fatalf("stale policy restriction admitted: %v", err)
		}
		listed, err := service.ExecutePostgresAccessRuleCommand(ctx, actor, store, projectID, revoked.Revision, "access.rules.list", json.RawMessage(`{}`))
		if err != nil || listed.Revision != revoked.Revision {
			t.Fatalf("authenticated rule listing failed: %v", err)
		}
		guardCalls := 0
		if _, err := first.RestrictPostgresProjectPolicy(operator, store, revoked.Revision, revokeGrant, func() error {
			guardCalls++
			if guardCalls >= 4 {
				return plugin.ErrActorDenied
			}
			return nil
		}); !errors.Is(err, plugin.ErrActorDenied) {
			t.Fatalf("failed restriction commit admitted: %v", err)
		}
		grantRevision, err := service.RestrictPostgresProjectPolicy(ctx, actor, store, projectID, revoked.Revision, revokeGrant)
		if err != nil || grantRevision == revoked.Revision {
			t.Fatalf("capability revocation failed: %v", err)
		}
		for _, host := range []*plugin.Registry{first, second} {
			if raw, err := run(host, "records.insert", insert); !errors.Is(err, plugin.ErrGrantDenied) || raw != nil {
				t.Fatalf("revoked capability admitted receipt replay: %v", err)
			}
		}
		stop := plugin.ProjectPolicyRestriction{Action: "plugin.stop-immediate", PluginID: manifest.ID, Version: manifest.Version}
		stopped, err := service.RestrictPostgresProjectPolicy(ctx, actor, store, projectID, grantRevision, stop)
		if err != nil || stopped == grantRevision {
			t.Fatalf("immediate stop failed: %v", err)
		}
		if raw, err := run(second, "records.list", read); !errors.Is(err, plugin.ErrGrantDenied) || raw != nil {
			t.Fatalf("stopped installation admitted read: %v", err)
		}
		if err := operators.RevokeSession(token); err != nil {
			t.Fatal(err)
		}
		deactivate := plugin.ProjectPolicyRestriction{Action: "project.deactivate"}
		if _, err := service.RestrictPostgresProjectPolicy(ctx, actor, store, projectID, stopped, deactivate); !errors.Is(err, operatorstore.ErrOperatorRequired) {
			t.Fatalf("revoked session admitted: %v", err)
		}
		inactive, err := second.RestrictPostgresProjectPolicy(operator, store, stopped, deactivate, allow)
		if err != nil || inactive == stopped {
			t.Fatalf("project deactivation failed: %v", err)
		}
		if raw, err := run(first, "records.list", read); !errors.Is(err, plugin.ErrProjectInvalid) || raw != nil {
			t.Fatalf("inactive project admitted read: %v", err)
		}
		ns, _ := database.Names(projectID)
		schema, _ := database.QuoteIdentifier(ns.Schema)
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT count(*) FROM "+schema+`."policy_items"`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("policy replay changed durable effects: %d %v", count, err)
		}
	})
}
