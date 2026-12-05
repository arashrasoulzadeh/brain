package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"brain/internal/project"
)

type ProjectSessionAccount struct {
	Username  string `json:"username"`
	Suspended bool   `json:"suspended"`
}

type ProjectAccessSession struct {
	Digest      string `json:"digest"`
	Username    string `json:"username"`
	ExpiresAtMS int64  `json:"expires_at_ms"`
	Revoked     bool   `json:"revoked"`
}

type ProjectSessionSeed struct {
	Accounts []ProjectSessionAccount `json:"accounts"`
	Sessions []ProjectAccessSession   `json:"sessions"`
}

type ProjectSessionSeedResult struct {
	Accounts int    `json:"accounts"`
	Sessions int    `json:"sessions"`
	SHA256   string `json:"sha256"`
	Reused   bool   `json:"reused"`
}

func canonicalProjectSessionSeed(input ProjectSessionSeed) (ProjectSessionSeed, string, error) {
	if len(input.Accounts) > 4096 || len(input.Sessions) > 4096 {
		return ProjectSessionSeed{}, "", ErrSnapshotConflict
	}
	seed := ProjectSessionSeed{Accounts: append([]ProjectSessionAccount{}, input.Accounts...), Sessions: append([]ProjectAccessSession{}, input.Sessions...)}
	sort.Slice(seed.Accounts, func(i, j int) bool { return seed.Accounts[i].Username < seed.Accounts[j].Username })
	sort.Slice(seed.Sessions, func(i, j int) bool { return seed.Sessions[i].Digest < seed.Sessions[j].Digest })
	accounts := map[string]bool{}
	for _, account := range seed.Accounts {
		if !validSessionUsername(account.Username) || accounts[account.Username] {
			return ProjectSessionSeed{}, "", ErrSnapshotConflict
		}
		accounts[account.Username] = true
	}
	for i, session := range seed.Sessions {
		if !validCredentialHex(session.Digest, 32) || !accounts[session.Username] || session.ExpiresAtMS <= 0 ||
			(i > 0 && seed.Sessions[i-1].Digest == session.Digest) {
			return ProjectSessionSeed{}, "", ErrSnapshotConflict
		}
	}
	encoded, err := json.Marshal(seed)
	if err != nil {
		return ProjectSessionSeed{}, "", err
	}
	digest := sha256.Sum256(encoded)
	return seed, hex.EncodeToString(digest[:]), nil
}

func readSessionSeed(ctx context.Context, tx *sql.Tx, accounts, sessions string) (ProjectSessionSeed, error) {
	var result ProjectSessionSeed
	rows, err := tx.QueryContext(ctx, "SELECT username,suspended FROM "+accounts+" ORDER BY username LIMIT 4097")
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var row ProjectSessionAccount
		if err := rows.Scan(&row.Username, &row.Suspended); err != nil {
			return result, err
		}
		result.Accounts = append(result.Accounts, row)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}
	rows, err = tx.QueryContext(ctx, "SELECT digest,username,expires_at_ms,revoked FROM "+sessions+" ORDER BY digest LIMIT 4097")
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var row ProjectAccessSession
		if err := rows.Scan(&row.Digest, &row.Username, &row.ExpiresAtMS, &row.Revoked); err != nil {
			return result, err
		}
		result.Sessions = append(result.Sessions, row)
	}
	return result, rows.Err()
}

// SeedProjectSessionAuthority imports an explicitly reviewed frozen snapshot.
// Initialization and marker commit together. A repeated seed compares the
// actual destination, so it cannot restore revoked or changed authority.
func (s *Store) SeedProjectSessionAuthority(ctx context.Context, expected ProjectPolicySnapshot, input ProjectSessionSeed, authorize func(ProjectPolicySnapshot) error) (ProjectSessionSeedResult, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || !strings.HasPrefix(caller.ActorID, "operator:") || len(caller.ActorID) == len("operator:") || authorize == nil {
		return ProjectSessionSeedResult{}, ErrScopeRequired
	}
	input, digest, err := canonicalProjectSessionSeed(input)
	if err != nil {
		return ProjectSessionSeedResult{}, err
	}
	result := ProjectSessionSeedResult{Accounts: len(input.Accounts), Sessions: len(input.Sessions), SHA256: digest}
	err = s.WithinProjectPolicy(ctx, expected, authorize, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		return withSessionActor(ctx, tx, func() error {
			seed, err := sessionAuthorityLock(ctx, tx, ns, true)
			if err != nil {
				return err
			}
			accounts, err := qualifiedRelation(ns, "_brain_session_accounts")
			if err != nil {
				return err
			}
			sessions, err := qualifiedRelation(ns, "_brain_access_sessions")
			if err != nil {
				return err
			}
			var previous string
			err = tx.QueryRowContext(ctx, "SELECT source_digest FROM "+seed+" WHERE singleton").Scan(&previous)
			if err == nil {
				if previous != digest {
					return ErrSnapshotConflict
				}
				result.Reused = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			actual, err := readSessionSeed(ctx, tx, accounts, sessions)
			if err != nil {
				return err
			}
			if !result.Reused {
				if len(actual.Accounts) != 0 || len(actual.Sessions) != 0 {
					return ErrSnapshotConflict
				}
				for _, account := range input.Accounts {
					if _, err := tx.ExecContext(ctx, "INSERT INTO "+accounts+" (username,suspended) VALUES ($1,$2)", account.Username, account.Suspended); err != nil {
						return err
					}
				}
				for _, session := range input.Sessions {
					if _, err := tx.ExecContext(ctx, "INSERT INTO "+sessions+" (digest,username,expires_at_ms,revoked) VALUES ($1,$2,$3,$4)", session.Digest, session.Username, session.ExpiresAtMS, session.Revoked); err != nil {
						return err
					}
				}
				actual, err = readSessionSeed(ctx, tx, accounts, sessions)
				if err != nil {
					return err
				}
			}
			actual, actualDigest, err := canonicalProjectSessionSeed(actual)
			if err != nil || actualDigest != digest || !slices.Equal(actual.Accounts, input.Accounts) || !slices.Equal(actual.Sessions, input.Sessions) {
				return ErrSnapshotConflict
			}
			if result.Reused {
				return nil
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO "+seed+" (source_digest) VALUES ($1)", digest)
			return err
		})
	})
	if err != nil {
		return ProjectSessionSeedResult{}, err
	}
	return result, nil
}
