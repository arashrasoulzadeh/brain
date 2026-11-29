package plugin

import "time"

const defaultMatchmakingTicketTTL = 60 * time.Second

// Old owned tickets predate expiresAt. Use their original creation time and
// the original 60-second default, never extend their lifetime on a read.
const matchmakingDeadlineSQL = "COALESCE(json_extract(value_json,'$.expiresAt'),json_extract(value_json,'$.createdAt')+60000,9223372036854775807)"

func matchmakingTicketTTL(request WorkerRequest) (time.Duration, error) {
	if request.HostContext == nil {
		return 0, ErrInvalidWorkerRequest
	}
	value, configured := request.HostContext.Config["ticketTtlSeconds"]
	if !configured {
		return defaultMatchmakingTicketTTL, nil
	}
	var seconds float64
	switch value := value.(type) {
	case int:
		seconds = float64(value)
	case float64:
		seconds = value
	default:
		return 0, ErrInvalidConfig
	}
	if seconds < 1 || seconds > 3600 || float64(int(seconds)) != seconds {
		return 0, ErrInvalidConfig
	}
	return time.Duration(seconds) * time.Second, nil
}

func storedMatchmakingDeadline(state map[string]any) (int64, error) {
	value, exists := state["expiresAt"]
	if !exists {
		value = state["createdAt"]
	}
	number, ok := value.(float64)
	if !ok || number <= 0 || number > 9007199254740991-60000 || float64(int64(number)) != number {
		return 0, ErrModelSchema
	}
	deadline := int64(number)
	if !exists {
		deadline += defaultMatchmakingTicketTTL.Milliseconds()
	}
	return deadline, nil
}

// SQLite serializes the conditional INSERT as one write. Different ticket IDs
// for the same project user cannot bypass the active-ticket quota by racing.
func insertActiveMatchmakingTicket(db sqliteExecutor, project, key, owner, encoded string, now int64) error {
	result, err := db.Exec(`INSERT INTO plugin_state(project_id,namespace,state_key,value_json)
		SELECT ?,'matchmaking',?,? WHERE NOT EXISTS (
			SELECT 1 FROM plugin_state WHERE project_id=? AND namespace='matchmaking'
			AND json_extract(value_json,'$.playerId')=?
			AND json_extract(value_json,'$.status')='queued'
			AND `+matchmakingDeadlineSQL+`>?
		) ON CONFLICT(project_id,namespace,state_key) DO NOTHING`, project, key, encoded, project, owner, now)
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
