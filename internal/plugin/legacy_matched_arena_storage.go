package plugin

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

func isMatchedArenaSnapshot(request WorkerRequest) bool {
	return request.PluginID == "arena" && request.Operation == "arena.player.snapshot"
}

func isMatchedArenaStart(request WorkerRequest) bool {
	return request.PluginID == "arena" && request.Operation == "arena.player.start"
}

func (r *Registry) authorizeMatchedArenaStartLocked(request WorkerRequest, manifest Manifest, installation Installation) error {
	count := 0
	for _, dependency := range manifest.OptionalDependencies {
		if strings.HasPrefix(dependency, "rooms@") && r.invocationDependencyAvailableLocked(request.ProjectID, dependency) {
			count++
		}
	}
	if count != 1 {
		return ErrDependencyMissing
	}
	if request.HostContext == nil {
		return nil
	}
	planned, err := matchedRoomCapacity(request.HostContext)
	if err != nil {
		return err
	}
	current, err := matchedRoomCapacity(&InvocationContext{Config: installation.Config})
	if err != nil {
		return err
	}
	if planned != current {
		return ErrModelConflict
	}
	for _, dependency := range request.HostContext.Available {
		if strings.HasPrefix(dependency, "rooms@") && !r.invocationDependencyAvailableLocked(request.ProjectID, dependency) {
			return ErrDependencyMissing
		}
	}
	return nil
}

func loadMatchedArenaRoom(storage *SQLiteStorage, project, id string) (matchedRoomState, string, error) {
	var room matchedRoomState
	_, raw, exists, err := storage.stateSnapshot(project, "rooms", id)
	if err != nil {
		return room, "", err
	}
	if !exists {
		return room, "", ErrStoredResourceMissing
	}
	if json.Unmarshal([]byte(raw), &room) != nil || room.ID != id || room.MatchID != id ||
		len(room.Members) < 2 || len(room.Members) > 64 || room.MaxPlayers < len(room.Members) || room.MaxPlayers > 64 {
		return room, "", ErrModelSchema
	}
	for i, player := range room.Members {
		username, ok := strings.CutPrefix(player, project+":")
		if !ok || !authUsername(username) || len(player) > 128 || slices.Contains(room.Members[:i], player) {
			return room, "", ErrModelSchema
		}
	}
	return room, raw, nil
}

// Lock the exact admitted snapshot without modifying its content. This
// serializes room closure/removal and arena writes across SQLite connections.
func fenceArenaSnapshot(tx *sql.Tx, project, namespace, id, raw string) error {
	return compareAndSwapPluginState(tx, project, namespace, id, raw, true, raw)
}

func authorizeArenaMember(tx *sql.Tx, request WorkerRequest, player, digest, roomID, operation, capability string, now int64) error {
	if err := authorizeLivePlayer(tx, request.ProjectID, player, digest, now); err != nil {
		return err
	}
	allowed, err := accessRuleAllowsIn(tx, request.ProjectID, "user:"+player, "arena", request.Version, operation, capability, roomID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrActorDenied
	}
	return nil
}

