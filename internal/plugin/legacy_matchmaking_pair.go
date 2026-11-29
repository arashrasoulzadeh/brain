package plugin

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type matchmakingCandidate struct {
	ID  string `json:"id"`
	Raw string `json:"raw"`
}

func isMatchmakingPair(request WorkerRequest) bool {
	return request.PluginID == "matchmaking" && request.Operation == "matchmaking.player.match"
}

func matchmakingPairSize(request WorkerRequest) (int, error) {
	if request.HostContext == nil {
		return 0, ErrInvalidWorkerRequest
	}
	value, configured := request.HostContext.Config["matchSize"]
	if !configured {
		return 2, nil
	}
	var size float64
	switch value := value.(type) {
	case int:
		size = float64(value)
	case float64:
		size = value
	default:
		return 0, ErrInvalidConfig
	}
	if size < 2 || size > 64 || float64(int(size)) != size {
		return 0, ErrInvalidConfig
	}
	return int(size), nil
}

// Read only the oldest eligible ticket per player in the exact version and
// scope. The worker receives IDs, not other players' identities or snapshots.
func matchmakingCandidates(db sqliteExecutor, project, scope, version string, size int, now int64) ([]matchmakingCandidate, error) {
	const query = `SELECT COALESCE(json_group_array(json_object('id',state_key,'raw',value_json)),'[]')
		FROM (
			SELECT state_key,value_json FROM (
				SELECT state_key,value_json,ROW_NUMBER() OVER (
					PARTITION BY json_extract(value_json,'$.playerId')
					ORDER BY json_extract(value_json,'$.createdAt'),state_key
				) AS rank
				FROM plugin_state WHERE project_id=? AND namespace='matchmaking'
				AND json_extract(value_json,'$.status')='queued'
				AND json_extract(value_json,'$.scope')=?
				AND json_extract(value_json,'$.pluginVersion')=?
				AND json_type(value_json,'$.createdAt')='integer'
				AND json_type(value_json,'$.playerId')='text'
				AND substr(json_extract(value_json,'$.playerId'),1,length(?))=?
				AND ` + matchmakingDeadlineSQL + `>?
			) WHERE rank=1 ORDER BY json_extract(value_json,'$.createdAt'),state_key LIMIT ?
		)`
	var raw string
	prefix := project + ":"
	if err := db.QueryRow(query, project, scope, version, prefix, prefix, now, size).Scan(&raw); err != nil {
		return nil, err
	}
	var candidates []matchmakingCandidate
	if err := json.Unmarshal([]byte(raw), &candidates); err != nil {
		return nil, err
	}
	return candidates, nil
}

func (p legacyStoragePlanner) prepareMatchmakingPair(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	if p.storage == nil {
		return request, nil, ErrStoredResourceMissing
	}
	size, err := matchmakingPairSize(request)
	if err != nil {
		return request, nil, err
	}
	// Reuse the status planner's owned-ticket and expiry checks.
	statusRequest := request
	statusRequest.Operation = "matchmaking.player.status"
	prepared, _, err := prepareLegacyStorageEffect(p.storage, statusRequest)
	if err != nil {
		return request, nil, err
	}
	var input struct {
		ID     string         `json:"id"`
		Ticket map[string]any `json:"ticket"`
	}
	if err := json.Unmarshal(prepared.Payload, &input); err != nil {
		return request, nil, err
	}
	scope, ok := input.Ticket["scope"].(string)
	if !ok || len(scope) > 128 || !isValidProjectID(scope) {
		return request, nil, ErrModelSchema
	}
	var candidates []matchmakingCandidate
	ids := make([]string, 0, size)
	if input.Ticket["status"] == "queued" && input.Ticket["pluginVersion"] == request.Version {
		candidates, err = matchmakingCandidates(p.storage.db, request.ProjectID, scope, request.Version, size, time.Now().UnixMilli())
		if err != nil {
			return request, nil, err
		}
		for _, candidate := range candidates {
			if len(candidate.ID) > 128 || !isValidProjectID(candidate.ID) {
				return request, nil, ErrModelSchema
			}
			ids = append(ids, candidate.ID)
		}
	}
	expected := []string{}
	if len(ids) == size && slices.Contains(ids, input.ID) {
		expected = ids
	}
	request.Payload, err = json.Marshal(map[string]any{"id": input.ID, "ticket": input.Ticket, "candidates": ids, "matchSize": size})
	if err != nil {
		return request, nil, err
	}
	return request, func(response *WorkerResponse, deliveries []observationDelivery) error {
		var decision struct {
			TicketIDs []string `json:"ticketIds"`
		}
		if err := json.Unmarshal(response.Payload, &decision); err != nil || decision.TicketIDs == nil || !slices.Equal(decision.TicketIDs, expected) {
			return ErrInvalidWorkerRequest
		}
		if len(expected) > 0 {
			matchID, err := p.commitMatchmakingPair(request, scope, input.ID, size, candidates, deliveries)
			if err != nil {
				return err
			}
			input.Ticket["status"], input.Ticket["matchId"] = "assigned", matchID
		} else if len(deliveries) != 0 || len(response.Observations) != 0 {
			return ErrInvalidWorkerRequest
		}
		// The worker's internal intent and candidate IDs are never public.
		view := map[string]any{"id": input.ID, "scope": scope, "status": input.Ticket["status"], "expiresAt": input.Ticket["expiresAt"]}
		if matchID, ok := input.Ticket["matchId"].(string); ok {
			view["matchId"] = matchID
		}
		response.Payload, err = json.Marshal(view)
		return err
	}, nil
}

