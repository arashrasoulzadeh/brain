package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"

	"brain/internal/project"
)

type ownerWriteReceipt struct {
	Table  string `json:"table"`
	Record struct {
		ID      string `json:"id"`
		Version string `json:"_brain_version"`
	} `json:"record"`
}

// WritePublished executes one owner mutation. The trusted adapter must
// authorize the original actor, operation and table before invoking it and
// supply a current broker check; the check runs at admission and commit.
// The stored response never contains record fields or ownership values.
func (s *Store) WritePublished(ctx context.Context, command Command, authorize func() error) (json.RawMessage, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || authorize == nil || command.digest == "" {
		return nil, ErrScopeRequired
	}
	if command.Kind != "records.insert" && command.Kind != "records.update" && command.Kind != "records.delete" {
		return nil, ErrScopeRequired
	}
	ns, err := Names(caller.ProjectID)
	if err != nil {
		return nil, err
	}
	if _, err := ownerIdentity(ns, caller.ActorID); err != nil {
		return nil, err
	}
	if err := authorize(); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = s.WithinProject(ctx, false, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := Inspect(ctx, tx, ns, command.Table)
		if err != nil {
			return err
		}
		policy, err := storedReadExposure(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		if policy.Mode != "owner" || policy.Writes == nil {
			return ErrScopeRequired
		}
		statement, err := BuildOwnerMutation(ns, table, policy, caller.ActorID, command)
		if err != nil {
			return err
		}
		_, fingerprint, err := registeredFingerprint(ctx, tx, ns, table.Name)
		if err != nil {
			return err
		}
		// Invalidate old retry receipts if the reviewed schema or exposure
		// changes; never execute the same retry key under a new policy.
		sum := sha256.Sum256([]byte(command.digest + ":" + fingerprint + ":" + exposureDigest(policy)))
		saved, err := ReplayWrite(ctx, tx, ns, caller.ActorID, "published."+command.Kind, table.Name, command.IdempotencyKey, hex.EncodeToString(sum[:]), func() (json.RawMessage, error) {
			rows, err := ExecuteRows(ctx, tx, statement, 1)
			if err != nil {
				return nil, err
			}
			if len(rows) != 1 {
				return nil, ErrConflict
			}
			return json.Marshal(map[string]interface{}{"table": table.Name, "record": rows[0]})
		})
		if err != nil {
			return err
		}
		var receipt ownerWriteReceipt
		if json.Unmarshal(saved, &receipt) != nil || receipt.Table != table.Name || !uuidPattern.MatchString(receipt.Record.ID) {
			return ErrIdempotency
		}
		if version, err := strconv.ParseInt(receipt.Record.Version, 10, 64); err != nil || version < 1 {
			return ErrIdempotency
		}
		// A replay of an insert/update must still pass current row visibility.
		// A successful delete can replay its own minimal historical receipt.
		if command.Kind != "records.delete" {
			target, err := qualifiedRelation(ns, table.Name)
			if err != nil {
				return err
			}
			var visible bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+target+" WHERE id=$1)", receipt.Record.ID).Scan(&visible); err != nil {
				return err
			}
			if !visible {
				return ErrConflict
			}
		}
		result, err = json.Marshal(receipt)
		return err
	}, authorize)
	if err != nil {
		return nil, err
	}
	return result, nil
}
