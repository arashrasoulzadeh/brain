package plugin

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"
)

const matchedGameNamespace = "games.tic-tac-toe"

// Game rules and their public projection belong to the Games worker. This
// envelope binds its proposed state to the admitted room and storage revision.
type matchedGameRecord struct {
	ProjectID     string              `json:"projectId"`
	RoomID        string              `json:"roomId"`
	PluginVersion string              `json:"pluginVersion"`
	Players       []string            `json:"players"`
	Revision      int64               `json:"revision"`
	Game          json.RawMessage     `json:"game"`
	History       *matchedGameHistory `json:"history,omitempty"`
}

// Revision is the expected revision before the command, matching PvP replay.
type matchedGameMove struct {
	Revision int64  `json:"revision"`
	PlayerID string `json:"playerId"`
	Cell     int    `json:"cell"`
}

type matchedGameHistory struct {
	FromRevision int64             `json:"fromRevision"`
	Moves        []matchedGameMove `json:"moves"`
}

func isMatchedGame(request WorkerRequest) bool {
	if request.PluginID != "games" {
		return false
	}
	switch request.Operation {
	case "games.player.start", "games.player.move", "games.player.snapshot", "games.player.connect", "games.player.watch":
		return true
	default:
		return false
	}
}

func (r *Registry) matchedGameDependenciesAvailableLocked(project string, manifest Manifest) bool {
	rooms, arena := 0, 0
	for _, dependency := range manifest.OptionalDependencies {
		if !r.invocationDependencyAvailableLocked(project, dependency) {
			continue
		}
		if strings.HasPrefix(dependency, "rooms@") {
			rooms++
		}
		if strings.HasPrefix(dependency, "arena@") {
			arena++
		}
	}
	return rooms == 1 && arena == 1
}

func decodeMatchedGame(raw []byte, project, room, version string, players []string) (matchedGameRecord, error) {
	var record matchedGameRecord
	var body map[string]any
	if len(raw) > 8192 || json.Unmarshal(raw, &record) != nil ||
		record.ProjectID != project || record.RoomID != room || record.PluginVersion != version ||
		!slices.Equal(record.Players, players) || record.Revision < 0 ||
		json.Unmarshal(record.Game, &body) != nil || body == nil {
		return record, ErrInvalidWorkerRequest
	}
	return record, nil
}

// History is derived from admitted requests, not from worker-provided metadata.
// Older snapshots without a log have an explicit baseline; never invent moves.
func restoreMatchedGameHistory(record matchedGameRecord) (*matchedGameHistory, error) {
	if record.History == nil {
		return &matchedGameHistory{FromRevision: record.Revision, Moves: []matchedGameMove{}}, nil
	}
	history := record.History
	if history.FromRevision < 0 || history.FromRevision > record.Revision ||
		history.Moves == nil || len(history.Moves) > 9 || int64(len(history.Moves)) != record.Revision-history.FromRevision {
		return nil, ErrInvalidWorkerRequest
	}
	for i, move := range history.Moves {
		if move.Revision != history.FromRevision+int64(i) || !slices.Contains(record.Players, move.PlayerID) || move.Cell < 0 || move.Cell > 8 {
			return nil, ErrInvalidWorkerRequest
		}
	}
	return &matchedGameHistory{FromRevision: history.FromRevision, Moves: slices.Clone(history.Moves)}, nil
}

