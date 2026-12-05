package plugin_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/plugin"
	"brain/internal/project"

	"github.com/coder/websocket"
)

func TestDatabaseWatchWebSocketPostgres(t *testing.T) {
	dsn := os.Getenv("BRAIN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set BRAIN_TEST_POSTGRES_DSN to an isolated PostgreSQL integration database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cfg := database.PoolConfig{MaxOpen: 4, MaxIdle: 2, MaxLifetime: time.Minute, IdleTimeout: time.Minute}
	admin, err := database.OpenPool(ctx, dsn, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()

	var entropy [12]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(entropy[:])
	projectID, login := "ws-watch-"+suffix, "ws_watch_"+suffix
	quotedLogin, _ := database.QuoteIdentifier(login)
	ns, _ := database.Names(projectID)
	schema, _ := database.QuoteIdentifier(ns.Schema)
	if _, err := admin.ExecContext(ctx, "CREATE ROLE "+quotedLogin+" LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+suffix+"'"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.ExecContext(cleanup, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		for _, name := range []string{ns.Runtime, ns.Writer, ns.Owner, login} {
			role, _ := database.QuoteIdentifier(name)
			_, _ = admin.ExecContext(cleanup, "DROP ROLE IF EXISTS "+role)
		}
	}()
	if err := database.Provision(ctx, admin, projectID, login); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "UPDATE "+schema+`."_brain_outbox_budget" SET enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
	}

	// Provision three tables: public, authenticated, and owner.
	for _, spec := range []struct {
		name  string
		mode  string
		owner string
		cols  []database.ColumnDefinition
		read  []string
	}{
		{"pub_feed", "public", "", []database.ColumnDefinition{{Name: "title", Type: "string"}}, []string{"id", "title"}},
		{"auth_feed", "authenticated", "", []database.ColumnDefinition{{Name: "title", Type: "string"}}, []string{"id", "title"}},
		{"owner_feed", "owner", "owner", []database.ColumnDefinition{{Name: "owner", Type: "string"}, {Name: "title", Type: "string"}}, []string{"id", "owner", "title"}},
	} {
		if err := database.ApplyTableDefinition(ctx, admin, projectID, database.TableDefinition{Name: spec.name, Columns: spec.cols}); err != nil {
			t.Fatal(err)
		}
		rev, _ := database.ReviewSchema(ctx, admin, projectID, spec.name)
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: spec.name + "-scoped", Version: 1, Table: spec.name, ExpectedFingerprint: rev.Fingerprint,
			Steps: []database.MigrationStep{{Kind: "enable_scoped_capture"}},
		}, "apply"); err != nil {
			t.Fatal(err)
		}
		rev, _ = database.ReviewSchema(ctx, admin, projectID, spec.name)
		if _, err := database.ApplyMigration(ctx, admin, projectID, database.MigrationDefinition{
			ID: spec.name + "-expose", Version: 2, Table: spec.name, ExpectedFingerprint: rev.Fingerprint,
			ReadExposure: &database.ReadExposure{Mode: spec.mode, OwnerColumn: spec.owner, ReadColumns: spec.read},
		}, "apply"); err != nil {
			t.Fatal(err)
		}
	}

	runtimeURL, _ := url.Parse(dsn)
	runtimeURL.User = url.UserPassword(login, suffix)
	poolA, err := database.OpenPool(ctx, runtimeURL.String(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer poolA.Close()
	storeA, _ := database.NewStore(poolA, 5*time.Second)

	// Independent second pool representing Host B.
	poolB, err := database.OpenPool(ctx, runtimeURL.String(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer poolB.Close()
	storeB, _ := database.NewStore(poolB, 5*time.Second)

	dbPath := filepath.Join(t.TempDir(), "ws-watch.sqlite")
	m, err := plugin.LoadManifest("../../plugins/database/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}

	setupHost := func(store *database.Store, initRules bool) (*plugin.Registry, *plugin.SQLiteStorage) {
		r, storage := accessRegistryAtPath(t, dbPath, m, auth)
		if err := r.BindRelationalStorage(store); err != nil {
			t.Fatal(err)
		}
		r.BindProjectResolver(func(id string) (plugin.ProjectSnapshot, error) {
			return plugin.ProjectSnapshot{ID: id, Active: id == projectID}, nil
		})
		r.BindWebSocketRegistry(plugin.NewWebSocketRegistry())
		authWorker := &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
			var in struct{ Token string }
			if json.Unmarshal(req.Payload, &in) != nil {
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: false, ErrorCode: "invalid"}
			}
			var username string
			switch in.Token {
			case "alice-ws-token":
				username = "alice"
			case "bob-ws-token":
				username = "bob"
			default:
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: false, ErrorCode: "unauthorized"}
			}
			acc, err := storage.State(projectID, "auth.accounts", username)
			if err != nil || acc["suspended"] == true {
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: false, ErrorCode: "unauthorized"}
			}
			userID, _ := acc["userId"].(string)
			if userID == "" {
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: false, ErrorCode: "unauthorized"}
			}
			p, _ := json.Marshal(map[string]string{"userId": userID})
			return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: p}
		}}
		if initRules {
			installAccessTestPlugin(t, r, projectID, accessManifest(t), &contractWorker{ready: true})
			installAccessTestPlugin(t, r, projectID, m, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				var in struct{ Table string }
				_ = json.Unmarshal(req.Payload, &in)
				p, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": in.Table})
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: p}
			}})
			installAccessTestPlugin(t, r, projectID, auth, authWorker)
			identityRoute, _ := auth.Route("auth.identity")
			createAccessRule(t, r, projectID, "auth-host-id", "host", auth, identityRoute, "", true)
			if err := r.Configure(projectID, m.ID, m.Version, map[string]any{
				"publishedReads": true, "publishedSubscriptions": true, "observationDelivery": true,
			}); err != nil {
				t.Fatal(err)
			}
			for _, tbl := range []string{"pub_feed", "auth_feed", "owner_feed"} {
				changesRoute, _ := m.Route("database.changes.list")
				_ = r.GrantResource(projectID, m.ID, m.Version, changesRoute.Capability, tbl)
				createAccessRule(t, r, projectID, "chg-"+tbl, "host", m, changesRoute, tbl, true)
				_ = r.GrantResource(projectID, m.ID, m.Version, "database.published.read", tbl)
			}
			for _, op := range []string{
				"database.published.public.list", "database.published.public.watch.open",
				"database.published.public.watch.poll", "database.published.public.watch.renew",
				"database.published.public.watch.close",
			} {
				rt, _ := m.Route(op)
				createAccessRule(t, r, projectID, "pub-"+strings.ReplaceAll(op, ".", "-"), "public", m, rt, "pub_feed", true)
			}
			for _, user := range []string{"alice", "bob"} {
				principal := "user:" + projectID + ":" + user
				for _, tbl := range []string{"auth_feed", "owner_feed"} {
					for _, op := range []string{
						"database.published.user.list", "database.published.user.watch.open",
						"database.published.user.watch.poll", "database.published.user.watch.renew",
						"database.published.user.watch.close",
					} {
						rt, _ := m.Route(op)
						createAccessRule(t, r, projectID, user+"-"+tbl+"-"+strings.ReplaceAll(op, ".", "-"), principal, m, rt, tbl, true)
					}
				}
			}
		} else {
			_ = r.BindWorker(projectID, m.ID, m.Version, &storageCommitWorker{handle: func(req plugin.WorkerRequest) plugin.WorkerResponse {
				var in struct{ Table string }
				_ = json.Unmarshal(req.Payload, &in)
				p, _ := json.Marshal(map[string]any{"approved": true, "operation": req.Operation, "table": in.Table})
				return plugin.WorkerResponse{Protocol: req.Protocol, Success: true, Payload: p}
			}})
			_ = r.BindWorker(projectID, auth.ID, auth.Version, authWorker)
		}
		return r, storage
	}

	hostA, storageA := setupHost(storeA, true)
	hostB, _ := setupHost(storeB, false)

	// Seed verified accounts & sessions for alice and bob.
	seedUser := func(username, token string, suspended bool) {
		sum := sha256.Sum256([]byte(token))
		digest := hex.EncodeToString(sum[:])
		if err := storageA.PutState(projectID, "auth.accounts", username, map[string]any{
			"username": username, "userId": projectID + ":" + username, "passwordHash": "$argon2id$fixture", "suspended": suspended,
		}); err != nil {
			t.Fatal(err)
		}
		if err := storageA.PutState(projectID, "auth.sessions", digest, map[string]any{
			"projectId": projectID, "username": username, "expiresAt": time.Now().Add(time.Hour).UnixMilli(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedUser("alice", "alice-ws-token", false)
	seedUser("bob", "bob-ws-token", false)

	// Mount Host A's WebSocket gateway on an httptest.Server.
	gw := plugin.NewWebSocketGateway(hostA)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(project.WithProject(r.Context(), project.Project{ID: projectID, Slug: projectID, Active: true}))
		gw.ServeHTTP(w, r)
	}))
	defer srv.Close()

	dialWatch := func(bearer string, reqBody map[string]any) *websocket.Conn {
		t.Helper()
		raw, _ := json.Marshal(reqBody)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/"+projectID+"/ws", bytes.NewReader(raw))
		req.Header.Set("Origin", srv.URL)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("ticket issue failed: status=%d body=%v", resp.StatusCode, reqBody)
		}
		var out struct{ Ticket string }
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Ticket == "" {
			t.Fatalf("invalid ticket response: %v", err)
		}
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/" + projectID + "/ws"
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			Subprotocols: []string{"brain.v1", "ticket." + out.Ticket},
			HTTPHeader:   http.Header{"Origin": []string{srv.URL}},
		})
		if err != nil {
			t.Fatalf("websocket dial failed: %v", err)
		}
		return conn
	}

	readFrame := func(conn *websocket.Conn) map[string]any {
		t.Helper()
		readCtx, done := context.WithTimeout(ctx, 5*time.Second)
		defer done()
		_, data, err := conn.Read(readCtx)
		if err != nil {
			t.Fatalf("websocket read failed: %v", err)
		}
		var frame map[string]any
		if err := json.Unmarshal(data, &frame); err != nil {
			t.Fatalf("invalid JSON frame: %s", string(data))
		}
		return frame
	}

	insertViaHostB := func(table string, fields map[string]any, key string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"table": table, "fields": fields, "idempotency_key": key})
		cmd, err := database.DecodeCommand("records.insert", raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := storeB.WithinProject(project.WithCaller(ctx, projectID, "operator:root"), false, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
			_, err := cmd.Execute(ctx, tx, ns, "operator:root")
			return err
		}, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := hostB.DrainDatabaseObservations(ctx, projectID, m.Version); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Public WebSocket watch: subscribe, cross-host invalidation from Host B, renew, ping/pong, close!
	pubConn := dialWatch("", map[string]any{"path": "/database/published/public/watch/open", "table": "pub_feed"})
	sub := readFrame(pubConn)
	if sub["type"] != "subscribed" || sub["table"] != "pub_feed" || sub["ticket"] == "" || sub["revision"] == "" {
		t.Fatalf("unexpected public subscribed frame: %#v", sub)
	}
	insertViaHostB("pub_feed", map[string]any{"title": "cross-host-pub"}, "pub-1")
	inv := readFrame(pubConn)
	if inv["type"] != "invalidation" || inv["table"] != "pub_feed" || inv["revision"] == sub["revision"] {
		t.Fatalf("expected public invalidation from Host B write, got %#v", inv)
	}
	// Ping & renew control frames.
	_ = pubConn.Write(ctx, websocket.MessageText, []byte(`{"type":"ping"}`))
	if pong := readFrame(pubConn); pong["type"] != "pong" {
		t.Fatalf("expected pong, got %#v", pong)
	}
	_ = pubConn.Write(ctx, websocket.MessageText, []byte(`{"type":"renew"}`))
	if ren := readFrame(pubConn); ren["type"] != "renewed" || ren["ticket"] != sub["ticket"] {
		t.Fatalf("expected renewed frame, got %#v", ren)
	}
	// Unsubscribe cleans up cleanly.
	_ = pubConn.Write(ctx, websocket.MessageText, []byte(`{"type":"unsubscribe"}`))
	if closed := readFrame(pubConn); closed["type"] != "closed" {
		t.Fatalf("expected closed frame, got %#v", closed)
	}
	_ = pubConn.CloseNow()

	// 2. Authenticated WebSocket watch + Account Suspension revocation!
	aliceAuth := dialWatch("alice-ws-token", map[string]any{"path": "/database/published/user/watch/open", "table": "auth_feed"})
	defer aliceAuth.CloseNow()
	bobAuth := dialWatch("bob-ws-token", map[string]any{"path": "/database/published/user/watch/open", "table": "auth_feed"})
	defer bobAuth.CloseNow()
	aliceSub := readFrame(aliceAuth)
	bobSub := readFrame(bobAuth)
	if aliceSub["type"] != "subscribed" || bobSub["type"] != "subscribed" {
		t.Fatalf("auth subscribe failed: %#v %#v", aliceSub, bobSub)
	}
	// Suspend Alice's account -> Alice's socket MUST close on next tick/event while Bob continues receiving!
	seedUser("alice", "alice-ws-token", true)
	insertViaHostB("auth_feed", map[string]any{"title": "after-alice-suspend"}, "auth-1")
	bobInv := readFrame(bobAuth)
	if bobInv["type"] != "invalidation" || bobInv["revision"] == bobSub["revision"] {
		t.Fatalf("bob did not receive authenticated invalidation: %#v", bobInv)
	}
	readCtx, done := context.WithTimeout(ctx, 3*time.Second)
	_, _, aliceErr := aliceAuth.Read(readCtx)
	done()
	if aliceErr == nil {
		t.Fatal("suspended alice WebSocket remained open and received data")
	}

	// 3. Owner watch + reconnect/resume + resnapshot on expired ticket!
	seedUser("alice", "alice-ws-token", false)
	aliceOwner := dialWatch("alice-ws-token", map[string]any{"path": "/database/published/user/watch/open", "table": "owner_feed"})
	ownerSub := readFrame(aliceOwner)
	ownerTicket := ownerSub["ticket"].(string)
	ownerRev := ownerSub["revision"].(string)
	_ = aliceOwner.CloseNow() // simulate network drop without unsubscribe

	// Commit an owner row for Alice while disconnected, then reconnect with (ticket, after).
	insertViaHostB("owner_feed", map[string]any{"owner": projectID + ":alice", "title": "missed-while-offline"}, "own-1")
	resumed := dialWatch("alice-ws-token", map[string]any{
		"path": "/database/published/user/watch/open", "table": "owner_feed",
		"ticket": ownerTicket, "after": ownerRev,
	})
	defer resumed.CloseNow()
	resSub := readFrame(resumed)
	if resSub["type"] != "subscribed" || resSub["resnapshot"] == true {
		t.Fatalf("expected clean resume without resnapshot: %#v", resSub)
	}
	missedInv := readFrame(resumed)
	if missedInv["type"] != "invalidation" || missedInv["revision"] == ownerRev {
		t.Fatalf("expected missed invalidation immediately after reconnect: %#v", missedInv)
	}

	// Reconnect with an unknown/expired ticket MUST open fresh watch with resnapshot=true!
	fresh := dialWatch("alice-ws-token", map[string]any{
		"path": "/database/published/user/watch/open", "table": "owner_feed",
		"ticket": strings.Repeat("f", 32), "after": ownerRev,
	})
	defer fresh.CloseNow()
	resnap := readFrame(fresh)
	if resnap["type"] != "subscribed" || resnap["resnapshot"] != true {
		t.Fatalf("expected resnapshot=true for expired/missing ticket, got %#v", resnap)
	}
}