// Acquire SQLite's write lock before re-reading the FIFO group. Both tickets
// (or all configured group members), the match record and outbox commit as one
// transaction. A competing cancel, expiry, or older insertion invalidates it.
func (p legacyStoragePlanner) commitMatchmakingPair(request WorkerRequest, scope, callerID string, size int, candidates []matchmakingCandidate, deliveries []observationDelivery) (string, error) {
	revision, err := newModelRevision()
	if err != nil {
		return "", err
	}
	matchID := "match-" + revision
	tx, err := p.storage.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE plugin_state SET value_json=value_json WHERE project_id=? AND namespace='matchmaking' AND state_key=?`, request.ProjectID, callerID); err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	current, err := matchmakingCandidates(tx, request.ProjectID, scope, request.Version, size, now)
	if err != nil {
		return "", err
	}
	if !slices.Equal(current, candidates) {
		return "", ErrModelConflict
	}
	if request.userSessionDigest == "" {
		return "", ErrActorDenied
	}
	if err := authorizeMatchmakingMember(tx, request.ProjectID, invocationActor(request.accessPrincipal).ID, request.userSessionDigest, request.Version, "matchmaking.player.match", callerID, now); err != nil {
		return "", err
	}
	players := make([]string, 0, size)
	ticketIDs := make([]string, 0, size)
	for _, candidate := range candidates {
		var ticket map[string]any
		if err := json.Unmarshal([]byte(candidate.Raw), &ticket); err != nil {
			return "", err
		}
		owner, ok := ticket["playerId"].(string)
		deadline, err := storedMatchmakingDeadline(ticket)
		if err != nil || !ok || !strings.HasPrefix(owner, request.ProjectID+":") || !validAccessPrincipal("user:"+owner) ||
			ticket["id"] != candidate.ID || ticket["status"] != "queued" || ticket["scope"] != scope ||
			ticket["pluginVersion"] != request.Version || deadline <= now || slices.Contains(players, owner) {
			return "", ErrModelConflict
		}
		if err := authorizeMatchmakingMember(tx, request.ProjectID, owner, "", request.Version, "matchmaking.player.queue", candidate.ID, now); err != nil {
			return "", err
		}
		players = append(players, owner)
		ticketIDs = append(ticketIDs, candidate.ID)
		ticket["status"], ticket["matchId"], ticket["assignedAt"], ticket["expiresAt"] = "assigned", matchID, now, deadline
		next, err := json.Marshal(ticket)
		if err != nil {
			return "", err
		}
		if err := compareAndSwapPluginState(tx, request.ProjectID, "matchmaking", candidate.ID, candidate.Raw, true, string(next)); err != nil {
			return "", err
		}
	}
	match, err := json.Marshal(map[string]any{"id": matchID, "scope": scope, "pluginVersion": request.Version, "ticketIds": ticketIDs, "players": players, "createdAt": now})
	if err != nil {
		return "", err
	}
	if err := compareAndSwapPluginState(tx, request.ProjectID, "matchmaking.matches", matchID, "", false, string(match)); err != nil {
		return "", err
	}
	for _, delivery := range deliveries {
		if err := enqueueSQLiteObservation(tx, delivery, time.Now()); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return matchID, nil
}
