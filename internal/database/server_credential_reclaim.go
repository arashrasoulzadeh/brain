package database

import (
	"context"
	"database/sql"
)

// The offline schema owner may reclaim only receipts of permanently revoked
// credentials. The ordinary runtime never receives DELETE privileges, and
// credential IDs remain as tombstones. Existing deployments install these
// policies through the normal repeatable Provision operation.
func serverCredentialReceiptMaintenancePlan(ns Namespace) ([]string, error) {
	credentials, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return nil, err
	}
	journal, err := qualifiedRelation(ns, "_brain_idempotency")
	if err != nil {
		return nil, err
	}
	owner, err := QuoteIdentifier(ns.Owner)
	if err != nil {
		return nil, err
	}
	condition := "actor_id='" + ServerCredentialPrincipal + "' AND operation='credential.write.v1'" +
		" AND created_at<=pg_catalog.clock_timestamp()-interval '30 days'" +
		" AND EXISTS (SELECT 1 FROM " + credentials + " AS retired WHERE retired.id=resource AND retired.revoked)"
	return []string{
		"DROP POLICY IF EXISTS _brain_retired_receipt_select ON " + journal,
		"DROP POLICY IF EXISTS _brain_retired_receipt_delete ON " + journal,
		"CREATE POLICY _brain_retired_receipt_select ON " + journal + " FOR SELECT TO " + owner + " USING (" + condition + ")",
		"CREATE POLICY _brain_retired_receipt_delete ON " + journal + " FOR DELETE TO " + owner + " USING (" + condition + ")",
	}, nil
}

// ReclaimRevokedServerCredentialReceipts removes at most limit receipts that
// have been retained for thirty days and belong to permanently revoked
// credentials. Expiration alone is not sufficient. All generations of a
// live credential keep their replay history. This is offline maintenance,
// requiring the same separate connection as schema migration; the exclusive
// project lock serializes it against every platform transaction.
func ReclaimRevokedServerCredentialReceipts(ctx context.Context, migration *sql.DB, projectID string, limit int) (int64, error) {
	if limit < 1 || limit > 1000 {
		return 0, ErrQuery
	}
	tx, ns, err := beginSchemaWork(ctx, migration, projectID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	journal, err := qualifiedRelation(ns, "_brain_idempotency")
	if err != nil {
		return 0, err
	}
	credentials, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return 0, err
	}
	// The WHERE predicates are repeated independently of RLS so maintenance
	// remains narrow even if the owner reviews additional policies later.
	result, err := tx.ExecContext(ctx, "WITH candidates AS (SELECT j.ctid FROM "+journal+" AS j JOIN "+credentials+" AS c ON c.id=j.resource"+
		" WHERE j.actor_id=$1 AND j.operation='credential.write.v1' AND c.revoked AND j.created_at<=pg_catalog.clock_timestamp()-interval '30 days'"+
		" ORDER BY j.created_at,j.resource,j.retry_key LIMIT $2) DELETE FROM "+journal+" AS j USING candidates WHERE j.ctid=candidates.ctid", ServerCredentialPrincipal, limit)
	if err != nil {
		return 0, ErrUnavailable
	}
	count, err := result.RowsAffected()
	if err != nil || count > int64(limit) {
		return 0, ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}
