package plugin_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"brain/internal/admin"
	"brain/internal/app"
	"brain/internal/cortex"
	"brain/internal/execution"
	"brain/internal/neuron"
	"brain/internal/operator"
	"brain/internal/plugin"
	"brain/internal/project"
	"brain/internal/synapse"
)

type publishedDatabaseCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newPublishedDatabaseCA(t *testing.T) publishedDatabaseCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return publishedDatabaseCA{parsed, key, pool}
}
func publishedDatabaseLeaf(t *testing.T, a publishedDatabaseCA, server bool, identities ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	if server {
		cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		cert.DNSNames = []string{"brain.test"}
	}
	for _, identity := range identities {
		u, err := url.Parse(identity)
		if err != nil {
			t.Fatal(err)
		}
		cert.URIs = append(cert.URIs, u)
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: parsed}
}

// The same HTTP handler, scheduler, gRPC leases, OS-isolated function and
// database plugin runtimes, and PostgreSQL store as the deployed host.
// Access rules and user session state are seeded by the surrounding fixture.
func testPublishedDatabaseRuntime(t *testing.T, ctx context.Context, registry *plugin.Registry, storage *plugin.SQLiteStorage, projectID string, manifest plugin.Manifest, ownerReadRevision string) {
	t.Helper()
	projects := project.NewStore(project.Project{ID: projectID, Active: true})
	registry.BindProjectResolver(func(id string) (plugin.ProjectSnapshot, error) {
		model, err := projects.Resolve(id)
		return plugin.ProjectSnapshot{ID: model.ID, Active: model.Active}, err
	})
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	functionRuntime, err := neuron.NewUserFunctionRuntime(root, runtime.GOOS == "darwin")
	if err != nil {
		t.Fatal(err)
	}
	pluginRuntime, err := neuron.NewPluginTypeScriptRuntime(root, runtime.GOOS == "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if err := functionRuntime.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pluginRuntime.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	catalog, err := execution.NewCatalog(16, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := cortex.New(catalog, cortex.Config{MaxNeurons: 1, MaxProjectRunning: 3, MaxQueued: 4, MaxProjectQueued: 2, HeartbeatTTL: 8 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{manifest.ID, "auth"} {
		dir := filepath.Join(root, "plugins", id)
		m, err := plugin.LoadManifest(filepath.Join(dir, "plugin.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		artifact, err := plugin.RegisterScheduledArtifact(catalog, pluginRuntime.Capability(), m, dir)
		if err != nil {
			t.Fatal(err)
		}
		worker, err := artifact.Worker(projectID, scheduler)
		if err != nil {
			t.Fatal(err)
		}
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		defer worker.Stop()
		if err := registry.BindWorker(projectID, m.ID, m.Version, worker); err != nil {
			t.Fatal(err)
		}
	}
	a := newPublishedDatabaseCA(t)
	serverTLS, err := synapse.ServerTLS(publishedDatabaseLeaf(t, a, true), a.pool)
	if err != nil {
		t.Fatal(err)
	}
	clientTLS, err := synapse.ClientTLS(publishedDatabaseLeaf(t, a, false, "spiffe://brain/neurons/database-fixture"), a.pool, "brain.test")
	if err != nil {
		t.Fatal(err)
	}
	server, err := synapse.NewGRPCServer(serverTLS, scheduler, catalog, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	go server.Serve(listener)
	neuronCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- synapse.RunNeuron(neuronCtx, listener.Addr().String(), clientTLS, neuron.Config{ID: "database-fixture", Slots: 3, MaxArtifactBytes: 8 << 20, Adapters: []neuron.Adapter{
			{Capability: functionRuntime.Capability(), Runtime: functionRuntime},
			{Capability: pluginRuntime.Capability(), Runtime: pluginRuntime},
		}})
	}()
	defer func() {
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("integration Neuron did not stop")
		}
	}()
	for len(scheduler.Snapshot().Neurons) != 1 {
		select {
		case err := <-done:
			done <- err
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	}()
	service := admin.NewLifecycleServiceWithProjects(nil, registry, projects)
	if err := service.BindFunctionExecution(catalog, scheduler, functionRuntime.Capability()); err != nil {
		t.Fatal(err)
	}
	actor := operator.Actor{Kind: operator.ActorOperator, ID: "root"}
	const source = `export const config = { method: "GET" };
export default async function handler(input, context) {
  const result = await context.plugins.call("database.records.list", {table:"public_items",limit:100});
  return result.rows;
}`
	grants := []string{"database.published.read:public_items", "database.published.read:items", "database.published.insert:items"}
	if _, err := service.CreateFunctionDraftWithSettings(actor, projectID, "sample", source, 1, false, grants, "GET"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishFunction(actor, projectID, "sample", "GET"); err != nil {
		t.Fatal(err)
	}
	serverApp := app.NewServerWithOperatorAdmin(service, &operator.Store{}, func(value string) string { return value })
	httpServer := httptest.NewServer(serverApp.Handler())
	defer httpServer.Close()
	requestAt := func(method, path, token string, input any, want int) map[string]json.RawMessage {
		t.Helper()
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		req, err := http.NewRequestWithContext(ctx, method, httpServer.URL+"/"+projectID+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpServer.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("published HTTP %s %s status=%d want=%d", method, path, resp.StatusCode, want)
		}
		if strings.Contains(path, "/watch/") && token != "" && resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("watch response must not be cached")
		}
		if want != http.StatusOK {
			return nil
		}
		var result map[string]json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	request := func(method, token string, input any, want int) map[string]json.RawMessage {
		t.Helper()
		return requestAt(method, "/functions/sample", token, input, want)
	}
	watchRequest := func(operation, token string, input map[string]string, want int) map[string]json.RawMessage {
		t.Helper()
		return requestAt(http.MethodPost, "/database/published/user/watch/"+operation, token, input, want)
	}
	opaque := func(result map[string]json.RawMessage, field string) string {
		t.Helper()
		var value string
		if err := json.Unmarshal(result[field], &value); err != nil || len(value) != 32 {
			t.Fatalf("missing opaque watch %s", field)
		}
		return value
	}
	drain := func(want int) {
		t.Helper()
		if count, err := registry.DrainDatabaseObservations(ctx, projectID, manifest.Version); err != nil || count != want {
			t.Fatalf("native function watch handoff: count=%d want=%d err=%v", count, want, err)
		}
	}
	assertRows := func(raw json.RawMessage, want int) {
		t.Helper()
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != want {
			t.Fatalf("expected %d visible rows, got %d: %v", want, len(rows), err)
		}
		for _, row := range rows {
			if _, leaked := row["owner"]; leaked {
				t.Fatal("hidden owner leaked")
			}
		}
	}
	assertRows(request("GET", "", nil, 200)["result"], 1)
	request("GET", "forged", nil, 404)
	const unsafeGET = `export const config = { method: "GET" };
export default async function handler(input, context) {
  try {
    await context.plugins.call("database.records.insert", {table:"items",fields:{name:"forbidden"},idempotency_key:"get"});
  } catch {}
  return {ok:true};
}`
	if _, err := service.UpdateFunctionDraft(actor, projectID, "sample", unsafeGET, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishFunction(actor, projectID, "sample", "GET"); err != nil {
		t.Fatal(err)
	}
	request("GET", "valid-session", nil, 500)
	const writable = `export const config = { method: "POST" };
export default async function handler(input, context) {
  const result = await context.plugins.call(input.operation, input.payload);
  if (input.fail) throw new Error("fixture");
  return result.rows ?? result;
}`
	if _, err := service.UpdateFunctionDraft(actor, projectID, "sample", writable, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishFunction(actor, projectID, "sample", "POST"); err != nil {
		t.Fatal(err)
	}
	list := map[string]any{"operation": "database.records.list", "payload": map[string]any{"table": "items"}}
	insert := map[string]any{"operation": "database.records.insert", "payload": map[string]any{"table": "items", "fields": map[string]string{"name": "native"}, "idempotency_key": "native-one"}}
	request("POST", "", list, 500)
	assertRows(request("POST", "valid-session", list, 200)["result"], 0)
	watchRequest("open", "", map[string]string{"table": "items"}, 403)
	watchRequest("open", "forged", map[string]string{"table": "items"}, 403)
	opened := watchRequest("open", "valid-session", map[string]string{"table": "items"}, 200)
	ticket, initial := opaque(opened, "ticket"), opaque(opened, "revision")
	poll := func(after string, changed bool) string {
		t.Helper()
		result := watchRequest("poll", "valid-session", map[string]string{"table": "items", "ticket": ticket, "after": after}, 200)
		revision := opaque(result, "revision")
		var actual *bool
		if json.Unmarshal(result["changed"], &actual) != nil || actual == nil || *actual != changed || (after != revision) != changed {
			t.Fatal("incorrect native watch revision")
		}
		return revision
	}
	poll(initial, false)
	insert["fail"] = true
	request("POST", "valid-session", insert, 500)
	delete(insert, "fail")
	assertRows(request("POST", "valid-session", list, 200)["result"], 0)
	drain(0)
	poll(initial, false)
	first := request("POST", "valid-session", insert, 200)
	if len(first["database_transaction"]) == 0 {
		t.Fatal("missing durable write receipt")
	}
	drain(1)
	revision := poll(initial, true)
	if poll(initial, true) != revision {
		t.Fatal("native HTTP retry consumed an invalidation")
	}
	assertRows(request("POST", "valid-session", list, 200)["result"], 1)
	request("POST", "valid-session", insert, 200)
	drain(0)
	poll(revision, false)
	assertRows(request("POST", "valid-session", list, 200)["result"], 1)
	if err := service.UpdateFunctionPermissions(actor, projectID, "sample", nil, true); err != nil {
		t.Fatal(err)
	}
	request("POST", "valid-session", list, 500)
	pollPayload := map[string]string{"table": "items", "ticket": ticket, "after": revision}
	digest := sha256.Sum256([]byte("valid-session"))
	if err := storage.PutState(projectID, "auth.sessions", hex.EncodeToString(digest[:]), map[string]any{"projectId": projectID, "username": "alice", "expiresAt": int64(1)}); err != nil {
		t.Fatal(err)
	}
	watchRequest("poll", "valid-session", pollPayload, 403)
	seedVerifiedSession(t, storage, projectID)
	closed := watchRequest("close", "valid-session", map[string]string{"table": "items", "ticket": ticket}, 200)
	if string(closed["closed"]) != "true" {
		t.Fatal("watch close did not acknowledge")
	}
	watchRequest("poll", "valid-session", pollPayload, 403)
	newWatch := watchRequest("open", "valid-session", map[string]string{"table": "items"}, 200)
	revokeAccessRule(t, registry, projectID, "owner-read", ownerReadRevision)
	watchRequest("poll", "valid-session", map[string]string{"table": "items", "ticket": opaque(newWatch, "ticket"), "after": opaque(newWatch, "revision")}, 403)
}
