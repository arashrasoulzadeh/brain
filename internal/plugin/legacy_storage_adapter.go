package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrStoredResourceMissing = errors.New("stored resource not found")
var ErrRoomClosed = errors.New("room is closed")

type legacyStoragePlanner struct {
	storage *SQLiteStorage
}

func (p legacyStoragePlanner) Supports(pluginID string) bool {
	switch pluginID {
	case "games", "files", "matchmaking", "rooms", "analytics", "tables", "arena", "auth", "invites", "subscriptions", "leaderboards":
		return true
	default:
		return false
	}
}

func (p legacyStoragePlanner) Prepare(request WorkerRequest) (WorkerRequest, func() error, error) {
	if request.PluginID == "leaderboards" || request.PluginID == "auth" || isMatchmakingPair(request) || isMatchedRoomProvision(request) || isMatchedArenaStart(request) || isMatchedArenaSnapshot(request) || isMatchedGame(request) {
		return request, nil, ErrInvalidWorkerRequest // requires response-aware commit
	}
	prepared, effect, err := prepareLegacyStorageEffect(p.storage, request)
	if err != nil || effect == nil {
		return prepared, nil, err
	}
	return prepared, func() error { return effect(p.storage.db) }, nil
}

// prepareResponseWithObservations extends the trusted planner for operations
// whose durable state depends on successful worker output (e.g. generated
// password hashes and sessions). Private material is removed before returning.
func (p legacyStoragePlanner) prepareResponseWithObservations(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	if request.PluginID == "leaderboards" {
		return p.prepareLeaderboardSnapshot(request)
	}
	if request.PluginID == "auth" {
		return p.prepareAuthStorage(request)
	}
	if isMatchmakingPair(request) {
		return p.prepareMatchmakingPair(request)
	}
	if isMatchedGame(request) {
		return p.prepareMatchedGame(request)
	}
	prepared, commit, err := p.prepareWithObservations(request)
	if err != nil || commit == nil {
		return prepared, nil, err
	}
	return prepared, func(response *WorkerResponse, deliveries []observationDelivery) error {
		if isMatchedArenaSnapshot(request) && (len(response.Observations) != 0 || len(deliveries) != 0) {
			return ErrInvalidWorkerRequest
		}
		return commit(deliveries)
	}, nil
}

// prepareWithObservations binds the existing storage effect and outbox inserts
// to one transaction. Neither is visible if the other fails.
func (p legacyStoragePlanner) prepareWithObservations(request WorkerRequest) (WorkerRequest, func([]observationDelivery) error, error) {
	prepared, effect, err := prepareLegacyStorageEffect(p.storage, request)
	if err != nil {
		return prepared, nil, err
	}
	return prepared, func(deliveries []observationDelivery) error {
		if effect == nil && len(deliveries) == 0 {
			return nil
		}
		tx, err := p.storage.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, delivery := range deliveries {
			if err := enqueueSQLiteObservation(tx, delivery, time.Now()); err != nil {
				return err
			}
		}
		if effect != nil {
			if err := effect(tx); err != nil {
				return err
			}
		}
		return tx.Commit()
	}, nil
}

func prepareLegacyStorageRequest(storage *SQLiteStorage, request WorkerRequest) (WorkerRequest, func() error, error) {
	return legacyStoragePlanner{storage: storage}.Prepare(request)
}

