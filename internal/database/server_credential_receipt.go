package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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
	encoded, err := json.Marshal(struct {
		Generation int64
		Digest     string
		Scope      []ServerCredentialGrant
	}{binding.Generation, digest, scope})
	if err != nil {
		return nil, ErrIdempotency
	}
	sum := sha256.Sum256(encoded)
	var result json.RawMessage
	err = s.WithinServerCredentialScope(ctx, binding, scope, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		var err error
		result, err = ReplayWrite(ctx, tx, ns, ServerCredentialPrincipal, "credential.write.v1", binding.ID, key, hex.EncodeToString(sum[:]), func() (json.RawMessage, error) {
			return work(ctx, tx, ns)
		})
		return err
	}, guard)
	if err != nil {
		return nil, err
	}
	return result, nil
}
