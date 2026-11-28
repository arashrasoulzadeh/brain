package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"brain/internal/database"
	"brain/internal/execution"
	"brain/internal/plugin"
)

// All fields are chosen by the trusted publication entrypoint. The raw
// session never enters a Neuron request, function context or log.
type publishedDatabaseInvocation struct {
	projectID, name, principal, sessionToken string
	publication                              FunctionPublication
	mu                                       sync.Mutex
	staged                                   *functionPluginRequest
	reads                                    []functionPluginRequest
	steps                                    []FunctionLogStep
	calls                                    int
	rejected, closed                         bool
}

func (p *publishedDatabaseInvocation) allowLocked(capability, table string) bool {
	draft, publication, err := loadPublicFunctionPublicationLocked(p.projectID, p.name)
	permission := capability + ":" + table
	return err == nil && publication == p.publication &&
		slices.Contains(strings.Split(publication.DatabaseGrants, "\n"), permission) &&
		slices.Contains(draft.Permissions, permission)
}

func (p *publishedDatabaseInvocation) invokeLocked(ctx context.Context, registry *plugin.Registry, operation string, payload json.RawMessage) (json.RawMessage, error) {
	if registry == nil || ctx.Err() != nil {
		return nil, execution.ErrHostCallDenied
	}
	// Retain the publication lock through worker admission and PostgreSQL
	// commit; the registry separately rechecks the caller, route and grants.
	response, err := registry.InvokePublishedFunctionDatabase(ctx, p.projectID, p.name, p.principal, p.sessionToken, operation, payload, p.allowLocked)
	if err != nil {
		return nil, err
	}
	if len(response.Payload) > execution.MaxHostCallBytes {
		return nil, execution.ErrHostCallDenied
	}
	return json.RawMessage(response.Payload), nil
}

func (p *publishedDatabaseInvocation) call(ctx context.Context, registry *plugin.Registry, operation string, payload json.RawMessage) (result json.RawMessage, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.rejected || p.calls >= execution.MaxHostCalls || registry == nil || ctx.Err() != nil || !execution.ValidHostCall(operation, payload) {
		return nil, execution.ErrHostCallDenied
	}
	p.calls++
	started := time.Now()
	defer func() {
		elapsed := time.Since(started)
		step := FunctionLogStep{Name: "published database bridge", Parent: "sandbox execution", Status: "success", Reason: "authorized database operation accepted", DurationMs: elapsed.Milliseconds(), DurationNanos: elapsed.Nanoseconds()}
		if err != nil {
			step.Status, step.Reason, step.Error = "failed", publishedDatabaseDenialReason(err), execution.ErrHostCallDenied.Error()
			// Only the operator log receives a fixed diagnostic category.
			// The function and public response retain the generic denial.
			err = execution.ErrHostCallDenied
		}
		p.steps = append(p.steps, step)
	}()
	functionDrafts.RLock()
	defer functionDrafts.RUnlock()
	switch operation {
	case "database.records.get", "database.records.list":
		result, err = p.invokeLocked(ctx, registry, operation, payload)
		if err == nil {
			p.reads = append(p.reads, functionPluginRequest{Operation: operation, Payload: append(json.RawMessage(nil), payload...)})
		}
		return result, err
	case "database.records.insert", "database.records.update", "database.records.delete":
	default:
		return nil, execution.ErrHostCallDenied
	}
	if p.staged != nil || p.principal == "public" || p.publication.Method == "GET" {
		p.rejected = true
		return nil, plugin.ErrActorDenied
	}
	kind := strings.TrimPrefix(operation, "database.")
	command, err := database.DecodeCommand(kind, payload)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(payload, &fields) != nil || fields["projectId"] != nil || fields["project_id"] != nil {
		p.rejected = true
		return nil, plugin.ErrInvalidWorkerRequest
	}
	allowed := p.allowLocked("database.published."+strings.TrimPrefix(kind, "records."), command.Table)
	if !allowed {
		p.rejected = true
		return nil, plugin.ErrGrantDenied
	}
	// Separate function retries from direct API keys and other functions,
	// retaining the existing actor/project-scoped database replay journal.
	sum := sha256.Sum256([]byte("published\x00" + p.name + "\x00" + command.IdempotencyKey))
	fields["idempotency_key"], _ = json.Marshal("function-" + hex.EncodeToString(sum[:]))
	bound, err := json.Marshal(fields)
	if err != nil {
		p.rejected = true
		return nil, execution.ErrHostCallDenied
	}
	if err := registry.CheckPublishedFunctionDatabase(ctx, p.projectID, p.name, p.principal, p.sessionToken, operation, bound, p.allowLocked); err != nil {
		p.rejected = true
		return nil, err
	}
	p.staged = &functionPluginRequest{Operation: operation, Payload: bound}
	return json.RawMessage(`{"staged":true}`), nil
}

func (p *publishedDatabaseInvocation) finish(ctx context.Context, registry *plugin.Registry) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.rejected {
		return nil, execution.ErrHostCallDenied
	}
	if len(p.reads) == 0 && p.staged == nil {
		return nil, nil
	}
	if registry == nil || ctx.Err() != nil {
		return nil, execution.ErrHostCallDenied
	}
	functionDrafts.RLock()
	defer functionDrafts.RUnlock()
	for _, read := range p.reads {
		if err := registry.CheckPublishedFunctionDatabase(ctx, p.projectID, p.name, p.principal, p.sessionToken, read.Operation, read.Payload, p.allowLocked); err != nil {
			return nil, err
		}
	}
	if p.staged == nil {
		return nil, nil
	}
	return p.invokeLocked(ctx, registry, p.staged.Operation, p.staged.Payload)
}

func (p *publishedDatabaseInvocation) diagnosticSteps() []FunctionLogStep {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.steps)
}

// Fixed descriptions never include payloads, actor identifiers, SQL, tokens
// or arbitrary worker/driver error text.
func publishedDatabaseDenialReason(err error) string {
	switch {
	case errors.Is(err, plugin.ErrGrantDenied):
		return "database permission denied; check the pinned capability:table grant and current installation resource grant"
	case errors.Is(err, plugin.ErrActorDenied):
		return "database caller denied; check the published feature gate, caller access policy, method and session"
	case errors.Is(err, plugin.ErrInvalidWorkerRequest):
		return "database arguments rejected; check the operation, projection and table scope"
	case errors.Is(err, plugin.ErrStoredResourceMissing):
		return "relational resource unavailable; check the PostgreSQL connection and reviewed table exposure"
	case errors.Is(err, plugin.ErrModelConflict):
		return "database version, ownership or retry conflict"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "database call cancelled or timed out"
	default:
		return "published database operation denied or unavailable"
	}
}
