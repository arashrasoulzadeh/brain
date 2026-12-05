package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"brain/internal/project"
)

func readRawStoredExposure(ctx context.Context, tx *sql.Tx, ns Namespace, table Table) (ReadExposure, error) {
	registry, err := qualifiedRelation(ns, "_brain_schema_registry")
	if err != nil {
		return ReadExposure{}, err
	}
	var encoded []byte
	var suspended bool
	if err := tx.QueryRowContext(ctx, "SELECT read_exposure, exposure_suspended FROM "+registry+" WHERE table_name=$1", table.Name).Scan(&encoded, &suspended); err != nil || suspended || len(encoded) > 128*1024 {
		return ReadExposure{}, ErrSchemaDrift
	}
	var policy ReadExposure
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil || validateReadExposure(table, policy) != nil {
		return ReadExposure{}, ErrSchemaDrift
	}
	return policy, nil
}

func storedReadExposure(ctx context.Context, tx *sql.Tx, ns Namespace, table Table) (ReadExposure, error) {
	policy, err := readRawStoredExposure(ctx, tx, ns, table)
	if err != nil {
		return ReadExposure{}, err
	}
	if err := verifyReadExposurePolicy(ctx, tx, ns, table, policy); err != nil {
		return ReadExposure{}, err
	}
	return policy, nil
}

// Publishing must never coexist with unknown permissive row policies.
func checkExposurePolicyNames(ctx context.Context, tx *sql.Tx, ns Namespace, table string) error {
	var extra bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_policy p
JOIN pg_catalog.pg_class c ON c.oid=p.polrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND p.polname NOT IN ('_brain_operator','_brain_server_read','_brain_server_write_select','_brain_server_insert','_brain_server_update','_brain_server_delete','_brain_published_read','_brain_published_insert','_brain_published_update','_brain_published_delete'))`, ns.Schema, table).Scan(&extra)
	if err != nil || extra {
		return ErrSchemaDrift
	}
	return nil
}

func verifyReadExposurePolicy(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, policy ReadExposure) error {
	if err := checkExposurePolicyNames(ctx, tx, ns, table.Name); err != nil {
		return err
	}
	var total, read, insert, update, remove, server, serverSelect, serverInsert, serverUpdate, serverDelete int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE p.polname<>'_brain_operator'),
 count(*) FILTER (WHERE p.polname='_brain_server_read' AND p.polcmd='r'),
 count(*) FILTER (WHERE p.polname='_brain_server_write_select' AND p.polcmd='r'),
 count(*) FILTER (WHERE p.polname='_brain_server_insert' AND p.polcmd='a'),
 count(*) FILTER (WHERE p.polname='_brain_server_update' AND p.polcmd='w'),
 count(*) FILTER (WHERE p.polname='_brain_server_delete' AND p.polcmd='d'),
 count(*) FILTER (WHERE p.polname='_brain_published_read' AND p.polcmd='r'),
 count(*) FILTER (WHERE p.polname='_brain_published_insert' AND p.polcmd='a'),
 count(*) FILTER (WHERE p.polname='_brain_published_update' AND p.polcmd='w'),
 count(*) FILTER (WHERE p.polname='_brain_published_delete' AND p.polcmd='d')
 FROM pg_catalog.pg_policy p JOIN pg_catalog.pg_class c ON c.oid=p.polrelid
 JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=$1 AND c.relname=$2`, ns.Schema, table.Name).Scan(&total, &server, &serverSelect, &serverInsert, &serverUpdate, &serverDelete, &read, &insert, &update, &remove)
	if err != nil || total != server+serverSelect+serverInsert+serverUpdate+serverDelete+read+insert+update+remove {
		return ErrSchemaDrift
	}
	if policy.Mode == "private" {
		if read+insert+update+remove != 0 || (server == 1) != policy.ServerReads ||
			(serverSelect == 1) != (len(policy.ServerWrites) != 0) ||
			(serverInsert == 1) != slices.Contains(policy.ServerWrites, "insert") ||
			(serverUpdate == 1) != slices.Contains(policy.ServerWrites, "update") ||
			(serverDelete == 1) != slices.Contains(policy.ServerWrites, "delete") {
			return ErrSchemaDrift
		}
		if policy.ServerReads {
			var digest string
			err := tx.QueryRowContext(ctx, `SELECT COALESCE(pg_catalog.obj_description(p.oid,'pg_policy'),'')
FROM pg_catalog.pg_policy p JOIN pg_catalog.pg_class c ON c.oid=p.polrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND p.polname='_brain_server_read' AND p.polcmd='r'`, ns.Schema, table.Name).Scan(&digest)
			if err != nil || digest != exposureDigest(policy) {
				return ErrSchemaDrift
			}
		}
		if len(policy.ServerWrites) != 0 {
			// Disallow hidden unique keys, cascades and unreviewed trigger
			// effects until relationship-aware authorization is available.
			if err := verifyOwnerWriteSafety(ctx, tx, ns, table.Name); err != nil {
				return err
			}
			var matches int
			err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_catalog.pg_policy p
JOIN pg_catalog.pg_class c ON c.oid=p.polrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND p.polname IN ('_brain_server_write_select','_brain_server_insert','_brain_server_update','_brain_server_delete')
AND pg_catalog.obj_description(p.oid,'pg_policy')=$3`, ns.Schema, table.Name, exposureDigest(policy)).Scan(&matches)
			if err != nil || matches != len(policy.ServerWrites)+1 {
				return ErrSchemaDrift
			}
		}
		return nil
	}
	if server+serverSelect+serverInsert+serverUpdate+serverDelete != 0 {
		return ErrSchemaDrift
	}
	writes := policy.Writes
	if read != 1 || (insert == 1) != (writes != nil && writes.AllowInsert) ||
		(update == 1) != (writes != nil && len(writes.UpdateColumns) != 0) ||
		(remove == 1) != (writes != nil && writes.AllowDelete) {
		return ErrSchemaDrift
	}
	var digest string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(pg_catalog.obj_description(p.oid,'pg_policy'),'')
FROM pg_catalog.pg_policy p JOIN pg_catalog.pg_class c ON c.oid=p.polrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND p.polname='_brain_published_read' AND p.polcmd='r'`, ns.Schema, table.Name).Scan(&digest)
	if err != nil || digest != exposureDigest(policy) {
		return ErrSchemaDrift
	}
	if err := verifyRelationshipCatalog(ctx, tx, ns, table, policy); err != nil {
		return err
	}
	if policy.Writes != nil {
		return verifyOwnerWriteSafetyForPolicy(ctx, tx, ns, table, &policy)
	}
	return nil
}

