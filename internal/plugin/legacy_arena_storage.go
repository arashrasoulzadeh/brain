package plugin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Arena state is keyed by the admitted project and room. The worker remains
// responsible for domain validation; only a successful invocation can commit
// its proposed state and observations. Never forward a caller-owned snapshot.
func prepareArenaStorageEffect(storage *SQLiteStorage, request WorkerRequest) (WorkerRequest, func(sqliteExecutor) error, error) {
	switch request.Operation {
	case "arena.start", "arena.player.start", "arena.input", "arena.snapshot", "arena.player.snapshot", "arena.result", "arena.connect", "arena.player.input", "arena.admin.interrupt":
	default:
		return request, nil, nil
	}
	if isMatchedArenaStart(request) {
		return prepareMatchedArenaStart(storage, request)
	}
	var input map[string]any
	if json.Unmarshal(request.Payload, &input) != nil || input == nil {
		return request, nil, ErrInvalidWorkerRequest
	}
	room, _ := input["roomId"].(string)
	if room != strings.TrimSpace(room) || !isValidProjectID(room) || len(room) > 128 {
		return request, nil, ErrInvalidWorkerRequest
	}
	var previous string
	err := storage.db.QueryRow(`SELECT value_json FROM plugin_state WHERE project_id=? AND namespace='arena' AND state_key=?`, request.ProjectID, room).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return request, nil, err
	}
	exists := err == nil
	var state map[string]any
	if exists {
		if json.Unmarshal([]byte(previous), &state) != nil || state == nil {
			return request, nil, ErrModelSchema
		}
	}
	if request.Operation == "arena.start" {
		reserved, err := arenaRoomReserved(storage.db, request.ProjectID, room)
		if err != nil {
			return request, nil, err
		}
		if reserved {
			return request, nil, ErrActorDenied
		}
	}
	if request.Operation == "arena.start" && exists {
		return request, nil, ErrModelConflict
	}
	if request.Operation != "arena.start" && !exists {
		return request, nil, ErrStoredResourceMissing
	}
	if isMatchedArenaSnapshot(request) && state["matchId"] == nil {
		return request, nil, ErrStoredResourceMissing
	}
	var roomFence func(sqliteExecutor) error
	if state != nil && state["matchId"] != nil && (request.Operation == "arena.connect" || request.Operation == "arena.player.input" || isMatchedArenaSnapshot(request)) {
		roomFence, err = prepareMatchedArenaMemberFence(storage, request, room, state, previous)
		if err != nil {
			return request, nil, err
		}
	}
	// Capture the original snapshot before constructing the proposed mutation.
	payload := map[string]any{"roomId": room, "_brainArena": state}
	if exists {
		payload["_brainArena"] = json.RawMessage(previous)
	}
	switch request.Operation {
	case "arena.start":
		payload["players"] = input["players"]
		state = map[string]any{"state": "active", "players": input["players"], "sequences": map[string]any{}}
	case "arena.input", "arena.player.input":
		if state["gameMode"] != nil {
			return request, nil, ErrActorDenied
		}
		player, _ := input["playerId"].(string)
		player = strings.TrimSpace(player)
		if request.Operation == "arena.player.input" {
			actor := invocationActor(request.accessPrincipal)
			if actor.Kind != "user" || !actor.Authenticated || !strings.HasPrefix(actor.ID, request.ProjectID+":") || (input["playerId"] != nil && input["playerId"] != actor.ID) {
				return request, nil, ErrActorDenied
			}
			player = actor.ID
		}
		payload["playerId"], payload["sequence"], payload["payload"] = player, input["sequence"], input["payload"]
		sequences, ok := state["sequences"].(map[string]any)
		if !ok {
			return request, nil, ErrModelSchema
		}
		sequences[player] = input["sequence"]
	case "arena.admin.interrupt":
		reason, _ := input["reason"].(string)
		reason = strings.TrimSpace(reason)
		if reason == "" || len(reason) > 256 || strings.ContainsRune(reason, 0) {
			return request, nil, ErrInvalidWorkerRequest
		}
		if state["state"] != "active" {
			return request, nil, ErrModelConflict
		}
		payload["reason"] = reason
		payload["interruptedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		state["state"] = "interrupted"
		state["interruption"] = map[string]any{"reason": reason, "interruptedAt": payload["interruptedAt"]}
	case "arena.result":
		if state["gameMode"] != nil {
			return request, nil, ErrActorDenied
		}
		_, _, gameExists, err := storage.stateSnapshot(request.ProjectID, matchedGameNamespace, room)
		if err != nil {
			return request, nil, err
		}
		if gameExists {
			return request, nil, ErrActorDenied
		}
		payload["winnerIds"], payload["completedAt"] = input["winnerIds"], input["completedAt"]
		completed, _ := input["completedAt"].(string)
		state["state"] = "finished"
		state["result"] = map[string]any{"winnerIds": input["winnerIds"], "completedAt": strings.TrimSpace(completed)}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return request, nil, err
	}
	request.Payload = encoded
	if request.Operation == "arena.snapshot" || request.Operation == "arena.connect" || isMatchedArenaSnapshot(request) {
		return request, roomFence, nil
	}
	// Freeze the proposed bytes. The CAS prevents stale writes across host
	// processes as well as duplicate starts. The outbox shares this transaction.
	next, err := json.Marshal(state)
	if err != nil {
		return request, nil, err
	}
	return request, func(db sqliteExecutor) error {
		if request.Operation == "arena.start" {
			return insertStandaloneArena(db, request.ProjectID, room, string(next))
		}
		if roomFence != nil {
			if err := roomFence(db); err != nil {
				return err
			}
		}
		return compareAndSwapPluginState(db, request.ProjectID, "arena", room, previous, exists, string(next))
	}, nil
}

// compareAndSwapPluginState is shared by durable snapshot adapters. The key
// and namespace come from the trusted planner, never from a worker response.
func compareAndSwapPluginState(db sqliteExecutor, projectID, namespace, key, previous string, exists bool, next string) error {
	var result sql.Result
	var err error
	if exists {
		result, err = db.Exec(`UPDATE plugin_state SET value_json=? WHERE project_id=? AND namespace=? AND state_key=? AND value_json=?`, next, projectID, namespace, key, previous)
	} else {
		result, err = db.Exec(`INSERT INTO plugin_state(project_id,namespace,state_key,value_json) VALUES(?,?,?,?) ON CONFLICT(project_id,namespace,state_key) DO NOTHING`, projectID, namespace, key, next)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrModelConflict
	}
	return nil
}

const arenaRoomReservationSQL = `SELECT 1 FROM plugin_state WHERE project_id=? AND state_key=? AND
	(namespace='matchmaking.matches' OR (namespace='rooms' AND json_extract(value_json,'$.matchId') IS NOT NULL))`

func arenaRoomReserved(db sqliteExecutor, project, room string) (bool, error) {
	var reserved bool
	err := db.QueryRow("SELECT EXISTS ("+arenaRoomReservationSQL+")", project, room).Scan(&reserved)
	return reserved, err
}

// The predicate and insert share one write statement, including when a
// separate host provisions the matched room after the operator's plan.
func insertStandaloneArena(db sqliteExecutor, project, room, next string) error {
	result, err := db.Exec(`INSERT INTO plugin_state(project_id,namespace,state_key,value_json)
		SELECT ?,'arena',?,? WHERE NOT EXISTS (`+arenaRoomReservationSQL+`)
		ON CONFLICT(project_id,namespace,state_key) DO NOTHING`, project, room, next, project, room)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrModelConflict
	}
	return nil
}