func (p legacyStoragePlanner) prepareMatchedGame(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	if p.storage == nil {
		return request, nil, ErrStoredResourceMissing
	}
	actor := invocationActor(request.accessPrincipal)
	if request.httpRoute == nil || request.userSessionDigest == "" || actor.Kind != "user" || !actor.Authenticated {
		return request, nil, ErrActorDenied
	}
	var input struct {
		RoomID           string          `json:"roomId"`
		Cell             json.RawMessage `json:"cell"`
		ExpectedRevision *int64          `json:"expectedRevision"`
	}
	if json.Unmarshal(request.Payload, &input) != nil || !isValidProjectID(input.RoomID) ||
		len(input.RoomID) > 128 || request.httpRoute.Params["roomId"] != input.RoomID {
		return request, nil, ErrInvalidWorkerRequest
	}
	room, rawRoom, err := loadMatchedArenaRoom(p.storage, request.ProjectID, input.RoomID)
	if err != nil {
		return request, nil, err
	}
	if !slices.Contains(room.Members, actor.ID) {
		return request, nil, ErrStoredResourceMissing
	}
	if room.Closed {
		return request, nil, ErrRoomClosed
	}
	if len(room.Members) != 2 {
		return request, nil, ErrModelConflict
	}
	_, rawArena, arenaExists, err := p.storage.stateSnapshot(request.ProjectID, "arena", input.RoomID)
	if err != nil {
		return request, nil, err
	}
	if !arenaExists {
		return request, nil, ErrStoredResourceMissing
	}
	var arena struct {
		GameMode string   `json:"gameMode"`
		MatchID  string   `json:"matchId"`
		State    string   `json:"state"`
		Players  []string `json:"players"`
	}
	if json.Unmarshal([]byte(rawArena), &arena) != nil || arena.MatchID != input.RoomID ||
		!slices.Equal(arena.Players, room.Members) || (arena.GameMode != "" && arena.GameMode != "tic-tac-toe") {
		return request, nil, ErrModelConflict
	}
	_, previous, exists, err := p.storage.stateSnapshot(request.ProjectID, matchedGameNamespace, input.RoomID)
	if err != nil {
		return request, nil, err
	}
	start := request.Operation == "games.player.start"
	move := request.Operation == "games.player.move"
	if !exists && !start {
		return request, nil, ErrStoredResourceMissing
	}
	if (move || !exists) && arena.State != "active" {
		return request, nil, ErrModelConflict
	}
	var stored matchedGameRecord
	var snapshot any
	var revision int64
	if exists {
		stored, err = decodeMatchedGame([]byte(previous), request.ProjectID, input.RoomID, request.Version, room.Members)
		if err != nil {
			return request, nil, err
		}
		snapshot, revision = json.RawMessage(previous), stored.Revision
	}
	history, err := restoreMatchedGameHistory(stored)
	if err != nil {
		return request, nil, err
	}
	if move {
		var prior struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(stored.Game, &prior) != nil || prior.Status != "active" {
			return request, nil, ErrModelConflict
		}
		if input.ExpectedRevision == nil || *input.ExpectedRevision != revision || revision >= 9007199254740991 {
			return request, nil, ErrModelConflict
		}
		revision++
	}
	payload := map[string]any{"roomId": input.RoomID, "players": room.Members, "_brainGame": snapshot}
	if move {
		payload["cell"], payload["expectedRevision"] = input.Cell, input.ExpectedRevision
	}
	request.Payload, err = json.Marshal(payload)
	if err != nil {
		return request, nil, err
	}
	return request, func(response *WorkerResponse, deliveries []observationDelivery) error {
		next, err := decodeMatchedGame(response.Payload, request.ProjectID, input.RoomID, request.Version, room.Members)
		if err != nil || next.Revision != revision {
			return ErrInvalidWorkerRequest
		}
		if exists && !move {
			var before, after any
			if json.Unmarshal(stored.Game, &before) != nil || json.Unmarshal(next.Game, &after) != nil || !reflect.DeepEqual(before, after) {
				return ErrInvalidWorkerRequest
			}
		}
		arenaNext, err := matchedGameArenaEffect(rawArena, next, arena.State, move, !exists)
		if err != nil {
			return err
		}
		if err := validateMatchedGameCompletionObservation(next, move, response.Observations); err != nil {
			return err
		}
		// The host owns the committed command history. Even a worker response
		// containing a different log cannot replace the admitted prefix.
		next.History = &matchedGameHistory{FromRevision: history.FromRevision, Moves: slices.Clone(history.Moves)}
		if move {
			var cell *float64
			if json.Unmarshal(input.Cell, &cell) != nil || cell == nil || *cell < 0 || *cell > 8 ||
				*cell != float64(int(*cell)) || len(next.History.Moves) >= 9 {
				return ErrInvalidWorkerRequest
			}
			next.History.Moves = append(next.History.Moves, matchedGameMove{Revision: revision - 1, PlayerID: actor.ID, Cell: int(*cell)})
		}
		encoded, err := json.Marshal(next)
		if err != nil {
			return err
		}
		tx, err := p.storage.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fenceArenaSnapshot(tx, request.ProjectID, "rooms", input.RoomID, rawRoom); err != nil {
			return err
		}
		if err := fenceArenaSnapshot(tx, request.ProjectID, "arena", input.RoomID, rawArena); err != nil {
			return err
		}
		if err := authorizeGameCaller(tx, request, actor.ID, input.RoomID); err != nil {
			return err
		}
		if exists && !move {
			err = fenceArenaSnapshot(tx, request.ProjectID, matchedGameNamespace, input.RoomID, previous)
		} else {
			err = compareAndSwapPluginState(tx, request.ProjectID, matchedGameNamespace, input.RoomID, previous, exists, string(encoded))
		}
		if err != nil {
			return err
		}
		if arenaNext != nil {
			if err := compareAndSwapPluginState(tx, request.ProjectID, "arena", input.RoomID, rawArena, true, string(arenaNext)); err != nil {
				return err
			}
		}
		for _, delivery := range deliveries {
			if err := enqueueSQLiteObservation(tx, delivery, time.Now()); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if request.Operation == "games.player.connect" {
			// Admission only acknowledges the fenced read; it is not a
			// substitute for a fresh authorized snapshot or move.
			response.Payload = []byte(`{"admitted":true}`)
		} else {
			response.Payload = encoded
		}
		return nil
	}, nil
}

// The worker may publish exactly one completion intent for the terminal move.
// Validate its fields against the already validated proposed game record.
func validateMatchedGameCompletionObservation(record matchedGameRecord, move bool, intents []ObservationIntent) error {
	var outcome struct {
		Status string `json:"status"`
		Draw   bool   `json:"draw"`
	}
	if err := json.Unmarshal(record.Game, &outcome); err != nil {
		return ErrInvalidWorkerRequest
	}
	if !move || outcome.Status != "finished" {
		if len(intents) != 0 {
			return ErrInvalidWorkerRequest
		}
		return nil
	}
	if len(intents) != 1 || intents[0].Event != "finished" {
		return ErrInvalidWorkerRequest
	}
	if _, err := decodeObservationFields(intents[0].Payload); err != nil {
		return err
	}
	var fields map[string]any
	if err := json.Unmarshal(intents[0].Payload, &fields); err != nil {
		return ErrInvalidWorkerRequest
	}
	winnerCount := float64(1)
	if outcome.Draw {
		winnerCount = 0
	}
	expected := map[string]any{"roomId": record.RoomID, "revision": float64(record.Revision), "winnerCount": winnerCount, "draw": outcome.Draw}
	if !reflect.DeepEqual(fields, expected) {
		return ErrInvalidWorkerRequest
	}
	return nil
}

func authorizeGameCaller(tx *sql.Tx, request WorkerRequest, player, room string) error {
	if err := authorizeLivePlayer(tx, request.ProjectID, player, request.userSessionDigest, time.Now().UnixMilli()); err != nil {
		return err
	}
	allowed, err := accessRuleAllowsIn(tx, request.ProjectID, "user:"+player, "games", request.Version, request.Operation, "games.play", room)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrActorDenied
	}
	return nil
}

