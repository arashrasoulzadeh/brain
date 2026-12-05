package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const MaxHostCalls = 16
const MaxHostCallBytes = 256 << 10

var ErrHostCallDenied = errors.New("host call denied or unavailable")

// HostCallFunc is bound by trusted host or transport code, never serialized
// into an assignment or supplied by the user. It exposes no credentials.
type HostCallFunc func(context.Context, string, json.RawMessage) (json.RawMessage, error)

type hostHandlerKey struct{}
type hostCallerKey struct{}
type parentKey struct{}

func WithHostHandler(ctx context.Context, handler HostCallFunc) context.Context {
	return context.WithValue(ctx, hostHandlerKey{}, handler)
}

func HostHandler(ctx context.Context) HostCallFunc {
	handler, _ := ctx.Value(hostHandlerKey{}).(HostCallFunc)
	return handler
}

func WithHostCaller(ctx context.Context, caller HostCallFunc) context.Context {
	return context.WithValue(ctx, hostCallerKey{}, caller)
}

func CallHost(ctx context.Context, operation string, input json.RawMessage) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	caller, _ := ctx.Value(hostCallerKey{}).(HostCallFunc)
	if caller == nil || !ValidHostCall(operation, input) {
		return nil, ErrHostCallDenied
	}
	output, err := caller(ctx, operation, input)
	// Match the remote lease boundary: a late response must not be
	// returned after cancellation, even if the callback ignored it.
	if cancellation := ctx.Err(); cancellation != nil {
		return nil, cancellation
	}
	if err != nil {
		return nil, err
	}
	if !ValidHostCallPayload(output) {
		return nil, ErrHostCallDenied
	}
	return output, nil
}

func ValidHostCall(operation string, input json.RawMessage) bool {
	return present(operation) && len(operation) <= 128 && ValidHostCallPayload(input)
}

// ValidHostCallPayload applies the same bounded JSON contract to host-call
// inputs and successful responses, independent of the transport in use.
func ValidHostCallPayload(payload json.RawMessage) bool {
	return len(payload) <= MaxHostCallBytes && utf8.Valid(payload) && json.Valid(payload)
}

// ParentScope carries only host-selected ancestry. Child permissions remain
// independently checked by the target's normal registry authorization.
type ParentScope struct {
	ID, TraceID, ProjectID, OriginalCaller, Caller string
}

func ScopeOf(req Request) ParentScope {
	return ParentScope{ID: req.ID, TraceID: req.TraceID, ProjectID: req.ProjectID, OriginalCaller: req.Auth.OriginalCaller, Caller: req.Auth.Caller}
}

func WithParent(ctx context.Context, req Request) context.Context {
	return context.WithValue(ctx, parentKey{}, ScopeOf(req))
}

func ParentFromContext(ctx context.Context) (ParentScope, bool) {
	scope, ok := ctx.Value(parentKey{}).(ParentScope)
	return scope, ok
}

// FunctionHostCallAllowed is the transport-level shape check, not a grant.
// The trusted handler must still enforce publication and resource policy.
func FunctionHostCallAllowed(req Request, operation string) bool {
	if !present(req.ProjectID) || req.Auth.ProjectID != req.ProjectID ||
		req.Runtime.Kind != UserFunctionRuntimeKind || req.Auth.Capability != req.Artifact.Entrypoint ||
		req.Artifact.ProjectID != req.ProjectID || req.Auth.Resource == "" || req.ParentID != "" ||
		req.Auth.OriginalCaller != req.Auth.Caller {
		return false
	}
	if req.Artifact.Entrypoint == "functions.invoke" {
		return strings.HasPrefix(req.Auth.Caller, "operator:") && len(req.Auth.Caller) > len("operator:")
	}
	triggerPrefix := "trigger:" + req.ProjectID + ":"
	workflowPrefix := "workflow:" + req.ProjectID + ":"
	if req.Artifact.Entrypoint == "functions.trigger" || req.Artifact.Entrypoint == "functions.workflow" {
		validTrigger := req.Artifact.Entrypoint == "functions.trigger" && strings.HasPrefix(req.Auth.Caller, triggerPrefix) && len(req.Auth.Caller) > len(triggerPrefix)
		validWorkflow := req.Artifact.Entrypoint == "functions.workflow" && strings.HasPrefix(req.Auth.Caller, workflowPrefix) && len(req.Auth.Caller) > len(workflowPrefix)
		if !validTrigger && !validWorkflow {
			return false
		}
		switch operation {
		case "database.records.get", "database.records.list", "database.records.insert", "database.records.update", "database.records.delete":
			return true
		default:
			return false
		}
	}
	prefix := "user:" + req.ProjectID + ":"
	user := strings.HasPrefix(req.Auth.Caller, prefix) && len(req.Auth.Caller) > len(prefix)
	if req.Artifact.Entrypoint != "functions.call" || (req.Auth.Caller != "public" && !user) {
		return false
	}
	switch operation {
	case "database.records.get", "database.records.list":
		return true
	case "database.records.insert", "database.records.update", "database.records.delete":
		return user
	default:
		return false
	}
}
