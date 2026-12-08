package plugin

import "time"

const (
	defaultMatchmakingTicketTTL        = 60 * time.Second
	defaultMatchmakingMaxActiveTickets = 10000
	maxMatchmakingActiveTickets        = 100000
	defaultMatchmakingRetention        = 24 * time.Hour
	minMatchmakingRetentionSeconds     = 60
	maxMatchmakingRetentionSeconds     = 30 * 24 * 3600
)

// Old owned tickets predate expiresAt. Use their original creation time and
// the original 60-second default, never extend their lifetime on a read.
const matchmakingDeadlineSQL = "COALESCE(json_extract(value_json,'$.expiresAt'),json_extract(value_json,'$.createdAt')+60000,9223372036854775807)"

func matchmakingConfigInt(request WorkerRequest, key string, fallback, minVal, maxVal int) (int, error) {
	if request.HostContext == nil {
		return fallback, nil
	}
	value, configured := request.HostContext.Config[key]
	if !configured {
		return fallback, nil
	}
	var number float64
	switch v := value.(type) {
	case int:
		number = float64(v)
	case float64:
		number = v
	default:
		return 0, ErrInvalidConfig
	}
	if number < float64(minVal) || number > float64(maxVal) || float64(int(number)) != number {
		return 0, ErrInvalidConfig
	}
	return int(number), nil
}

func matchmakingTicketTTL(request WorkerRequest) (time.Duration, error) {
	if request.HostContext == nil {
		return 0, ErrInvalidWorkerRequest
	}
	seconds, err := matchmakingConfigInt(request, "ticketTtlSeconds", int(defaultMatchmakingTicketTTL/time.Second), 1, 3600)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds) * time.Second, nil
}

func matchmakingMaxActiveTickets(request WorkerRequest) (int, error) {
	return matchmakingConfigInt(request, "maxActiveTickets", defaultMatchmakingMaxActiveTickets, 1, maxMatchmakingActiveTickets)
}

func matchmakingRetention(request WorkerRequest) (time.Duration, error) {
	seconds, err := matchmakingConfigInt(request, "retentionSeconds", int(defaultMatchmakingRetention/time.Second), minMatchmakingRetentionSeconds, maxMatchmakingRetentionSeconds)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds) * time.Second, nil
}

// pruneExpiredMatchmakingTickets removes expired queued tickets and terminal
// tickets whose retention window has elapsed so project storage remains bounded.
func pruneExpiredMatchmakingTickets(db sqliteExecutor, project string, now int64, retention time.Duration) error {
	cutoff := now - retention.Milliseconds()
	if cutoff <= 0 {
		return nil
	}
	_, err := db.Exec(`DELETE FROM plugin_state
		WHERE project_id=? AND namespace='matchmaking'
		AND (
			(json_extract(value_json,'$.status')='queued' AND `+matchmakingDeadlineSQL+`<=?)
			OR (json_extract(value_json,'$.status') IN ('cancelled','assigned') AND COALESCE(json_extract(value_json,'$.updatedAt'),json_extract(value_json,'$.expiresAt'),json_extract(value_json,'$.createdAt'),9223372036854775807)<=?)
		)`, project, cutoff, cutoff)
	return err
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
// for the same project user cannot bypass the per-player quota or project-wide
// active queue capacity by racing.
func insertActiveMatchmakingTicket(db sqliteExecutor, project, key, owner, encoded string, now int64, maxActive int) error {
	result, err := db.Exec(`INSERT INTO plugin_state(project_id,namespace,state_key,value_json)
		SELECT ?,'matchmaking',?,? WHERE NOT EXISTS (
			SELECT 1 FROM plugin_state WHERE project_id=? AND namespace='matchmaking'
			AND json_extract(value_json,'$.playerId')=?
			AND json_extract(value_json,'$.status')='queued'
			AND `+matchmakingDeadlineSQL+`>?
		) AND (
			SELECT COUNT(*) FROM plugin_state WHERE project_id=? AND namespace='matchmaking'
			AND json_extract(value_json,'$.status')='queued'
			AND `+matchmakingDeadlineSQL+`>?
		) < ? ON CONFLICT(project_id,namespace,state_key) DO NOTHING`, project, key, encoded, project, owner, now, project, now, maxActive)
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

// insertOperatorMatchmakingTicket enforces project-wide active queue capacity
// for operator-created matchmaking tickets as well.
func insertOperatorMatchmakingTicket(db sqliteExecutor, project, key, encoded string, now int64, maxActive int) error {
	result, err := db.Exec(`INSERT INTO plugin_state(project_id,namespace,state_key,value_json)
		SELECT ?,'matchmaking',?,? WHERE (
			SELECT COUNT(*) FROM plugin_state WHERE project_id=? AND namespace='matchmaking'
			AND json_extract(value_json,'$.status')='queued'
			AND `+matchmakingDeadlineSQL+`>?
		) < ? ON CONFLICT(project_id,namespace,state_key) DO NOTHING`, project, key, encoded, project, now, maxActive)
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
