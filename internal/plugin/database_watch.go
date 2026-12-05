package plugin

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func databaseWatchOperation(operation string) bool {
	switch operation {
	case "database.published.user.watch.open", "database.published.user.watch.poll", "database.published.user.watch.renew", "database.published.user.watch.close",
		"database.published.public.watch.open", "database.published.public.watch.poll", "database.published.public.watch.renew", "database.published.public.watch.close":
		return true
	default:
		return false
	}
}

// A watch does not grant read permission. Every open, poll, renew, close and
// delivery requires the ordinary published list route and live session (for user).
func (r *Registry) authorizeDatabaseWatchReadLocked(request WorkerRequest, table string) error {
	_, auth, ok := publishedDatabaseKind(request.Operation)
	if !ok {
		return ErrGrantDenied
	}
	listPath := "/database/published/user/list"
	listOp := "database.published.user.list"
	if auth == "public" {
		listPath = "/database/published/public/list"
		listOp = "database.published.public.list"
	}
	match, ok := r.matchHTTPRouteLocked(request.ProjectID, "POST", listPath)
	if !ok || match.PluginID != "database" || match.Version != request.Version ||
		match.Operation != listOp || match.Auth != auth {
		return ErrGrantDenied
	}
	read := request
	read.Operation = match.Operation
	read.httpRoute = &match
	read.Payload, _ = json.Marshal(map[string]string{"table": table})
	return r.authorizeInvocationLocked(read, false)
}

func (p relationalStoragePlanner) prepareDatabaseWatch(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	command, err := decodeDatabaseWatch(request.Operation, request.Payload)
	if err != nil {
		return request, nil, err
	}
	if p.storage == nil || p.relational == nil {
		return request, nil, ErrStoredResourceMissing
	}
	// The isolated worker validates the admitted table intent. A watch
	// ticket and its previous revision remain in trusted host memory.
	prepared := request
	prepared.Payload, _ = json.Marshal(map[string]string{"table": command.Table})
	return prepared, func(response *WorkerResponse, deliveries []observationDelivery) error {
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
		authorize := func() error {
			if err := request.executionContext().Err(); err != nil {
				return err
			}
			return p.registry.authorizeInvocationLocked(request, false)
		}
		ctx := project.WithCaller(request.executionContext(), request.ProjectID, request.accessPrincipal)
		var result databaseWatchResponse
		// Take the shared policy reservation before entering PostgreSQL,
		// matching the ordinary relational command and delivery lock order.
		policyTx, err := p.registry.reserveRelationalPolicyLocked(ctx, request.ProjectID, false)
		if err != nil {
			return err
		}
		defer policyTx.Rollback()
		err = p.relational.WithPublishedWatch(ctx, command.Table, authorize, func(ctx context.Context, scope database.WatchScope) error {
			binding := databaseWatchBinding{ProjectID: request.ProjectID, Version: request.Version, Table: command.Table,
				Principal: request.accessPrincipal, SessionDigest: request.userSessionDigest, Scope: scope}
			// Use the reserved transaction rather than nesting a second
			// SQLite writer under the policy reservation.
			var err error
			now := time.Now()
			switch request.Operation {
			case "database.published.user.watch.open", "database.published.public.watch.open":
				result, err = openDatabaseWatchTx(ctx, policyTx, binding, now)
			case "database.published.user.watch.poll", "database.published.public.watch.poll":
				result, err = pollDatabaseWatch(ctx, policyTx, binding, command, now)
			case "database.published.user.watch.renew", "database.published.public.watch.renew":
				result, err = renewDatabaseWatch(ctx, policyTx, binding, command, now)
			case "database.published.user.watch.close", "database.published.public.watch.close":
				result, err = closeDatabaseWatch(ctx, policyTx, binding, command, now)
			default:
				return ErrInvalidWorkerRequest
			}
			return err
		})
		if err != nil {
			return relationalError(err)
		}
		if err := authorize(); err != nil {
			return err
		}
		result.Table = command.Table
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		// Native publication validation is read-only. Commit the SQLite
		// mutation only after that transaction and its final guard succeed.
		if err := policyTx.Commit(); err != nil {
			return ErrLifecycleStorage
		}
		response.Payload = payload
		return nil
	}, nil
}

// An enabled plan may legitimately contain no recipients. A later watch
// starts with a fresh query, never a replay of another user's old events.
type databaseWatchPlan struct {
	Watches []databaseWatch
}

func (r *Registry) planDatabaseWatchesLocked(ctx context.Context, store *SQLiteStorage, projectID, version string, event database.ChangeLease) (*databaseWatchPlan, error) {
	installation := r.installations[projectID+":database@"+version]
	if installation.Config["publishedSubscriptions"] != true || installation.Config["publishedReads"] != true {
		return nil, nil
	}
	plan := &databaseWatchPlan{}
	watches, err := store.activeDatabaseWatches(ctx, projectID, version, event.Table, time.Now())
	if err != nil {
		return nil, err
	}
	userMatch, userOK := r.matchHTTPRouteLocked(projectID, "POST", "/database/published/user/watch/poll")
	if !userOK || userMatch.PluginID != "database" || userMatch.Version != version || userMatch.Operation != "database.published.user.watch.poll" || userMatch.Auth != "user" {
		return nil, ErrGrantDenied
	}
	pubMatch, pubOK := r.matchHTTPRouteLocked(projectID, "POST", "/database/published/public/watch/poll")
	payload, _ := json.Marshal(map[string]string{"table": event.Table})
	for _, watch := range watches {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		binding := watch.Binding
		if !database.WatchMatchesChange(projectID, binding.Principal, binding.Scope, event) {
			continue
		}
		var reqMatch HTTPRouteMatch
		if binding.Principal == "public" && binding.Scope.Mode == "public" {
			if !pubOK || pubMatch.PluginID != "database" || pubMatch.Version != version || pubMatch.Operation != "database.published.public.watch.poll" || pubMatch.Auth != "public" {
				continue
			}
			reqMatch = pubMatch
		} else if strings.HasPrefix(binding.Principal, "user:"+projectID+":") {
			reqMatch = userMatch
		} else {
			continue
		}
		request := WorkerRequest{Protocol: r.HostAPI, ProjectID: projectID, PluginID: "database", Version: version,
			Operation: reqMatch.Operation, Payload: payload, httpRoute: &reqMatch, accessPrincipal: binding.Principal,
			userSessionDigest: binding.SessionDigest, requireAccessPolicy: true}
		if r.authorizeInvocationLocked(request, false) != nil {
			continue
		}
		plan.Watches = append(plan.Watches, watch)
	}
	return plan, nil
}

// Rotate opaque revisions inside the SAME SQLite transaction as the handoff
// receipt and the internal observation queue. No revision is advanced on a
// failed enqueue. A retry of an acknowledged event does not rotate again.
func applyDatabaseWatchPlan(ctx context.Context, tx *sql.Tx, plan *databaseWatchPlan, now time.Time) error {
	if plan == nil {
		return nil
	}
	for _, watch := range plan.Watches {
		binding := watch.Binding
		generation, err := newModelRevision()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE plugin_database_watches SET generation=?
WHERE project_id=? AND plugin_version=? AND table_name=? AND principal=? AND session_digest=? AND ticket_digest=?
AND schema_revision=? AND fingerprint=? AND mode=? AND expires_at>?`, generation,
			binding.ProjectID, binding.Version, binding.Table, binding.Principal, binding.SessionDigest, watch.Digest,
			binding.Scope.Revision, binding.Scope.Fingerprint, binding.Scope.Mode, now.UnixMilli())
		if err != nil {
			return err
		}
	}
	return nil
}
