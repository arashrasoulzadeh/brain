package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"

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
	rejected, closed                         bool
}

func (p *publishedDatabaseInvocation) allowLocked(capability, table string) bool {
	draft, publication, err := loadPublicFunctionPublicationLocked(p.projectID, p.name)
	permission := capability + ":" + table
	return err == nil && publication == p.publication &&
		slices.Contains(strings.Split(publication.DatabaseGrants, "\n"), permission) &&
		slices.Contains(draft.Permissions, permission)
}

func (p *publishedDatabaseInvocation) invoke(ctx context.Context, registry *plugin.Registry, operation string, payload json.RawMessage) (json.RawMessage, error) {
	if registry == nil || ctx.Err() != nil {
		return nil, execution.ErrHostCallDenied
	}
	// Retain the publication lock through worker admission and PostgreSQL
	// commit; the registry separately rechecks the caller, route and grants.
	functionDrafts.Lock()
	defer functionDrafts.Unlock()
	response, err := registry.InvokePublishedFunctionDatabase(ctx, p.projectID, p.name, p.principal, p.sessionToken, operation, payload, p.allowLocked)
	if err != nil || len(response.Payload) > execution.MaxHostCallBytes {
		return nil, execution.ErrHostCallDenied
	}
	return json.RawMessage(response.Payload), nil
}

func (p *publishedDatabaseInvocation) call(ctx context.Context, registry *plugin.Registry, operation string, payload json.RawMessage) (json.RawMessage, error) {
	switch operation {
	case "database.records.get", "database.records.list":
		return p.invoke(ctx, registry, operation, payload)
	case "database.records.insert", "database.records.update", "database.records.delete":
	default:
		return nil, execution.ErrHostCallDenied
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.rejected || p.staged != nil || p.principal == "public" || ctx.Err() != nil || registry == nil {
		p.rejected = true
		return nil, execution.ErrHostCallDenied
	}
	kind := strings.TrimPrefix(operation, "database.")
	command, err := database.DecodeCommand(kind, payload)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(payload, &fields) != nil || fields["projectId"] != nil || fields["project_id"] != nil {
		p.rejected = true
		return nil, execution.ErrHostCallDenied
	}
	functionDrafts.Lock()
	allowed := p.allowLocked("database.published."+strings.TrimPrefix(kind, "records."), command.Table)
	functionDrafts.Unlock()
	if !allowed {
		p.rejected = true
		return nil, execution.ErrHostCallDenied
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
	if p.staged == nil {
		return nil, nil
	}
	return p.invoke(ctx, registry, p.staged.Operation, p.staged.Payload)
}
