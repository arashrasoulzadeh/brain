package admin

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"

	"brain/internal/database"
	"brain/internal/execution"
	"brain/internal/plugin"
)

// One staged database transaction per scheduled function invocation. A
// rejected or duplicate intent poisons the batch, even if the VM catches the
// host-call error. No PostgreSQL write happens until the host validates output.
type functionDatabaseIntent struct {
	mu       sync.Mutex
	payload  json.RawMessage
	rejected bool
	closed   bool
}

func (i *functionDatabaseIntent) stage(name string, payload json.RawMessage, authorize func() error) (json.RawMessage, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed || i.rejected || i.payload != nil || authorize == nil {
		i.rejected = true
		return nil, execution.ErrHostCallDenied
	}
	if _, err := database.BindFunctionTransaction(name, payload); err != nil || authorize() != nil {
		i.rejected = true
		return nil, execution.ErrHostCallDenied
	}
	i.payload = append(json.RawMessage(nil), payload...)
	return json.RawMessage(`{"staged":true}`), nil
}

func (i *functionDatabaseIntent) finish() (json.RawMessage, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.closed = true
	if i.rejected {
		return nil, execution.ErrHostCallDenied
	}
	return append(json.RawMessage(nil), i.payload...), nil
}

func (s *LifecycleService) commitFunctionDatabaseIntent(ctx context.Context, projectID, name, source, principal string, payload json.RawMessage) (json.RawMessage, error) {
	if s.registry == nil || ctx.Err() != nil || !strings.HasPrefix(principal, "operator:") {
		return nil, plugin.ErrActorDenied
	}
	// Draft writers use this same lock before replacing durable state. Hold
	// it through the registry and PostgreSQL commit, so local permission
	// changes cannot pass between admission and the final transaction guard.
	functionDrafts.RLock()
	defer functionDrafts.RUnlock()
	data, err := os.ReadFile(functionDraftsPath)
	if err != nil {
		return nil, plugin.ErrGrantDenied
	}
	var drafts []FunctionDraft
	if json.Unmarshal(data, &drafts) != nil {
		return nil, plugin.ErrGrantDenied
	}
	var found *FunctionDraft
	for i := range drafts {
		draft := &drafts[i]
		if draft.ProjectID == projectID && draft.Name == strings.TrimSpace(name) {
			if found != nil {
				return nil, plugin.ErrGrantDenied
			}
			found = draft
		}
	}
	if found == nil || found.Source != source {
		return nil, plugin.ErrGrantDenied
	}
	allow := func(capability string) error {
		if ctx.Err() != nil || !slices.Contains(found.Permissions, capability) {
			return plugin.ErrGrantDenied
		}
		return nil
	}
	result, err := s.registry.InvokeFunctionTransactionContext(ctx, projectID, principal, found.Name, payload, allow)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(result.Payload), nil
}
