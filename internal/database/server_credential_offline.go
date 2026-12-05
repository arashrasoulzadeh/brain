package database

import (
	"context"
	"database/sql"
	"errors"
)

// RevokeOfflineServerCredential is a migration-owner emergency operation.
// The reviewed generation is mandatory to avoid revoking a replacement
// credential after a stale confirmation. The exclusive project lock
// serializes revocation with live credential effects and schema changes.
// The lifecycle audit trigger records the transition in this transaction.
func RevokeOfflineServerCredential(ctx context.Context, migration *sql.DB, projectID, credentialID string, expectedGeneration int64) error {
	if !validCredentialHex(credentialID, 16) || expectedGeneration < 1 {
		return ErrServerCredential
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	table, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return err
	}
	// The owner SELECT policy permits inspecting the reviewed metadata,
	// not any caller-provided SQL. Never return the stored digest or scope.
	var generation int64
	var revoked bool
	err = tx.QueryRowContext(ctx, "SELECT generation,revoked FROM "+table+" WHERE id=$1", credentialID).Scan(&generation, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrServerCredential
	}
	if err != nil {
		return ErrUnavailable
	}
	if generation != expectedGeneration {
		return ErrServerCredential
	}
	if !revoked {
		result, err := tx.ExecContext(ctx, "UPDATE "+table+" SET revoked=true WHERE id=$1 AND generation=$2 AND NOT revoked", credentialID, expectedGeneration)
		if err != nil {
			return ErrUnavailable
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return ErrServerCredential
		}
	}
	// Repeating the same confirmed generation after commit is harmless.
	if err := tx.Commit(); err != nil {
		return ErrUnavailable
	}
	return nil
}
