package plugin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"brain/internal/database"
	"brain/internal/project"
)

// postgresModelExecutor translates only the fixed host model statements.
// No route, field, record ID or other caller data becomes SQL text.
type postgresModelExecutor struct {
	ctx   context.Context
	tx    *sql.Tx
	table string
}

func (p postgresModelExecutor) bind(query string) string {
	query = strings.ReplaceAll(query, "plugin_model_records", p.table)
	var result strings.Builder
	index := 0
	for _, char := range query {
		if char == '?' {
			index++
			result.WriteByte('$')
			result.WriteString(strconv.Itoa(index))
		} else {
			result.WriteRune(char)
		}
	}
	return result.String()
}

func (p postgresModelExecutor) Query(query string, args ...any) (*sql.Rows, error) {
	return p.tx.QueryContext(p.ctx, p.bind(query), args...)
}

func (p postgresModelExecutor) QueryRow(query string, args ...any) *sql.Row {
	return p.tx.QueryRowContext(p.ctx, p.bind(query), args...)
}

func (p postgresModelExecutor) Exec(query string, args ...any) (sql.Result, error) {
	return p.tx.ExecContext(p.ctx, p.bind(query), args...)
}

// InvokePostgresDeclaredModel is an explicit trusted host adapter for the
// existing declared-model contract. It requires an authenticated operator
// and a current PostgreSQL project policy; Access Management remains in its
// dedicated authoritative policy document. No worker receives storage access.
func (r *Registry) InvokePostgresDeclaredModel(ctx context.Context, store *database.Store, request WorkerRequest, authorize func() error) (WorkerResponse, error) {
	caller, ok := project.CallerFromContext(ctx)
	if r == nil || store == nil || authorize == nil || !ok || caller.ProjectID != request.ProjectID ||
		!strings.HasPrefix(caller.ActorID, "operator:") || !validAccessPrincipal(caller.ActorID) {
		return WorkerResponse{}, ErrActorDenied
	}
	if request.PluginID == accessPluginID {
		return WorkerResponse{}, ErrGrantDenied
	}
	// Reconstruct host-only request fields, never inherit authority from a
	// pre-enriched or delegated request.
	request = WorkerRequest{Protocol: request.Protocol, ProjectID: request.ProjectID, PluginID: request.PluginID, Version: request.Version,
		Operation: request.Operation, Payload: bytes.Clone(request.Payload), accessPrincipal: caller.ActorID, requireAccessPolicy: true, callContext: ctx}
	if err := ValidateWorkerRequest(request, r.HostAPI); err != nil {
		return WorkerResponse{}, err
	}
	if err := validatePayloadProject(request); err != nil {
		return WorkerResponse{}, err
	}
	snapshot, err := store.LoadProjectPolicy(project.WithCaller(ctx, caller.ProjectID, database.ProjectPolicyPrincipal), authorize)
	if err != nil {
		return WorkerResponse{}, relationalError(err)
	}
	view, err := r.projectPolicyView(snapshot)
	if err != nil {
		return WorkerResponse{}, err
	}
	manifest, exists := view.registered[request.PluginID+"@"+request.Version]
	route, declared := manifest.Manifest.Route(request.Operation)
	if !exists || !declared || route.Helper != "host.model" || route.Auth != "operator" || !route.Model.valid(manifest.Manifest.Models) {
		return WorkerResponse{}, ErrGrantDenied
	}
	if active := view.active[caller.ProjectID+":"+request.PluginID]; active != "" && active != request.Version {
		return WorkerResponse{}, ErrDisabled
	}
	spec := manifest.Manifest.Models[route.Model.Name]
	guard := func(current database.ProjectPolicySnapshot) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !bytes.Equal(current.Document, snapshot.Document) || current.Revision != snapshot.Revision {
			return ErrActorDenied
		}
		if err := authorize(); err != nil {
			return err
		}
		return view.authorizeInvocationLocked(request, false)
	}
	if err := guard(snapshot); err != nil {
		return WorkerResponse{}, err
	}
	var encoded []byte
	err = store.WithinSeededProjectModel(ctx, snapshot, request.PluginID, route.Model.Name, spec.Version, guard, func(ctx context.Context, tx *sql.Tx, table string) error {
		result, err := executeDeclaredModel(postgresModelExecutor{ctx: ctx, tx: tx, table: table}, request, spec, *route.Model)
		if err != nil {
			return err
		}
		encoded, err = json.Marshal(result)
		return err
	})
	if err != nil {
		if errors.Is(err, database.ErrSnapshotConflict) {
			return WorkerResponse{}, ErrModelSchema
		}
		if errors.Is(err, ErrModelConflict) || errors.Is(err, ErrModelSchema) || errors.Is(err, ErrInvalidWorkerRequest) {
			return WorkerResponse{}, err
		}
		return WorkerResponse{}, relationalError(err)
	}
	return WorkerResponse{Protocol: request.Protocol, Success: true, Payload: encoded}, nil
}
