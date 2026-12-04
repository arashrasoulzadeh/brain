package database

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

// ServerCredentialMetadata is non-secret management metadata. It deliberately
// excludes the bearer, digest, and scope. Generations remain lossless on JSON.
type ServerCredentialMetadata struct {
	ID         string    `json:"id"`
	Generation string    `json:"generation"`
	ExpiresAt  time.Time `json:"expires_at"`
	Status     string    `json:"status"`
}

type ServerCredentialInventoryPage struct {
	Credentials []ServerCredentialMetadata `json:"credentials"`
	Next        string                     `json:"next"`
	More        bool                       `json:"more"`
}

// ReviewServerCredentialInventory is available only to the trusted offline
// migration connection. It uses a fixed projection, never application rows
// or credential secrets, and returns at most one hundred entries.
func ReviewServerCredentialInventory(ctx context.Context, migration *sql.DB, projectID, after string, limit int) (ServerCredentialInventoryPage, error) {
	if (after != "" && !validCredentialHex(after, 16)) || limit < 1 || limit > 100 {
		return ServerCredentialInventoryPage{}, ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return ServerCredentialInventoryPage{}, err
	}
	defer tx.Rollback()
	table, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return ServerCredentialInventoryPage{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,generation,expires_at,CASE WHEN revoked THEN 'revoked' WHEN expires_at<=pg_catalog.statement_timestamp() THEN 'expired' ELSE 'active' END FROM "+table+" WHERE id COLLATE \"C\">$1 ORDER BY id COLLATE \"C\" LIMIT $2", after, limit+1)
	if err != nil {
		return ServerCredentialInventoryPage{}, ErrUnavailable
	}
	defer rows.Close()
	page := ServerCredentialInventoryPage{Credentials: make([]ServerCredentialMetadata, 0, limit), Next: after}
	for rows.Next() {
		var item ServerCredentialMetadata
		var generation int64
		if err := rows.Scan(&item.ID, &generation, &item.ExpiresAt, &item.Status); err != nil {
			return ServerCredentialInventoryPage{}, ErrUnavailable
		}
		if len(page.Credentials) == limit {
			page.More = true
			break
		}
		item.Generation = strconv.FormatInt(generation, 10)
		item.ExpiresAt = item.ExpiresAt.UTC()
		page.Credentials = append(page.Credentials, item)
		page.Next = item.ID
	}
	if err := rows.Err(); err != nil {
		return ServerCredentialInventoryPage{}, ErrUnavailable
	}
	if err := rows.Close(); err != nil {
		return ServerCredentialInventoryPage{}, ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return ServerCredentialInventoryPage{}, ErrUnavailable
	}
	return page, nil
}