// matchedGameArenaEffect validates only the generic completion envelope. The
// Games worker owns board rules, winner determination and draw detection.
func matchedGameArenaEffect(rawArena string, record matchedGameRecord, arenaState string, move, creating bool) ([]byte, error) {
	var outcome struct {
		Status   string  `json:"status"`
		WinnerID *string `json:"winnerId"`
		Draw     *bool   `json:"draw"`
	}
	if json.Unmarshal(record.Game, &outcome) != nil || outcome.Draw == nil {
		return nil, ErrInvalidWorkerRequest
	}
	switch outcome.Status {
	case "active":
		if outcome.WinnerID != nil || *outcome.Draw {
			return nil, ErrInvalidWorkerRequest
		}
	case "finished":
		if (*outcome.Draw && outcome.WinnerID != nil) || (!*outcome.Draw && (outcome.WinnerID == nil || !slices.Contains(record.Players, *outcome.WinnerID))) {
			return nil, ErrInvalidWorkerRequest
		}
		if creating {
			return nil, ErrInvalidWorkerRequest
		}
	default:
		return nil, ErrInvalidWorkerRequest
	}
	if !move && !creating {
		return nil, nil
	}
	if arenaState != "active" {
		return nil, ErrModelConflict
	}
	var state map[string]any
	if json.Unmarshal([]byte(rawArena), &state) != nil || state == nil {
		return nil, ErrModelSchema
	}
	state["gameMode"] = "tic-tac-toe"
	if outcome.Status == "finished" {
		winners := []string{}
		if outcome.WinnerID != nil {
			winners = append(winners, *outcome.WinnerID)
		}
		result := map[string]any{"winnerIds": winners, "completedAt": time.Now().UTC().Format(time.RFC3339Nano)}
		if *outcome.Draw {
			result["draw"] = true
		}
		state["state"], state["result"] = "finished", result
	}
	return json.Marshal(state)
}
