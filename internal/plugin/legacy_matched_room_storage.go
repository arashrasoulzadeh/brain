package plugin

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type matchedRoomRecord struct {
	ID            string   `json:"id"`
	Scope         string   `json:"scope"`
	PluginVersion string   `json:"pluginVersion"`
	TicketIDs     []string `json:"ticketIds"`
	Players       []string `json:"players"`
}

type matchedRoomState struct {
	ID         string   `json:"id"`
	MatchID    string   `json:"matchId"`
	Members    []string `json:"members"`
	MaxPlayers int      `json:"maxPlayers"`
	Closed     bool     `json:"closed"`
}

func isMatchedRoomProvision(request WorkerRequest) bool {
	return request.PluginID == "rooms" && request.Operation == "rooms.player.provision"
}

func (r *Registry) matchedRoomDependencyAvailableLocked(project string, manifest Manifest) bool {
	count := 0
	for _, dependency := range manifest.OptionalDependencies {
		if strings.HasPrefix(dependency, "matchmaking@") && r.invocationDependencyAvailableLocked(project, dependency) {
			count++
		}
	}
	return count == 1
}

func matchedRoomCapacity(context *InvocationContext) (int, error) {
	if context == nil {
		return 0, ErrInvalidWorkerRequest
	}
	value, configured := context.Config["maxPlayers"]
	if !configured {
		return 64, nil
	}
	var capacity float64
	switch value := value.(type) {
	case int:
		capacity = float64(value)
	case float64:
		capacity = value
	default:
		return 0, ErrInvalidConfig
	}
	if capacity < 1 || capacity > 64 || float64(int(capacity)) != capacity {
		return 0, ErrInvalidConfig
	}
	return int(capacity), nil
}

// The Rooms worker owns membership validation. The storage adapter supplies
// the exact committed match and persists the room only after worker success.
func prepareMatchedRoomProvision(storage *SQLiteStorage, request WorkerRequest) (WorkerRequest, func(sqliteExecutor) error, error) {
	actor := invocationActor(request.accessPrincipal)
	if request.httpRoute == nil || request.userSessionDigest == "" || actor.Kind != "user" || !actor.Authenticated {
		return request, nil, ErrActorDenied
	}
	capacity, err := matchedRoomCapacity(request.HostContext)
	if err != nil {
		return request, nil, err
	}
	var input struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(request.Payload, &input) != nil || len(input.ID) > 128 || !isValidProjectID(input.ID) || !strings.HasPrefix(input.ID, "match-") {
		return request, nil, ErrInvalidWorkerRequest
	}
	_, rawMatch, exists, err := storage.stateSnapshot(request.ProjectID, "matchmaking.matches", input.ID)
	if err != nil {
		return request, nil, err
	}
	if !exists {
		return request, nil, ErrStoredResourceMissing
	}
	var match matchedRoomRecord
	if json.Unmarshal([]byte(rawMatch), &match) != nil || match.ID != input.ID || len(match.Players) < 2 ||
		len(match.Players) > 64 || len(match.Players) != len(match.TicketIDs) || len(match.Scope) > 128 || !isValidProjectID(match.Scope) {
		return request, nil, ErrModelSchema
	}
	if !slices.Contains(match.Players, actor.ID) {
		return request, nil, ErrStoredResourceMissing
	}
	if len(match.Players) > capacity {
		return request, nil, ErrModelConflict
	}
	if !slices.Contains(request.HostContext.Available, "matchmaking@"+match.PluginVersion) {
		return request, nil, ErrDependencyMissing
	}
	for i, player := range match.Players {
		username, ok := strings.CutPrefix(player, request.ProjectID+":")
		if !ok || !authUsername(username) || slices.Contains(match.Players[:i], player) ||
			len(match.TicketIDs[i]) > 128 || !isValidProjectID(match.TicketIDs[i]) || slices.Contains(match.TicketIDs[:i], match.TicketIDs[i]) {
			return request, nil, ErrModelSchema
		}
	}
	room := matchedRoomState{ID: input.ID, MatchID: input.ID, Members: match.Players, MaxPlayers: capacity}
	_, previous, roomExists, err := storage.stateSnapshot(request.ProjectID, "rooms", input.ID)
	if err != nil {
		return request, nil, err
	}
	if roomExists {
		var stored matchedRoomState
		if json.Unmarshal([]byte(previous), &stored) != nil || stored.ID != input.ID || stored.MatchID != input.ID {
			return request, nil, ErrModelConflict
		}
		if stored.Closed {
			return request, nil, ErrRoomClosed
		}
		if !slices.Equal(stored.Members, match.Players) || stored.MaxPlayers < len(stored.Members) || stored.MaxPlayers > 64 {
			return request, nil, ErrModelConflict
		}
		room = stored
	}
	payload, err := json.Marshal(map[string]any{"id": input.ID, "room": room, "created": !roomExists})
	if err != nil {
		return request, nil, err
	}
	request.Payload = payload
	next, err := json.Marshal(room)
	if err != nil {
		return request, nil, err
	}
	return request, func(db sqliteExecutor) error {
		tx, ok := db.(*sql.Tx)
		if !ok {
			return ErrInvalidWorkerRequest
		}
		// Obtain the write lock before rechecking the match, tickets, sessions,
		// access rules and room snapshot in the same transaction.
		result, err := tx.Exec(`UPDATE plugin_state SET value_json=value_json WHERE project_id=? AND namespace='matchmaking.matches' AND state_key=? AND value_json=?`, request.ProjectID, input.ID, rawMatch)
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
		now := time.Now().UnixMilli()
		for i, player := range match.Players {
			ticketID := match.TicketIDs[i]
			var raw string
			if err := tx.QueryRow(`SELECT value_json FROM plugin_state WHERE project_id=? AND namespace='matchmaking' AND state_key=?`, request.ProjectID, ticketID).Scan(&raw); err != nil {
				return err
			}
			var ticket map[string]any
			if json.Unmarshal([]byte(raw), &ticket) != nil || ticket["id"] != ticketID || ticket["playerId"] != player ||
				ticket["matchId"] != input.ID || ticket["status"] != "assigned" || ticket["pluginVersion"] != match.PluginVersion || ticket["scope"] != match.Scope {
				return ErrModelConflict
			}
			digest := ""
			if player == actor.ID {
				digest = request.userSessionDigest
			}
			if err := authorizeMatchmakingMember(tx, request.ProjectID, player, digest, match.PluginVersion, "matchmaking.player.queue", ticketID, now); err != nil {
				return err
			}
			allowed, err := accessRuleAllowsIn(tx, request.ProjectID, "user:"+player, "rooms", request.Version, request.Operation, request.Operation, input.ID)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrActorDenied
			}
		}
		if roomExists {
			// A retry must not overwrite a newer close, removal or result.
			result, err := tx.Exec(`UPDATE plugin_state SET value_json=value_json WHERE project_id=? AND namespace='rooms' AND state_key=? AND value_json=?`, request.ProjectID, input.ID, previous)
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
		return compareAndSwapPluginState(tx, request.ProjectID, "rooms", input.ID, "", false, string(next))
	}, nil
}
