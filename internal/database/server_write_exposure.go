package database

import (
	"slices"
	"strings"
)

func validateServerWriteExposure(operations []string) error {
	if len(operations) > 3 {
		return ErrQuery
	}
	seen := map[string]bool{}
	for _, operation := range operations {
		if (operation != "insert" && operation != "update" && operation != "delete") || seen[operation] {
			return ErrQuery
		}
		seen[operation] = true
	}
	return nil
}

func serverWriteExposurePlan(ns Namespace, name, target, runtime string, policy ReadExposure) ([]string, error) {
	if len(policy.ServerWrites) == 0 {
		return nil, nil
	}
	credentials, err := qualifiedRelation(ns, "_brain_server_credentials")
	if err != nil {
		return nil, err
	}
	var plan, conditions []string
	for _, operation := range []string{"insert", "update", "delete"} {
		if !slices.Contains(policy.ServerWrites, operation) {
			continue
		}
		condition := "pg_catalog.current_setting('brain.actor_id',true)='" + ServerCredentialPrincipal + "'" +
			" AND pg_catalog.current_setting('brain.server_read_table',true)='" + name + "'" +
			" AND pg_catalog.current_setting('brain.server_write_operation',true)='" + operation + "'" +
			" AND EXISTS (SELECT 1 FROM " + credentials + " AS credential WHERE credential.id=pg_catalog.current_setting('brain.server_read_id',true)" +
			" AND credential.generation::text=pg_catalog.current_setting('brain.server_read_generation',true)" +
			" AND NOT credential.revoked AND credential.expires_at>pg_catalog.clock_timestamp()" +
			" AND credential.scope @> '[{\"database\":\"database\",\"table\":\"" + name + "\",\"operation\":\"" + operation + "\"}]'::jsonb)"
		conditions = append(conditions, "("+condition+")")
		policyName := "_brain_server_" + operation
		statement := "CREATE POLICY " + policyName + " ON " + target + " FOR " + strings.ToUpper(operation) + " TO " + runtime
		switch operation {
		case "insert":
			statement += " WITH CHECK (" + condition + ")"
		case "update":
			statement += " USING (" + condition + ") WITH CHECK (" + condition + ")"
		case "delete":
			statement += " USING (" + condition + ")"
		}
		plan = append(plan, statement, "COMMENT ON POLICY "+policyName+" ON "+target+" IS '"+exposureDigest(policy)+"'")
	}
	// RETURNING and optimistic concurrency need SELECT for the same
	// operation, not a standing read grant. The host compiler returns
	// only id and version and never accepts raw SQL from a caller.
	plan = append(plan, "CREATE POLICY _brain_server_write_select ON "+target+" FOR SELECT TO "+runtime+" USING ("+strings.Join(conditions, " OR ")+")",
		"COMMENT ON POLICY _brain_server_write_select ON "+target+" IS '"+exposureDigest(policy)+"'")
	return plan, nil
}
