package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"brain/internal/database"
	"brain/internal/project"

	"github.com/lib/pq"
)

// relationalStoragePlanner composes the existing SQLite compatibility adapter
// with host-owned relational primitives. Legacy inventory and observation
// methods are preserved through the embedded planner.
type relationalStoragePlanner struct {
	legacyStoragePlanner
	relational  *database.Store
	registry    *Registry
	policy      *database.ProjectPolicySnapshot
	policyGuard func() error
}

// BindRelationalStorage must follow BindSQLiteStorage during host setup.
// A nil relational store deliberately fails closed, not to an in-memory table.
func (r *Registry) BindRelationalStorage(store *database.Store) error {
	r.storagePlannerMu.Lock()
	defer r.storagePlannerMu.Unlock()
	legacy, ok := r.storagePlanner.(legacyStoragePlanner)
	if !ok {
		return ErrLifecycleStorage
	}
	r.storagePlanner = relationalStoragePlanner{legacyStoragePlanner: legacy, relational: store, registry: r}
	return nil
}

func (p relationalStoragePlanner) Supports(pluginID string) bool {
	return pluginID == "database" || p.legacyStoragePlanner.Supports(pluginID)
}

func (p relationalStoragePlanner) Prepare(request WorkerRequest) (WorkerRequest, func() error, error) {
	if request.PluginID == "database" {
		return request, nil, ErrGrantDenied // Requires response-aware commit.
	}
	return p.legacyStoragePlanner.Prepare(request)
}

func (p relationalStoragePlanner) prepareResponseWithObservations(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	if request.PluginID != "database" {
		return p.legacyStoragePlanner.prepareResponseWithObservations(request)
	}
	if p.relational == nil {
		return request, nil, ErrStoredResourceMissing
	}
	actor := request.accessPrincipal
	if !validAccessPrincipal(actor) || request.originalPrincipal() != actor || request.Project == nil || request.Project.ID != request.ProjectID || !request.Project.Active {
		return request, nil, ErrActorDenied
	}
	kind, _, published := publishedDatabaseKind(request.Operation)
	if !published {
		if !strings.HasPrefix(actor, "operator:") || actor == database.LegacyImportPrincipal {
			return request, nil, ErrActorDenied
		}
		var ok bool
		kind, ok = strings.CutPrefix(request.Operation, "database.")
		if !ok {
			return request, nil, ErrInvalidWorkerRequest
		}
	} else if request.httpRoute == nil || request.functionRead {
		return request, nil, ErrActorDenied
	}
	if published && databaseWatchOperation(request.Operation) {
		if p.policy != nil {
			return request, nil, ErrActorDenied
		}
		return p.prepareDatabaseWatch(request)
	}
	command, err := database.DecodeCommand(kind, request.Payload)
	if err != nil {
		return request, nil, relationalError(err)
	}
	if command.RelatedTo != nil && (p.policy == nil || request.httpRoute == nil || request.functionRead || request.functionTransaction != nil || request.publishedFunction != "") {
		return request, nil, ErrGrantDenied
	}
	if request.functionRead && command.IsWrite() {
		return request, nil, ErrGrantDenied
	}
	p.registry.readinessMu.RLock()
	p.registry.installationMu.RLock()
	err = p.authorizeChildrenLocked(request, command)
	p.registry.installationMu.RUnlock()
	p.registry.readinessMu.RUnlock()
	if err != nil {
		return request, nil, err
	}
	return request, func(response *WorkerResponse, deliveries []observationDelivery) error {
		if response == nil || len(response.Observations) != 0 || len(deliveries) != 0 {
			return ErrInvalidWorkerRequest
		}
		var approval struct {
			Approved  bool   `json:"approved"`
			Operation string `json:"operation"`
			Table     string `json:"table"`
		}
		if json.Unmarshal(response.Payload, &approval) != nil || !approval.Approved || approval.Operation != request.Operation || approval.Table != command.Table {
			return ErrInvalidWorkerRequest
		}
		if err := p.authorizeChildrenLocked(request, command); err != nil {
			return err
		}
		ctx := project.WithCaller(request.executionContext(), request.ProjectID, actor)
		var err error
		if request.nativeSession != nil {
			if p.policy == nil {
				return ErrActorDenied
			}
			ctx, err = database.WithPinnedProjectSession(ctx, *request.nativeSession)
			if err != nil {
				return relationalError(err)
			}
		}
		if p.policy == nil {
			// Legacy compatibility keeps its shared SQLite reservation.
			release, err := p.registry.fenceRelationalPolicyLocked(request.executionContext(), request.ProjectID, false)
			if err != nil {
				return err
			}
			defer release()
		} else {
			// The native path pins authoritative policy before any SQL effect
			// and repeats authorization while the row lock is held at commit.
			if p.policyGuard == nil {
				return ErrActorDenied
			}
			ctx, err = database.WithPinnedProjectPolicy(ctx, *p.policy, func(current database.ProjectPolicySnapshot) error {
				if current.Revision != p.policy.Revision || !bytes.Equal(current.Document, p.policy.Document) {
					return ErrActorDenied
				}
				if err := p.policyGuard(); err != nil {
					return err
				}
				if err := p.registry.authorizeInvocationLocked(request, false); err != nil {
					return err
				}
				return p.authorizeChildrenLocked(request, command)
			})
			if err != nil {
				return relationalError(err)
			}
		}
		if err := p.registry.authorizeInvocationLocked(request, false); err != nil {
			return err
		}
		if err := p.authorizeChildrenLocked(request, command); err != nil {
			return err
		}
		var result json.RawMessage
		if command.RelatedTo != nil {
			result, err := p.relational.ReadRelated(ctx, command, func() error {
				if err := request.executionContext().Err(); err != nil {
					return err
				}
				if err := p.registry.authorizeInvocationLocked(request, false); err != nil {
					return err
				}
				return p.authorizeChildrenLocked(request, command)
			})
			if err != nil {
				return relationalError(err)
			}
			response.Payload = result
			return nil
		}
		if published {
			authorize := func() error {
				if err := request.executionContext().Err(); err != nil {
					return err
				}
				return p.registry.authorizeInvocationLocked(request, false)
			}
			var err error
			if command.IsWrite() {
				result, err = p.relational.WritePublished(ctx, command, authorize)
			} else {
				result, err = p.relational.ReadPublished(ctx, command, authorize)
			}
			if err != nil {
				return relationalError(err)
			}
			response.Payload = result
			return nil
		}
		err = p.relational.WithinProject(ctx, !command.IsWrite(), func(ctx context.Context, tx *sql.Tx, namespace database.Namespace) error {
			var err error
			result, err = command.Execute(ctx, tx, namespace, actor)
			return err
		}, func() error {
			// Registry admission and lifecycle read locks remain held while
			// this callback runs; recheck project and effective grants.
			if err := request.executionContext().Err(); err != nil {
				return err
			}
			if err := p.registry.authorizeInvocationLocked(request, false); err != nil {
				return err
			}
			return p.authorizeChildrenLocked(request, command)
		})
		if err != nil {
			return relationalError(err)
		}
		response.Payload = result
		return nil
	}, nil
}

