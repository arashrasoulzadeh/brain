package plugin_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/cortex"
	"brain/internal/execution"
	"brain/internal/plugin"
)

func TestScheduledUserSessionCancellationPreventsDispatch(t *testing.T) {
	auth, err := plugin.LoadManifest("../../plugins/auth/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	read := plugin.Route{Operation: "records.read", Function: "read", Capability: "records.read", ResourceField: "record", Method: "POST", Path: "/read", Auth: "user"}
	records := plugin.Manifest{ID: "records", Version: "1", HostAPI: 1, Mount: "/records", Capabilities: []string{read.Capability}, Routes: []plugin.Route{read}}
	r, storage := accessRegistry(t, auth, records)
	r.BindProjectResolver(func(id string) (plugin.ProjectSnapshot, error) {
		if id != "alpha" {
			return plugin.ProjectSnapshot{}, plugin.ErrProjectInvalid
		}
		return plugin.ProjectSnapshot{ID: id, Active: true}, nil
	})
	seedVerifiedSession(t, storage, "alpha")
	catalog, err := execution.NewCatalog(8, execution.MaxBundleBytes)
	if err != nil {
		t.Fatal(err)
	}
	rt := execution.Runtime{Kind: plugin.ScheduledTypeScriptKind, Profile: "test"}
	artifact, err := plugin.RegisterScheduledArtifact(catalog, rt, auth, "../../plugins/auth")
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := cortex.New(catalog, cortex.Config{MaxNeurons: 4, MaxProjectRunning: 2, HeartbeatTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	authWorker, err := artifact.Worker("alpha", scheduler)
	if err != nil {
		t.Fatal(err)
	}
	if err := authWorker.Start(); err != nil {
		t.Fatal(err)
	}
	defer authWorker.Stop()
	target := &countingWorker{}
	installAccessTestPlugin(t, r, "alpha", accessManifest(t), &contractWorker{ready: true})
	installAccessTestPlugin(t, r, "alpha", auth, authWorker)
	installAccessTestPlugin(t, r, "alpha", records, target)
	identity, _ := auth.Route("auth.identity")
	createAccessRule(t, r, "alpha", "auth-host", "host", auth, identity, "", true)
	createAccessRule(t, r, "alpha", "alice-read", "user:alpha:alice", records, read, "one", true)
	match, ok := r.MatchHTTPRoute("alpha", "POST", "/records/read")
	if !ok {
		t.Fatal("missing user route")
	}

	var calls atomic.Int32
	var block atomic.Bool
	started := make(chan execution.Request, 1)
	session, err := scheduler.Register(cortex.Registration{ID: "neuron-1", Slots: 1, Runtimes: []execution.Runtime{rt}, Executor: scheduledExecutor(func(ctx context.Context, req execution.Request) (execution.Result, error) {
		calls.Add(1)
		if block.Load() {
			started <- req
			<-ctx.Done()
			return execution.Result{}, ctx.Err()
		}
		decoded, err := plugin.DecodeScheduledRequest(req, auth)
		if err != nil {
			return execution.Result{}, err
		}
		result, err := plugin.EncodeScheduledResult(decoded, plugin.WorkerResponse{Protocol: 1, Success: true, Payload: []byte(`{"userId":"alpha:alice"}`)})
		result.ID, result.WorkerID = req.ID, "neuron-1"
		return result, err
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Disconnect()
	invoke := func(ctx context.Context) (plugin.WorkerResponse, error) {
		return r.InvokeHTTPRouteContext(ctx, "alpha", match, []byte(`{"record":"one"}`), "valid-session")
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := invoke(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled session request: %v", err)
	}
	if calls.Load() != 0 || target.calls != 0 {
		t.Fatal("cancelled request dispatched identity or target work")
	}

	block.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	finished := make(chan error, 1)
	go func() {
		_, err := invoke(ctx)
		finished <- err
	}()
	select {
	case req := <-started:
		if !req.Deadline.Equal(deadline) {
			t.Fatalf("auth invocation lost caller deadline: %v != %v", req.Deadline, deadline)
		}
	case err := <-finished:
		t.Fatalf("identity rejected before Cortex: %v", err)
	case <-ctx.Done():
		t.Fatal("identity did not reach Cortex")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("identity cancellation lost: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled identity invocation did not terminate")
	}
	if target.calls != 0 {
		t.Fatal("target dispatched after session cancellation")
	}
	block.Store(false)
	response, err := invoke(context.Background())
	if err != nil || !response.Success || calls.Load() != 2 || target.calls != 1 {
		t.Fatalf("identity slot was not released: %v %v", response, err)
	}
}
