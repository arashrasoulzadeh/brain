package plugin

import (
	"database/sql"
	"strings"
)

// authorizeMatchmakingMember runs after the transaction acquires its write
// lock, so durable session/account mutations and access-rule changes cannot
// interleave with assignment. Peers need a live session, not the caller's token.
func authorizeMatchmakingMember(tx *sql.Tx, project, owner, digest, version, operation, ticketID string, now int64) error {
	if err := authorizeLivePlayer(tx, project, owner, digest, now); err != nil {
		return err
	}
	allowed, err := accessRuleAllowsIn(tx, project, "user:"+owner, "matchmaking", version, operation, operation, ticketID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrActorDenied
	}
	return nil
}

func authorizeLivePlayer(tx *sql.Tx, project, owner, digest string, now int64) error {
	username, ok := strings.CutPrefix(owner, project+":")
	if !ok || !authUsername(username) {
		return ErrActorDenied
	}
	var live bool
	if err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM plugin_state WHERE project_id=? AND namespace='auth.sessions'
		AND json_extract(value_json,'$.projectId')=?
		AND json_extract(value_json,'$.username')=?
		AND json_type(value_json,'$.expiresAt')='integer'
		AND json_extract(value_json,'$.expiresAt')>?
		AND (?='' OR state_key=?)
	)`, project, project, username, now, digest, digest).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrActorDenied
	}
	if !strings.HasPrefix(username, "guest-") {
		var active bool
		if err := tx.QueryRow(`SELECT EXISTS (
			SELECT 1 FROM plugin_state WHERE project_id=? AND namespace='auth.accounts' AND state_key=?
			AND json_extract(value_json,'$.username')=?
			AND json_extract(value_json,'$.userId')=?
			AND COALESCE(json_extract(value_json,'$.suspended'),0)=0
		)`, project, username, username, owner).Scan(&active); err != nil {
			return err
		}
		if !active {
			return ErrActorDenied
		}
	}
	return nil
}
