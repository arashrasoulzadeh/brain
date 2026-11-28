package neuron

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"brain/internal/execution"
	"brain/internal/plugin"
)

type UserFunctionRuntime struct {
	*TypeScriptRuntime
	warmPool   *functionWarmPool
	warmDrafts bool
}

func NewUserFunctionRuntime(root string, localMacOS bool) (*UserFunctionRuntime, error) {
	runner, err := NewTypeScriptRuntime(root, localMacOS)
	if err != nil {
		return nil, err
	}
	runner.capability.Kind = execution.UserFunctionRuntimeKind
	return &UserFunctionRuntime{TypeScriptRuntime: runner}, nil
}

func (r *UserFunctionRuntime) Run(ctx context.Context, req execution.Request, files []execution.BundleFile) (out execution.Result, runErr error) {
	started := time.Now()
	var profile execution.FunctionProfile
	if err := req.Validate(time.Now()); err != nil {
		return execution.Result{}, err
	}
	operation := req.Artifact.Entrypoint
	if req.Runtime != r.capability || req.Artifact.ProjectID != req.ProjectID || (operation != "functions.call" && operation != "functions.invoke") || req.Auth.Capability != operation || req.Auth.Resource == "" || req.Auth.Caller != req.Auth.OriginalCaller || req.ParentID != "" || req.Limits.CPUTime != TypeScriptCPU || req.Limits.MemoryBytes != TypeScriptMemory || req.Limits.InputBytes > 1<<20 || req.Limits.OutputBytes > 1<<20 || len(files) != 1 || files[0].Path != "source.mjs" || len(files[0].Data) > 256*1024 {
		return execution.Result{}, ErrRuntimeArtifact
	}
	actor := safeActor(req.Auth.Caller)
	if operation == "functions.invoke" {
		if actor.Kind != "operator" || !strings.HasPrefix(req.Auth.Caller, "operator:") {
			return execution.Result{}, ErrRuntimeArtifact
		}
	} else if req.Auth.Caller != "public" && (actor.Kind != "user" || !strings.HasPrefix(req.Auth.Caller, "user:")) {
		return execution.Result{}, ErrRuntimeArtifact
	}
	bundle, err := execution.BuildBundle(files, execution.MaxBundleBytes)
	if err != nil {
		return execution.Result{}, err
	}
	if err := req.Artifact.Verify(bundle); err != nil {
		return execution.Result{}, err
	}
	profile.ArtifactValidationNanos = time.Since(started).Nanoseconds()
	ctx, cancel := context.WithDeadline(ctx, req.Deadline)
	defer cancel()
	prepareStarted := time.Now()
	// Encode only after cleanup has completed; the user result is not modified.
	defer func() {
		if runErr == nil && out.Status == execution.Succeeded {
			out.Output = execution.AddFunctionProfile(out.Output, profile)
		}
	}()
	key := functionWarmKey(req)
	var sandbox *functionSandbox
	eligible := r.warmPool != nil && (operation == "functions.call" || (operation == "functions.invoke" && r.warmDrafts))
	if eligible {
		poolStarted := time.Now()
		sandbox = r.warmPool.takeOrWait(ctx, key)
		profile.WarmPoolWaitNanos = time.Since(poolStarted).Nanoseconds()
	}
	if err := ctx.Err(); err != nil {
		if sandbox != nil {
			sandbox.close()
		}
		return execution.Result{}, err
	}
	profile.Warm = sandbox != nil
	if eligible {
		defer func() {
			if runErr != nil || out.Status != execution.Succeeded || ctx.Err() != nil {
				return
			}
			// Only source and artifact identity are captured; never invocation
			// payload, caller credentials, host call handlers or request context.
			source := append([]byte(nil), files[0].Data...)
			seed := execution.Request{Artifact: req.Artifact, ProjectID: req.ProjectID}
			r.warmPool.refill(key, func(ctx context.Context) (*functionSandbox, error) {
				s, err := r.prepareFunctionSandbox(seed, source)
				if err != nil {
					return nil, err
				}
				if err = s.worker.StartContext(ctx); err != nil {
					s.close()
					return nil, err
				}
				return s, nil
			})
		}()
	}
	if sandbox == nil {
		sandbox, err = r.prepareFunctionSandbox(req, files[0].Data)
		if err != nil {
			return execution.Result{}, err
		}
	}
	worker := sandbox.worker
	defer func() {
		cleanupStarted := time.Now()
		_ = os.RemoveAll(sandbox.dir)
		profile.FilesystemCleanupNanos = time.Since(cleanupStarted).Nanoseconds()
	}()
	profile.SandboxPreparationNanos = time.Since(prepareStarted).Nanoseconds()
	if !profile.Warm {
		startupStarted := time.Now()
		if err := worker.StartContext(ctx); err != nil {
			return execution.Result{}, err
		}
		profile.SandboxStartupNanos = time.Since(startupStarted).Nanoseconds()
		profile.ProcessSpawnNanos, profile.RuntimeReadinessNanos = worker.StartupTiming()
		profile.LauncherNanos = worker.LauncherTiming()
	}
	defer func() {
		stopStarted := time.Now()
		_ = worker.Stop()
		profile.SandboxStopNanos = time.Since(stopStarted).Nanoseconds()
		if runErr == nil {
			out.Usage = worker.ProcessUsage()
		}
	}()
	invocation := plugin.WorkerRequest{Protocol: 1, ProjectID: req.ProjectID, Project: &plugin.ProjectSnapshot{ID: req.ProjectID, Active: true}, PluginID: "functions", Version: req.Artifact.Version, Operation: operation, Payload: req.Input, HostContext: &plugin.InvocationContext{InvocationID: req.ID, ProjectVerified: true, Auth: plugin.InvocationAuth{Actor: actor, Caller: actor, Permissions: []plugin.InvocationPermission{{Capability: operation, Operation: operation, Resource: req.Auth.Resource}}}}}
	var result plugin.WorkerResponse
	invokeStarted := time.Now()
	if operation == "functions.invoke" {
		result = worker.HandleContextWithHostCalls(ctx, invocation, execution.CallHost)
	} else {
		result = worker.HandleContext(ctx, invocation)
	}
	profile.SandboxInvocationNanos = time.Since(invokeStarted).Nanoseconds()
	if err := ctx.Err(); err != nil {
		return execution.Result{}, err
	}
	if !result.Success || result.ErrorCode != "" || result.Protocol != 1 || len(result.Observations) != 0 || !json.Valid(result.Payload) {
		return execution.Result{Status: execution.Failed, Error: &execution.Failure{Code: "function_error"}}, nil
	}
	return execution.Result{Status: execution.Succeeded, Output: result.Payload}, nil
}

