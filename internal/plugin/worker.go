package plugin

import (
	"context"
	"errors"
	"time"

	"brain/internal/database"
)

var ErrInvalidWorkerRequest = errors.New("invalid worker request")
var ErrWorkerNotReady = errors.New("worker not ready")
var ErrInvocationCredentialMismatch = errors.New("invocation credential does not match worker request")

type ProjectSnapshot struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

type WorkerRequest struct {
	Protocol    int                `json:"protocol"`
	ProjectID   string             `json:"projectId"`
	PluginID    string             `json:"pluginId"`
	Version     string             `json:"version"`
	Operation   string             `json:"operation"`
	Payload     []byte             `json:"payload"`
	Project     *ProjectSnapshot   `json:"project,omitempty"`
	HostContext *InvocationContext `json:"-"`

	// Set only by trusted host entry points; never serialized to a worker.
	accessPrincipal         string
	originPrincipal         string
	requireAccessPolicy     bool
	httpRoute               *HTTPRouteMatch
	functionRead            bool
	functionTransaction     *functionTransactionScope
	publishedFunction       string
	durableHostSource       *WorkerRequest
	workerObservationSource *WorkerRequest
	userSessionDigest       string
	nativeSession           *database.ProjectSessionBinding
	callContext             context.Context
	callDepth               int
}

// WithContext binds cancellation and deadlines from a trusted host caller.
// The context is never serialized or used as an authorization principal.
func (r WorkerRequest) WithContext(ctx context.Context) WorkerRequest {
	r.callContext = ctx
	return r
}

func (r WorkerRequest) executionContext() context.Context {
	if r.callContext == nil {
		return context.Background()
	}
	return r.callContext
}

type WorkerResponse struct {
	Protocol     int
	Success      bool
	Payload      []byte
	ErrorCode    string
	Observations []ObservationIntent `json:"observations,omitempty"`
}

type ContractWorker interface {
	Worker
	Handle(WorkerRequest) WorkerResponse
}

func InvokeForProject(worker ContractWorker, request WorkerRequest, protocol int, projectID string) (WorkerResponse, error) {
	if err := ValidateWorkerRequestForProject(request, protocol, projectID); err != nil {
		return WorkerResponse{}, err
	}
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, err
	}
	if worker == nil {
		return WorkerResponse{}, ErrWorkerNotReady
	}
	if !worker.Ready() {
		return WorkerResponse{}, ErrWorkerNotReady
	}
	if request.Project == nil {
		// Low-level host-bound invocations (including the startup probe) have
		// already supplied the trusted project identity as a separate argument.
		request.Project = &ProjectSnapshot{ID: projectID, Active: true}
	}
	// Scheduled installation handles can report placement failure separately
	// from a plugin's own error response. Legacy workers keep their contract.
	if scheduled, ok := worker.(interface {
		HandleExecution(WorkerRequest) (WorkerResponse, error)
	}); ok {
		return scheduled.HandleExecution(request)
	}
	response := worker.Handle(request)
	if err := request.executionContext().Err(); err != nil {
		return WorkerResponse{}, err
	}
	return response, nil
}

// InvokeWithCredential is the production invocation boundary. The host-issued
// credential is consumed before the worker can observe the request.
func InvokeWithCredential(broker *Broker, credential InvocationCredential, worker ContractWorker, request WorkerRequest, protocol int, now time.Time) (WorkerResponse, error) {
	if broker == nil || credential.Call.ProjectID != request.ProjectID || credential.Call.PluginID != request.PluginID || credential.Call.Version != request.Version || credential.Call.Operation != request.Operation {
		return WorkerResponse{}, ErrInvalidWorkerRequest
	}
	if err := ValidateWorkerRequest(request, protocol); err != nil {
		return WorkerResponse{}, err
	}
	if broker.Registry != nil && (broker.Registry.scheduledExecutionRequired() || broker.Registry.accessInstalled(request.ProjectID)) {
		return broker.Registry.InvokeWithCredential(broker, credential, request, now)
	}
	if err := broker.CommitCredential(credential, now); err != nil {
		return WorkerResponse{}, err
	}
	if worker == nil || broker.Registry == nil {
		return WorkerResponse{}, ErrWorkerNotReady
	}
	if broker.Registry.accessInstalled(request.ProjectID) {
		return WorkerResponse{}, ErrActorDenied
	}
	if err := broker.Registry.validateCredentialResource(request, credential.Call); err != nil {
		return WorkerResponse{}, err
	}
	request.accessPrincipal = "user:" + credential.Call.ActorID
	started := time.Now()
	response, err := broker.Registry.invokeUsingWorker(request, false, worker, func() error {
		return broker.Authorize(credential.Call, now.Add(time.Since(started)))
	})
	return broker.Registry.finishWorkerInvocation(request, response, err)
}

func ValidateWorkerRequest(request WorkerRequest, hostProtocol int) error {
	if request.Protocol != hostProtocol || !isValidProjectID(request.ProjectID) || request.PluginID == "" || request.Version == "" || request.Operation == "" || len(request.Payload) > 1<<20 {
		return ErrInvalidWorkerRequest
	}
	return nil
}

func ValidateWorkerRequestForProject(request WorkerRequest, hostProtocol int, projectID string) error {
	if err := ValidateWorkerRequest(request, hostProtocol); err != nil {
		return err
	}
	if !isValidProjectID(projectID) || request.ProjectID != projectID || (request.Project != nil && (request.Project.ID != projectID || !request.Project.Active)) {
		return ErrInvalidWorkerRequest
	}
	return nil
}