func prepareMatchedArenaStart(storage *SQLiteStorage, request WorkerRequest) (WorkerRequest, func(sqliteExecutor) error, error) {
	actor := invocationActor(request.accessPrincipal)
	if request.httpRoute == nil || request.userSessionDigest == "" || actor.Kind != "user" || !actor.Authenticated {
		return request, nil, ErrActorDenied
	}
	capacity, err := matchedRoomCapacity(request.HostContext)
	if err != nil {
		return request, nil, err
	}
	var input struct {
		RoomID string `json:"roomId"`
	}
	if json.Unmarshal(request.Payload, &input) != nil || !isValidProjectID(input.RoomID) || len(input.RoomID) > 128 ||
		request.httpRoute.Params["roomId"] != input.RoomID {
		return request, nil, ErrInvalidWorkerRequest
	}
	room, rawRoom, err := loadMatchedArenaRoom(storage, request.ProjectID, input.RoomID)
	if err != nil {
		return request, nil, err
	}
	if !slices.Contains(room.Members, actor.ID) {
		return request, nil, ErrStoredResourceMissing
	}
	if room.Closed {
		return request, nil, ErrRoomClosed
	}
	if len(room.Members) > capacity {
		return request, nil, ErrModelConflict
	}
	state, previous, exists, err := storage.stateSnapshot(request.ProjectID, "arena", input.RoomID)
	if err != nil {
		return request, nil, err
	}
	var snapshot any
	if exists {
		var stored struct {
			MatchID string   `json:"matchId"`
			State   string   `json:"state"`
			Players []string `json:"players"`
		}
		if json.Unmarshal([]byte(previous), &stored) != nil || stored.MatchID != input.RoomID ||
			stored.State != "active" || !slices.Equal(stored.Players, room.Members) {
			return request, nil, ErrModelConflict
		}
		snapshot = json.RawMessage(previous)
	} else {
		state = map[string]any{"state": "active", "matchId": input.RoomID, "players": room.Members, "sequences": map[string]any{}}
	}
	request.Payload, err = json.Marshal(map[string]any{"roomId": input.RoomID, "players": room.Members, "_brainArena": snapshot})
	if err != nil {
		return request, nil, err
	}
	next, err := json.Marshal(state)
	if err != nil {
		return request, nil, err
	}
	return request, func(db sqliteExecutor) error {
		tx, ok := db.(*sql.Tx)
		if !ok {
			return ErrInvalidWorkerRequest
		}
		if err := fenceArenaSnapshot(tx, request.ProjectID, "rooms", input.RoomID, rawRoom); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		for _, member := range room.Members {
			digest := ""
			if member == actor.ID {
				digest = request.userSessionDigest
			}
			if err := authorizeArenaMember(tx, request, member, digest, input.RoomID, request.Operation, request.Operation, now); err != nil {
				return err
			}
		}
		if exists {
			return fenceArenaSnapshot(tx, request.ProjectID, "arena", input.RoomID, previous)
		}
		return compareAndSwapPluginState(tx, request.ProjectID, "arena", input.RoomID, "", false, string(next))
	}, nil
}

// Matched arenas must not retain stale membership authority after room
// closure or removal. Standalone legacy arenas do not use this fence.
func prepareMatchedArenaMemberFence(storage *SQLiteStorage, request WorkerRequest, roomID string, state map[string]any, previous string) (func(sqliteExecutor) error, error) {
	actor := invocationActor(request.accessPrincipal)
	if actor.Kind != "user" || !actor.Authenticated || request.userSessionDigest == "" ||
		request.httpRoute == nil || request.httpRoute.Params["roomId"] != roomID {
		return nil, ErrActorDenied
	}
	room, rawRoom, err := loadMatchedArenaRoom(storage, request.ProjectID, roomID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(room.Members, actor.ID) {
		return nil, ErrStoredResourceMissing
	}
	if room.Closed {
		return nil, ErrRoomClosed
	}
	var arena struct {
		MatchID string   `json:"matchId"`
		Players []string `json:"players"`
	}
	if json.Unmarshal([]byte(previous), &arena) != nil || arena.MatchID != roomID || (!isMatchedArenaSnapshot(request) && state["state"] != "active") ||
		!slices.Equal(arena.Players, room.Members) {
		return nil, ErrModelConflict
	}
	capability := "arena.input"
	if request.Operation == "arena.connect" || isMatchedArenaSnapshot(request) {
		capability = "arena.snapshot"
	}
	return func(db sqliteExecutor) error {
		tx, ok := db.(*sql.Tx)
		if !ok {
			return ErrInvalidWorkerRequest
		}
		if err := fenceArenaSnapshot(tx, request.ProjectID, "rooms", roomID, rawRoom); err != nil {
			return err
		}
		if err := authorizeArenaMember(tx, request, actor.ID, request.userSessionDigest, roomID, request.Operation, capability, time.Now().UnixMilli()); err != nil {
			return err
		}
		return fenceArenaSnapshot(tx, request.ProjectID, "arena", roomID, previous)
	}, nil
}