func (r *UserFunctionRuntime) Probe(ctx context.Context) error {
	files := []execution.BundleFile{{Path: "source.mjs", Data: []byte("export default (input, context) => ({accepted: context.project.id === 'probe' && context.auth.can('functions.call', 'probe') && typeof process === 'undefined'})")}}
	bundle, err := execution.BuildBundle(files, 4096)
	if err != nil {
		return err
	}
	req := execution.Request{ID: "function-probe", TraceID: "function-probe", ProjectID: "probe", Artifact: execution.Artifact{ProjectID: "probe", ID: "function-probe", Version: "1", Digest: execution.ArtifactDigest(bundle), Entrypoint: "functions.call"}, Runtime: r.capability, Input: json.RawMessage("null"), Deadline: time.Now().Add(15 * time.Second), Limits: execution.Limits{CPUTime: TypeScriptCPU, MemoryBytes: TypeScriptMemory, InputBytes: 4096, OutputBytes: 4096}, Auth: execution.Authorization{ProjectID: "probe", OriginalCaller: "public", Caller: "public", Capability: "functions.call", Resource: "probe"}}
	result, err := r.Run(ctx, req, files)
	if err != nil {
		return err
	}
	var envelope struct {
		Result struct {
			Accepted bool `json:"accepted"`
		} `json:"result"`
	}
	if result.Status != execution.Succeeded || json.Unmarshal(result.Output, &envelope) != nil || !envelope.Result.Accepted {
		return errors.New("isolated function runtime probe failed")
	}
	return nil
}
