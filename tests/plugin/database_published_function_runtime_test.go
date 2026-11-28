package plugin_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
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
func testPublishedDatabaseRuntime(t *testing.T, ctx context.Context, registry *plugin.Registry, projectID string, manifest plugin.Manifest) {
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
	mux := http.NewServeMux()
	mux.Handle("/{project_id}/functions/{function_name}", app.PublicFunctionHandler(service))
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()
	request := func(method, token string, input any, want int) map[string]json.RawMessage {
		t.Helper()
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		req, err := http.NewRequestWithContext(ctx, method, httpServer.URL+"/"+projectID+"/functions/sample", bytes.NewReader(body))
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
			t.Fatalf("published HTTP %s status=%d want=%d", method, resp.StatusCode, want)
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
	insert["fail"] = true
	request("POST", "valid-session", insert, 500)
	delete(insert, "fail")
	assertRows(request("POST", "valid-session", list, 200)["result"], 0)
	first := request("POST", "valid-session", insert, 200)
	if len(first["database_transaction"]) == 0 {
		t.Fatal("missing durable write receipt")
	}
	request("POST", "valid-session", insert, 200)
	assertRows(request("POST", "valid-session", list, 200)["result"], 1)
	if err := service.UpdateFunctionPermissions(actor, projectID, "sample", nil, true); err != nil {
		t.Fatal(err)
	}
	request("POST", "valid-session", list, 500)
}
