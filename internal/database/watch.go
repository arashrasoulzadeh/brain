package database

import (
	"context"
	"database/sql"

	"brain/internal/project"
)

// WatchScope is host-only reviewed publication identity. A migration always
// invalidates an older watch, including a migration with unchanged DDL.
type WatchScope struct {
	Revision    int64
	Fingerprint string
	Mode        string
}

// WithPublishedWatch verifies current native RLS and scoped capture under
// the authenticated user and holds the table/migration lock through the
// bounded host callback. No record data is returned by this primitive.
func (s *Store) WithPublishedWatch(ctx context.Context, tableName string, authorize func() error, work func(context.Context, WatchScope) error) error {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || authorize == nil || work == nil {
		return ErrScopeRequired
	}
	ns, err := Names(caller.ProjectID)
	if err != nil {
		return err
	}
	isPublic := caller.ActorID == "public"
	if !isPublic {
		if _, err := ownerIdentity(ns, caller.ActorID); err != nil {
			return ErrScopeRequired
		}
	}
	if err := authorize(); err != nil {
		return err
	}
	return s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := Inspect(ctx, tx, ns, tableName)
		if err != nil {
			return err
		}
		policy, err := storedReadExposure(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		if isPublic {
			if policy.Mode != "public" {
				return ErrScopeRequired
			}
		} else if policy.Mode != "owner" && policy.Mode != "authenticated" {
			return ErrScopeRequired
		}
		if _, err := PublishedRelation(table, policy); err != nil {
			return err
		}
		budget, err := qualifiedRelation(ns, "_brain_outbox_budget")
		if err != nil {
			return err
		}
		var enabled bool
		if err := tx.QueryRowContext(ctx, "SELECT enabled FROM "+budget+" WHERE singleton").Scan(&enabled); err != nil || !enabled {
			return ErrUnavailable
		}
		var scoped bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (
SELECT 1 FROM pg_catalog.pg_trigger tr JOIN pg_catalog.pg_class c ON c.oid=tr.tgrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_proc fn ON fn.oid=tr.tgfoid
WHERE n.nspname=$1 AND c.relname=$2 AND tr.tgname='_brain_capture'
AND tr.tgenabled IN ('O','A') AND fn.pronamespace=n.oid AND fn.proname='_brain_capture_scoped_v1')`, ns.Schema, tableName).Scan(&scoped)
		if err != nil || !scoped {
			return ErrSchemaDrift
		}
		revision, fingerprint, err := registeredFingerprint(ctx, tx, ns, tableName)
		if err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		return work(ctx, WatchScope{Revision: revision, Fingerprint: fingerprint, Mode: policy.Mode})
	}, authorize)
}

// WatchMatchesChange compares an already verified leased event with a watch
// opened against the same publication version. Both ownership transfer
// audiences receive invalidations, but neither learns the other's identity.
func WatchMatchesChange(projectID, principal string, scope WatchScope, event ChangeLease) bool {
	if !event.Scoped || event.ScopeRevision != scope.Revision || event.Fingerprint != scope.Fingerprint ||
		!validFingerprint(scope.Fingerprint) || (scope.Mode != "public" && scope.Mode != "owner" && scope.Mode != "authenticated") {
		return false
	}
	if (event.Operation != "INSERT") != (event.OldScope != nil) || (event.Operation != "DELETE") != (event.NewScope != nil) {
		return false
	}
	switch event.Operation {
	case "INSERT", "UPDATE", "DELETE":
	default:
		return false
	}
	match := false
	for _, side := range []*ChangeScope{event.OldScope, event.NewScope} {
		if side == nil || side.Mode == "private" {
			continue
		}
		if side.Mode != scope.Mode {
			return false
		}
		match = match || ChangeScopeMatches(projectID, principal, side)
	}
	return match
}