// Prepare only host-owned storage snapshots. Never let a caller provide the
// stored state consumed by the worker, even when the record does not exist.
func prepareLegacyStorageEffect(storage *SQLiteStorage, request WorkerRequest) (WorkerRequest, func(sqliteExecutor) error, error) {
	if request.PluginID == "tables" && tableSchemaOperation(request.Operation) {
		return prepareTableSchema(storage, request)
	}
	if request.PluginID == "tables" && (needsTablePage(request) || request.Operation == "tables.update" || request.Operation == "tables.delete") {
		return prepareTableAdmin(storage, request)
	}
	if request.PluginID == "analytics" && request.Operation == "analytics.timeline" {
		return prepareAnalyticsTimeline(storage, request)
	}
	if request.PluginID == "analytics" && (request.Operation == "analytics.history" || request.Operation == "analytics.summary") {
		return prepareAnalyticsRead(storage, request)
	}
	if storage == nil {
		if requiresDurableAdminSnapshot(request) {
			return request, nil, ErrStoredResourceMissing
		}
		return request, nil, nil
	}
	if isMatchedRoomProvision(request) {
		return prepareMatchedRoomProvision(storage, request)
	}
	if request.PluginID == "arena" {
		return prepareArenaStorageEffect(storage, request)
	}
	if request.PluginID == "invites" {
		return prepareInviteStorageEffect(storage, request)
	}
	if request.PluginID == "subscriptions" {
		return prepareSubscriptionStorageEffect(storage, request)
	}
	var keyField string
	switch request.PluginID + "/" + request.Operation {
	case "files/files.upload", "files/files.publish", "files/files.download", "files/files.metadata":
		keyField = "key"
	case "matchmaking/matchmaking.queue", "matchmaking/matchmaking.cancel", "matchmaking/matchmaking.assign", "matchmaking/matchmaking.status",
		"matchmaking/matchmaking.player.queue", "matchmaking/matchmaking.player.cancel", "matchmaking/matchmaking.player.status":
		keyField = "id"
	case "rooms/rooms.create", "rooms/rooms.join", "rooms/rooms.reconnect", "rooms/rooms.result", "rooms/rooms.admin.remove-member", "rooms/rooms.admin.close":
		keyField = "id"
	case "tables/tables.write", "tables/tables.read", "tables/tables.schema":
		keyField = "table"
	case "analytics/analytics.capture", "analytics/@observe/rooms/connected", "analytics/@observe/games/finished":
	default:
		return request, nil, nil
	}

	var input map[string]any
	decoder := json.NewDecoder(bytes.NewReader(request.Payload))
	if request.PluginID == "tables" {
		decoder.UseNumber()
	}
	if !json.Valid(request.Payload) || decoder.Decode(&input) != nil || input == nil {
		return request, nil, ErrInvalidWorkerRequest
	}
	key := ""
	payload := map[string]any{}
	if keyField != "" {
		value, _ := input[keyField].(string)
		key = strings.TrimSpace(value)
		if key == "" {
			return request, nil, ErrInvalidWorkerRequest
		}
		payload[keyField] = key
	}
	var commit func(sqliteExecutor) error
	switch request.PluginID {
	case "files":
		if request.Operation == "files.upload" {
			data, ok := input["data"].(string)
			if !ok || data == "" {
				return request, nil, ErrInvalidWorkerRequest
			}
			filename, _ := input["filename"].(string)
			contentType, _ := input["contentType"].(string)
			_, _, previous, err := storage.fileWithMetadata(request.ProjectID, key)
			if err != nil {
				return request, nil, err
			}
			meta := deriveFileMetadata(key, data, filename, contentType)
			meta.CreatedAt, meta.UpdatedAt = previous.CreatedAt, fileTimestamp()
			if meta.CreatedAt == "" {
				meta.CreatedAt = meta.UpdatedAt
			}
			var projectQuota int64
			if request.HostContext != nil {
				if q, ok := configuredFileProjectQuota(request.HostContext.Config); ok {
					projectQuota = q
				}
			}
			payload["data"], payload["metadata"] = data, meta
			commit = func(db sqliteExecutor) error {
				if projectQuota > 0 {
					if err := checkProjectFileQuota(db, request.ProjectID, key, meta.StoredBytes, projectQuota); err != nil {
						return err
					}
				}
				return putSQLiteFileMetadata(db, request.ProjectID, key, data, false, meta)
			}
		} else {
			data, published, meta, err := storage.fileWithMetadata(request.ProjectID, key)
			if err != nil {
				return request, nil, err
			}
			if data == "" && meta.Encoding != "binary" {
				return request, nil, ErrStoredResourceMissing
			}
			if request.Operation == "files.publish" {
				if !published || meta.PublishedAt == "" {
					meta.PublishedAt = fileTimestamp()
				}
				published = true
				commit = func(db sqliteExecutor) error {
					return putSQLiteFileMetadata(db, request.ProjectID, key, data, true, meta)
				}
			}
			payload["data"], payload["published"], payload["metadata"] = data, published, meta
		}
	case "matchmaking":
		player := isPlayerMatchmakingOperation(request)
		owner := ""
		if player {
			actor := invocationActor(request.accessPrincipal)
			if actor.Kind != "user" || !actor.Authenticated || !strings.HasPrefix(actor.ID, request.ProjectID+":") {
				return request, nil, ErrActorDenied
			}
			owner = actor.ID
			if supplied, ok := input["playerId"]; ok && supplied != owner {
				return request, nil, ErrActorDenied
			}
			if input["id"] != key || len(key) > 128 || !isValidProjectID(key) {
				return request, nil, ErrInvalidWorkerRequest
			}
		}
		// Freeze the admitted snapshot so a competing cancellation or assignment
		// cannot be overwritten by a worker that planned its write earlier.
		state, previous, exists, err := storage.stateSnapshot(request.ProjectID, "matchmaking", key)
		if err != nil {
			return request, nil, err
		}
		var deadline int64
		if exists {
			if player && (state == nil || state["playerId"] != owner) {
				return request, nil, ErrStoredResourceMissing
			}
			if state == nil || state["id"] != key {
				return request, nil, ErrModelSchema
			}
			switch state["status"] {
			case "queued", "assigned", "cancelled":
			default:
				return request, nil, ErrModelSchema
			}
			if state["playerId"] != nil {
				deadline, err = storedMatchmakingDeadline(state)
				if err != nil {
					return request, nil, err
				}
				state["expiresAt"] = deadline
				if state["status"] == "queued" && time.Now().UnixMilli() >= deadline {
					state["status"] = "expired"
				}
			}
		}
		if request.Operation == "matchmaking.queue" || request.Operation == "matchmaking.player.queue" {
			if exists {
				return request, nil, ErrModelConflict
			}
			state = map[string]any{"id": key, "status": "queued"}
			if player {
				scope, ok := input["scope"].(string)
				if !ok || len(scope) > 128 || !isValidProjectID(scope) {
					return request, nil, ErrInvalidWorkerRequest
				}
				state["playerId"], state["scope"] = owner, scope
				ttl, err := matchmakingTicketTTL(request)
				if err != nil {
					return request, nil, err
				}
				createdAt := time.Now().UnixMilli()
				deadline = createdAt + ttl.Milliseconds()
				state["createdAt"], state["pluginVersion"], state["expiresAt"] = createdAt, request.Version, deadline
			}
		}
		if state == nil {
			return request, nil, ErrStoredResourceMissing
		}
		if request.Operation == "matchmaking.cancel" || request.Operation == "matchmaking.player.cancel" || request.Operation == "matchmaking.assign" {
			if state["status"] != "queued" {
				return request, nil, ErrModelConflict
			}
			state["updatedAt"] = time.Now().UnixMilli()
			if request.Operation == "matchmaking.cancel" || request.Operation == "matchmaking.player.cancel" {
				state["status"] = "cancelled"
			} else {
				state["status"] = "assigned"
			}
		}
		if request.Operation != "matchmaking.status" && request.Operation != "matchmaking.player.status" {
			maxActive, err := matchmakingMaxActiveTickets(request)
			if err != nil {
				return request, nil, err
			}
			retention, err := matchmakingRetention(request)
			if err != nil {
				return request, nil, err
			}
			next, err := json.Marshal(state)
			if err != nil {
				return request, nil, err
			}
			commit = func(db sqliteExecutor) error {
				now := time.Now().UnixMilli()
				if deadline != 0 && now >= deadline {
					return ErrModelConflict
				}
				if request.Operation == "matchmaking.player.queue" || request.Operation == "matchmaking.queue" {
					if err := pruneExpiredMatchmakingTickets(db, request.ProjectID, now, retention); err != nil {
						return err
					}
				}
				if request.Operation == "matchmaking.player.queue" {
					return insertActiveMatchmakingTicket(db, request.ProjectID, key, owner, string(next), now, maxActive)
				}
				if request.Operation == "matchmaking.queue" {
					return insertOperatorMatchmakingTicket(db, request.ProjectID, key, string(next), now, maxActive)
				}
				return compareAndSwapPluginState(db, request.ProjectID, "matchmaking", key, previous, exists, string(next))
			}
		}
		payload["ticket"] = state
	case "rooms":
		// Freeze the stored bytes. Even a second host process must not be able
		// to overwrite a closure with a previously planned join or result.
		state, previous, exists, err := storage.stateSnapshot(request.ProjectID, "rooms", key)
		if err != nil {
			return request, nil, err
		}
		if exists && state == nil {
			return request, nil, ErrModelSchema
		}
		changed := false
		if request.Operation == "rooms.create" {
			if state != nil && state["closed"] == true {
				return request, nil, ErrRoomClosed
			}
			if state != nil && state["matchId"] != nil {
				return request, nil, ErrModelConflict
			}
			state = map[string]any{"id": key, "members": []any{}}
			changed = true
		}
		if state == nil {
			return request, nil, ErrStoredResourceMissing
		}
		if state["closed"] == true && request.Operation != "rooms.admin.close" {
			_, writesResult := input["result"]
			if request.Operation != "rooms.result" || writesResult {
				return request, nil, ErrRoomClosed
			}
		}
		if request.Operation == "rooms.admin.close" || request.Operation == "rooms.admin.remove-member" {
			if request.Operation == "rooms.admin.close" {
				state["closed"] = true
			} else {
				member, _ := input["member"].(string)
				if member == "" || strings.TrimSpace(member) != member {
					return request, nil, ErrInvalidWorkerRequest
				}
				members, _ := state["members"].([]any)
				remaining := make([]any, 0, len(members))
				found := false
				for _, existing := range members {
					if existing == member {
						found = true
					} else {
						remaining = append(remaining, existing)
					}
				}
				if !found {
					return request, nil, ErrStoredResourceMissing
				}
				state["members"] = remaining
				payload["member"] = member
			}
			changed = true
		}
		if request.Operation == "rooms.join" || request.Operation == "rooms.reconnect" {
			member, _ := input["member"].(string)
			member = strings.TrimSpace(member)
			if member == "" {
				return request, nil, ErrInvalidWorkerRequest
			}
			payload["member"] = member
			members, _ := state["members"].([]any)
			found := false
			for _, existing := range members {
				if existing == member {
					found = true
				}
			}
			if !found {
				if state["matchId"] != nil {
					return request, nil, ErrActorDenied
				}
				members = append(members, member)
			}
			state["members"] = members
			changed = true
		}
		if request.Operation == "rooms.result" {
			if value, ok := input["result"]; ok {
				state["result"] = value
				payload["result"] = value
				changed = true
			}
		}
		if changed {
			next, err := json.Marshal(state)
			if err != nil {
				return request, nil, err
			}
			commit = func(db sqliteExecutor) error {
				return compareAndSwapPluginState(db, request.ProjectID, "rooms", key, previous, exists, string(next))
			}
		}
		payload["room"] = state
	case "analytics":
		var event map[string]any
		if strings.HasPrefix(request.Operation, observationPrefix) {
			source, name, ok := strings.Cut(strings.TrimPrefix(request.Operation, observationPrefix), "/")
			if !ok || input["projectId"] != request.ProjectID || input["pluginId"] != source || input["event"] != name {
				return request, nil, ErrInvalidWorkerRequest
			}
			event = map[string]any{"projectId": request.ProjectID, "name": source + "." + name, "fields": input["payload"], "observationId": input["id"]}
			payload = input
		} else {
			if identity, supplied := input["projectId"]; supplied && identity != request.ProjectID {
				return request, nil, ErrInvalidWorkerRequest
			}
			event = map[string]any{"projectId": request.ProjectID, "name": input["name"], "fields": input["fields"]}
			payload = event
		}
		state, previous, exists, err := storage.stateSnapshot(request.ProjectID, "analytics", "events")
		if err != nil {
			return request, nil, err
		}
		if state == nil {
			state = map[string]any{"events": []any{}}
		}
		events, _ := state["events"].([]any)
		if observationID, ok := event["observationId"].(string); ok && observationID != "" {
			for _, existing := range events {
				if record, ok := existing.(map[string]any); ok && record["observationId"] == observationID {
					return request, nil, nil
				}
			}
		}
		event["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
		state["events"] = append(events, event)
		next, err := json.Marshal(state)
		if err != nil {
			return request, nil, err
		}
		// A second host may have appended an event while the worker was
		// running. Reject the stale effect; the surrounding transaction
		// also rolls back its observation enqueue.
		commit = func(db sqliteExecutor) error {
			return compareAndSwapPluginState(db, request.ProjectID, "analytics", "events", previous, exists, string(next))
		}
	case "tables":
		if request.Operation == "tables.write" {
			row, ok := input["row"].(map[string]any)
			if !ok || row == nil {
				return request, nil, ErrInvalidWorkerRequest
			}
			payload["row"] = row
			commit = func(db sqliteExecutor) error {
				return appendSQLiteRow(db, request.ProjectID, key, row)
			}
		} else {
			rows, err := storage.Rows(request.ProjectID, key)
			if err != nil {
				return request, nil, err
			}
			payload["rows"] = rows
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return request, nil, err
	}
	request.Payload = encoded
	return request, commit, nil
}

// Player routes require durable state even when no storage planner is bound.
func isPlayerMatchmakingOperation(request WorkerRequest) bool {
	if request.PluginID != "matchmaking" {
		return false
	}
	switch request.Operation {
	case "matchmaking.player.queue", "matchmaking.player.status", "matchmaking.player.cancel", "matchmaking.player.match":
		return true
	default:
		return false
	}
}
