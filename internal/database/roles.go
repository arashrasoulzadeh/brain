package database

import (
	"context"
	"database/sql"
)

// PostgreSQL 16 stores INHERIT and SET on each role membership. A NOINHERIT
// login alone is not sufficient to prevent privilege escalation. The host
// login may only assume isolated API roles, never owner or writer roles.
const safeHostRoleSQL = `host_role.rolcanlogin AND NOT (
host_role.rolsuper OR host_role.rolbypassrls OR host_role.rolcreaterole OR
host_role.rolcreatedb OR host_role.rolreplication OR host_role.rolinherit)
AND NOT pg_catalog.has_database_privilege(host_role.oid, pg_catalog.current_database(), 'CREATE')
AND NOT EXISTS (
 SELECT 1 FROM pg_catalog.pg_auth_members membership
 JOIN pg_catalog.pg_roles granted ON granted.oid=membership.roleid
 WHERE membership.member=host_role.oid AND (
  membership.admin_option OR membership.inherit_option OR NOT membership.set_option
  OR granted.rolname::text !~ '^api_[0-9a-f]{54}$'
  OR granted.rolcanlogin OR granted.rolsuper OR granted.rolbypassrls
  OR granted.rolcreaterole OR granted.rolcreatedb OR granted.rolreplication OR granted.rolinherit
  OR EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members parent WHERE parent.member=granted.oid)
 ))
AND NOT EXISTS (
 SELECT 1 FROM pg_catalog.pg_namespace schema
 WHERE schema.nspname::text !~ '^pg_(temp|toast_temp)_'
 AND (
  pg_catalog.has_schema_privilege(host_role.oid, schema.oid, 'CREATE')
  OR (schema.nspname::text ~ '^p_[0-9a-f]{54}$'
      AND pg_catalog.has_schema_privilege(host_role.oid, schema.oid, 'USAGE'))
 ))`

func validateRuntimeLogin(ctx context.Context, tx *sql.Tx, login string) error {
	var safe bool
	err := tx.QueryRowContext(ctx, "SELECT "+safeHostRoleSQL+
		" FROM pg_catalog.pg_roles host_role WHERE host_role.rolname=$1", login).Scan(&safe)
	if err != nil || !safe {
		return ErrUnsafeRole
	}
	return nil
}

// validateRuntimeScope checks the effective role, the original login, direct
// and inherited memberships, project schema ownership and cross-project
// schema grants. Run at admission and again before commit so a configuration
// drift detected during the transaction never returns an application result.
func validateRuntimeScope(ctx context.Context, tx *sql.Tx, namespace Namespace) error {
	var safe bool
	err := tx.QueryRowContext(ctx, "SELECT "+safeHostRoleSQL+`
AND NOT (api_role.rolcanlogin OR api_role.rolsuper OR api_role.rolbypassrls OR
 api_role.rolcreaterole OR api_role.rolcreatedb OR api_role.rolreplication OR api_role.rolinherit)
AND NOT (owner_role.rolcanlogin OR owner_role.rolsuper OR owner_role.rolbypassrls OR
 owner_role.rolcreaterole OR owner_role.rolcreatedb OR owner_role.rolreplication OR owner_role.rolinherit)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m
 WHERE m.member IN (api_role.oid, owner_role.oid))
AND EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m
 WHERE m.roleid=api_role.oid AND m.member=host_role.oid
 AND m.set_option AND NOT m.inherit_option AND NOT m.admin_option)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m
 WHERE m.roleid=api_role.oid AND m.member<>host_role.oid)
AND NOT pg_catalog.has_database_privilege(api_role.oid, pg_catalog.current_database(), 'CREATE')
AND ns.nspowner=owner_role.oid
AND pg_catalog.has_schema_privilege(api_role.oid, ns.oid, 'USAGE')
AND NOT EXISTS (
 SELECT 1 FROM pg_catalog.pg_namespace schema
 WHERE schema.nspname::text !~ '^pg_(temp|toast_temp)_'
 AND (
  pg_catalog.has_schema_privilege(api_role.oid, schema.oid, 'CREATE')
  OR (schema.oid<>ns.oid AND schema.nspname::text ~ '^p_[0-9a-f]{54}$'
      AND pg_catalog.has_schema_privilege(api_role.oid, schema.oid, 'USAGE'))
 ))
FROM pg_catalog.pg_roles host_role, pg_catalog.pg_roles api_role,
 pg_catalog.pg_roles owner_role, pg_catalog.pg_namespace ns
WHERE host_role.rolname=session_user AND api_role.rolname=$1
AND api_role.rolname=current_user AND owner_role.rolname=$2 AND ns.nspname=$3`,
		namespace.Runtime, namespace.Owner, namespace.Schema).Scan(&safe)
	if err != nil || !safe {
		return ErrUnsafeRole
	}
	return nil
}