// authorizeChildrenLocked reuses the active installation and actor policy of
// the parent invocation. It does not issue a new credential or accept a
// caller-supplied scope. Registry readiness/installation locks must be held.
func (p relationalStoragePlanner) authorizeChildrenLocked(request WorkerRequest, command database.Command) error {
	manifest := p.registry.registered[request.PluginID+"@"+request.Version].Manifest
	if related := command.RelatedTo; related != nil {
		if p.policy == nil || request.httpRoute == nil || request.functionRead || request.functionTransaction != nil || request.publishedFunction != "" {
			return ErrGrantDenied
		}
		operation := "database.records.get"
		if _, auth, published := publishedDatabaseKind(request.Operation); published {
			operation = "database.published." + auth + ".get"
		}
		route, exists := manifest.Route(operation)
		if !exists || route.Method != "POST" || route.Auth != request.httpRoute.Auth || route.ResourceField != "table" || route.Helper != "sdk.context" {
			return ErrGrantDenied
		}
		match, ok := p.registry.matchHTTPRouteLocked(request.ProjectID, route.Method, mountedHTTPPath(manifest.Mount, route.Path))
		if !ok || match.PluginID != request.PluginID || match.Version != request.Version || match.Operation != operation {
			return ErrGrantDenied
		}
		child := request
		child.Operation, child.httpRoute = operation, &match
		payload, err := json.Marshal(map[string]string{"table": related.SourceTable, "id": related.SourceID})
		if err != nil {
			return ErrInvalidWorkerRequest
		}
		child.Payload = payload
		if err := p.registry.authorizeInvocationLocked(child, false); err != nil {
			return err
		}
	}
	for _, required := range command.RequiredAuthorizations() {
		child := request
		child.Operation = "database." + required.Kind
		route, exists := manifest.Route(child.Operation)
		if !exists || route.ResourceField != "table" || route.Auth != "operator" || route.Helper != "sdk.context" {
			return ErrGrantDenied
		}
		child.httpRoute = nil
		if scope := request.functionTransaction; scope != nil {
			installation := p.registry.installations[request.ProjectID+":"+request.PluginID+"@"+request.Version]
			if scope.allow == nil || !installation.Resources[route.Capability][required.Table] {
				return ErrGrantDenied
			}
			if err := scope.allow(route.Capability); err != nil {
				return err
			}
			child.functionTransaction = nil
		}
		payload, err := json.Marshal(map[string]string{"table": required.Table})
		if err != nil {
			return ErrInvalidWorkerRequest
		}
		child.Payload = payload
		if err := p.registry.authorizeInvocationLocked(child, false); err != nil {
			return err
		}
	}
	return nil
}

func relationalError(err error) error {
	switch {
	case errors.Is(err, database.ErrQuery), errors.Is(err, database.ErrIdentifier):
		return ErrInvalidWorkerRequest
	case errors.Is(err, database.ErrConflict), errors.Is(err, database.ErrIdempotency):
		return ErrModelConflict
	case errors.Is(err, database.ErrSchemaDrift), errors.Is(err, database.ErrUnavailable):
		return ErrStoredResourceMissing
	case errors.Is(err, database.ErrScopeRequired), errors.Is(err, database.ErrUnsafeRole), errors.Is(err, database.ErrServerCredential), errors.Is(err, database.ErrProjectPolicy), errors.Is(err, database.ErrProjectSession):
		return ErrActorDenied
	case errors.Is(err, ErrObservationCapacity), errors.Is(err, ErrGrantDenied), errors.Is(err, ErrActorDenied), errors.Is(err, ErrProjectInvalid), errors.Is(err, ErrDisabled), errors.Is(err, ErrNotReady), errors.Is(err, ErrLifecycleStorage):
		return err
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	var pgError *pq.Error
	if errors.As(err, &pgError) {
		switch string(pgError.Code) {
		case "23505", "23503", "23514", "23502":
			return ErrModelConflict
		case "53400":
			return ErrObservationCapacity
		case "42501":
			return ErrActorDenied
		}
	}
	// Driver errors may contain SQL fragments, credentials or sensitive values.
	return ErrStoredResourceMissing
}