// ReadPublished is a trusted host primitive for an already authenticated
// public or project user read. Both admission and commit must be authorized
// by the existing broker; application routes remain separately gated.
func (s *Store) ReadPublished(ctx context.Context, command Command, authorize func() error) (json.RawMessage, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || authorize == nil || command.digest == "" || (command.Kind != "records.get" && command.Kind != "records.list") {
		return nil, ErrScopeRequired
	}
	prefix := "user:" + caller.ProjectID + ":"
	user := strings.HasPrefix(caller.ActorID, prefix) && len(caller.ActorID) > len(prefix)
	if caller.ActorID != "public" && !user {
		return nil, ErrScopeRequired
	}
	if err := authorize(); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		table, err := Inspect(ctx, tx, ns, command.Table)
		if err != nil {
			return err
		}
		policy, err := storedReadExposure(ctx, tx, ns, table)
		if err != nil {
			return err
		}
		if (policy.Mode == "public" && caller.ActorID != "public") || ((policy.Mode == "authenticated" || policy.Mode == "owner") && !user) || policy.Mode == "private" {
			return ErrScopeRequired
		}
		relation, err := PublishedRelation(table, policy)
		if err != nil {
			return err
		}
		if command.Kind == "records.get" {
			// A get can always match the explicitly published primary key.
			relation.FilterColumns = []string{relation.PrimaryKey}
		}
		result, err = command.executeReadWithPolicy(ctx, tx, ns, table, relation, &policy)
		return err
	}, authorize)
	if err != nil {
		return nil, err
	}
	return result, nil
}
