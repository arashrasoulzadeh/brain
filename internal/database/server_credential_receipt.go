package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// ReplayServerCredentialWrite authorizes the entire host-compiled write
// footprint before looking up a receipt or executing an effect. The receipt
// key is stable across rotations, but its digest binds the generation, the
// canonical scope and the actual request. A rotated credential must not
// replay an old response or silently repeat an already committed effect.
// This is a host-only primitive; work must use the supplied transaction and
// independent broker authorization must cover the actual request digest.
func (s *Store) ReplayServerCredentialWrite(ctx context.Context, binding ServerCredentialBinding, operations []ServerCredentialGrant, key, digest string, work func(context.Context, *sql.Tx, Namespace) (json.RawMessage, error), guard func() error) (json.RawMessage, error) {
	if work == nil || guard == nil {
		return nil, ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return nil, ErrServerCredential
	}
	if !keyPattern.MatchString(key) || !validCredentialHex(digest, 32) {
		return nil, ErrIdempotency
	}
	scope, err := MergeServerCredentialFootprints(operations)
	if err != nil {
		return nil, err
	}
	write := false
	for _, grant := range scope {
		if grant.Operation != "read" {
			write = true
			break
		}
	}
	if !write {
		return nil, ErrServerCredential
	}
	receiptDigest, err := serverCredentialReceiptDigest(binding, scope, digest)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = s.WithinServerCredentialScope(ctx, binding, scope, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		var err error
		result, err = ReplayWrite(ctx, tx, ns, ServerCredentialPrincipal, "credential.write.v1", binding.ID, key, receiptDigest, func() (json.RawMessage, error) {
			return work(ctx, tx, ns)
		})
		return err
	}, guard)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func serverCredentialReceiptDigest(binding ServerCredentialBinding, scope []ServerCredentialGrant, digest string) (string, error) {
	encoded, err := json.Marshal(struct {
		Generation int64
		Digest     string
		Scope      []ServerCredentialGrant
	}{binding.Generation, digest, scope})
	if err != nil {
		return "", ErrIdempotency
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// ReplayCompiledServerCredentialWrite binds the normalized command and the
// reviewed schema to the same transaction as credential authorization and the
// receipt. The trusted broker must authorize the exact command independently.
// Work may execute only the compiled statement and return its bounded result;
// existing row policies still apply. No plugin or client receives SQL.
func (s *Store) ReplayCompiledServerCredentialWrite(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, work func(context.Context, *sql.Tx, Namespace, Statement) (json.RawMessage, error), guard func() error) (json.RawMessage, error) {
	return s.replayCompiledServerCredentialWrite(ctx, binding, kind, payload, work, guard, false)
}

func (s *Store) replayCompiledServerCredentialWrite(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, work func(context.Context, *sql.Tx, Namespace, Statement) (json.RawMessage, error), guard func() error, requirePublication bool) (json.RawMessage, error) {
	if work == nil || guard == nil {
		return nil, ErrScopeRequired
	}
	if !validServerCredentialBinding(ctx, binding) {
		return nil, ErrServerCredential
	}
	command, err := decodeServerCredentialCommand(kind, payload)
	if err != nil {
		return nil, err
	}
	if !command.IsWrite() {
		return nil, ErrServerCredential
	}
	var result json.RawMessage
	err = s.withinCompiledServerCredentialCommand(ctx, binding, command, func(ctx context.Context, tx *sql.Tx, ns Namespace, statement Statement, grant ServerCredentialGrant, table Table) error {
		if requirePublication {
			// A stored receipt is not permission to return a result after
			// publication is withdrawn. Check the reviewed policy before
			// consulting the journal, not only when executing a new effect.
			policy, err := storedReadExposure(ctx, tx, ns, table)
			if err != nil {
				return err
			}
			if policy.Mode != "private" || !slices.Contains(policy.ServerWrites, grant.Operation) {
				return ErrServerCredential
			}
		}
		version, fingerprint, err := registeredFingerprint(ctx, tx, ns, command.Table)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(struct {
			Kind        string
			Digest      string
			Version     int64
			Fingerprint string
		}{kind, command.digest, version, fingerprint})
		if err != nil {
			return ErrIdempotency
		}
		sum := sha256.Sum256(encoded)
		scope, err := MergeServerCredentialFootprints([]ServerCredentialGrant{grant})
		if err != nil {
			return err
		}
		receiptDigest, err := serverCredentialReceiptDigest(binding, scope, hex.EncodeToString(sum[:]))
		if err != nil {
			return err
		}
		result, err = ReplayWrite(ctx, tx, ns, ServerCredentialPrincipal, "credential.write.v1", binding.ID, command.IdempotencyKey, receiptDigest, func() (json.RawMessage, error) {
			return work(ctx, tx, ns, statement)
		})
		return err
	}, guard)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// WriteCompiledServerCredentialCommand executes only the compiled mutation,
// and persists the minimal record receipt in the same fenced transaction.
// It does not bypass row policies or independent host authorization.
func (s *Store) WriteCompiledServerCredentialCommand(ctx context.Context, binding ServerCredentialBinding, kind string, payload []byte, guard func() error) (json.RawMessage, error) {
	payload = append([]byte(nil), payload...)
	command, err := decodeServerCredentialCommand(kind, payload)
	if err != nil {
		return nil, err
	}
	return s.replayCompiledServerCredentialWrite(ctx, binding, kind, payload, func(ctx context.Context, tx *sql.Tx, _ Namespace, statement Statement) (json.RawMessage, error) {
		rows, err := ExecuteRows(ctx, tx, statement, 1)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, ErrConflict
		}
		// The compiler restricts mutation RETURNING to id and version.
		return json.Marshal(map[string]interface{}{"table": command.Table, "record": rows[0]})
	}, guard, true)
}
