package plugin

import (
	"bytes"
	"encoding/json"
	"time"
)

// The worker owns league rules and ranking. This adapter only binds a bounded
// snapshot to the admitted project/resource, fences writes, and strips state
// from the public response.
const maxLeaderboardSnapshotBytes = 512 * 1024

func (p legacyStoragePlanner) prepareLeaderboardSnapshot(request WorkerRequest) (WorkerRequest, func(*WorkerResponse, []observationDelivery) error, error) {
	if p.storage == nil {
		return request, nil, ErrStoredResourceMissing
	}
	var input map[string]json.RawMessage
	if json.Unmarshal(request.Payload, &input) != nil || input == nil {
		return request, nil, ErrInvalidWorkerRequest
	}
	var id string
	if json.Unmarshal(input["leagueId"], &id) != nil || len(id) > 64 || !isValidProjectID(id) {
		return request, nil, ErrInvalidWorkerRequest
	}
	actor := invocationActor(request.accessPrincipal)
	create := request.Operation == "leaderboards.create"
	write := create || request.Operation == "leaderboards.score"
	user := request.Operation == "leaderboards.score" || request.Operation == "leaderboards.read"
	if !write && !user && request.Operation != "leaderboards.inspect" {
		return request, nil, ErrInvalidWorkerRequest
	}
	if user {
		if request.httpRoute == nil || request.httpRoute.Params["leagueId"] != id ||
			request.userSessionDigest == "" || actor.Kind != "user" || !actor.Authenticated {
			return request, nil, ErrActorDenied
		}
	} else if actor.Kind != "operator" || !actor.Authenticated {
		return request, nil, ErrActorDenied
	}
	// Reject caller-supplied state and identity, rather than forwarding them.
	for key, value := range input {
		switch {
		case key == "leagueId", create && key == "name", user && write && key == "score":
		case key == "projectId" || key == "project_id":
			var project string
			if json.Unmarshal(value, &project) != nil || project != request.ProjectID {
				return request, nil, ErrInvalidWorkerRequest
			}
			delete(input, key)
		default:
			return request, nil, ErrInvalidWorkerRequest
		}
	}
	_, previous, exists, err := p.storage.stateSnapshot(request.ProjectID, request.PluginID, id)
	if err != nil {
		return request, nil, err
	}
	if create && exists {
		return request, nil, ErrModelConflict
	}
	if !create && !exists {
		return request, nil, ErrStoredResourceMissing
	}
	if len(previous) > maxLeaderboardSnapshotBytes {
		return request, nil, ErrModelSchema
	}
	input["_brainLeague"] = json.RawMessage("null")
	if exists {
		input["_brainLeague"] = json.RawMessage(previous)
	}
	request.Payload, err = json.Marshal(input)
	if err != nil {
		return request, nil, err
	}
	return request, func(response *WorkerResponse, deliveries []observationDelivery) error {
		var envelope struct {
			State  json.RawMessage `json:"state"`
			Result json.RawMessage `json:"result"`
		}
		var result map[string]json.RawMessage
		if response == nil || len(response.Observations) != 0 || len(deliveries) != 0 ||
			json.Unmarshal(response.Payload, &envelope) != nil || len(envelope.Result) > 64*1024 ||
			json.Unmarshal(envelope.Result, &result) != nil || result == nil {
			return ErrInvalidWorkerRequest
		}
		var resultID string
		if json.Unmarshal(result["leagueId"], &resultID) != nil || resultID != id {
			return ErrInvalidWorkerRequest
		}
		if write {
			var scope struct {
				ProjectID string `json:"projectId"`
				LeagueID  string `json:"leagueId"`
			}
			if len(envelope.State) > maxLeaderboardSnapshotBytes ||
				json.Unmarshal(envelope.State, &scope) != nil ||
				scope.ProjectID != request.ProjectID || scope.LeagueID != id {
				return ErrInvalidWorkerRequest
			}
		} else if len(envelope.State) != 0 {
			return ErrInvalidWorkerRequest
		}

		tx, err := p.storage.db.BeginTx(request.executionContext(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if write {
			if err := compareAndSwapPluginState(tx, request.ProjectID, request.PluginID, id, previous, exists, string(envelope.State)); err != nil {
				return err
			}
		} else {
			var current string
			if err := tx.QueryRow("SELECT value_json FROM plugin_state WHERE project_id=? AND namespace=? AND state_key=?", request.ProjectID, request.PluginID, id).Scan(&current); err != nil {
				return err
			}
			if !bytes.Equal([]byte(current), []byte(previous)) {
				return ErrModelConflict
			}
		}
		if user {
			// Bind the exact admitted session, and repeat its resource policy
			// inside the same transaction as the committed snapshot.
			if err := authorizeLivePlayer(tx, request.ProjectID, actor.ID, request.userSessionDigest, time.Now().UnixMilli()); err != nil {
				return err
			}
			allowed, err := accessRuleAllowsIn(tx, request.ProjectID, request.accessPrincipal, request.PluginID, request.Version, request.Operation, request.Operation, id)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrActorDenied
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		response.Payload = envelope.Result
		return nil
	}, nil
}
