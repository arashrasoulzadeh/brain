package database

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ReadExposure is owner-reviewed, versioned schema metadata. It grants no
// broker permission and is not accepted from application query payloads.
type ReadExposure struct {
	Mode          string                 `json:"mode"`
	ServerReads   bool                   `json:"server_reads,omitempty"`
	ServerWrites  []string               `json:"server_writes,omitempty"`
	OwnerColumn   string                 `json:"owner_column,omitempty"`
	ReadColumns   []string               `json:"read_columns,omitempty"`
	FilterColumns []string               `json:"filter_columns,omitempty"`
	SortColumns   []string               `json:"sort_columns,omitempty"`
	Writes        *OwnerWriteExposure    `json:"writes,omitempty"`
	Relationships []RelationshipExposure `json:"relationships,omitempty"`
}

// PublishedRelation intersects explicit exposure with actual catalog access.
// Hidden columns cannot be used for filtering, sorting, or cursor generation.
func PublishedRelation(table Table, policy ReadExposure) (Relation, error) {
	switch policy.Mode {
	case "public", "authenticated":
		if policy.OwnerColumn != "" {
			return Relation{}, ErrQuery
		}
	case "owner":
		owner := table.Column(policy.OwnerColumn)
		if _, err := schemaObjectName(policy.OwnerColumn); err != nil || owner.Type != "string" || owner.Nullable {
			return Relation{}, ErrQuery
		}
	default:
		return Relation{}, ErrQuery
	}
	native := table.Relation().Relation
	read := map[string]bool{}
	for _, column := range policy.ReadColumns {
		if read[column] {
			return Relation{}, ErrQuery
		}
		if _, err := allowedIdentifier(column, native.ReadColumns); err != nil {
			return Relation{}, err
		}
		read[column] = true
	}
	if len(policy.ReadColumns) > 128 || !read[native.PrimaryKey] {
		return Relation{}, ErrQuery
	}
	check := func(columns, allowed []string) error {
		seen := map[string]bool{}
		for _, column := range columns {
			if !read[column] || seen[column] {
				return ErrQuery
			}
			if _, err := allowedIdentifier(column, allowed); err != nil {
				return err
			}
			seen[column] = true
		}
		return nil
	}
	if err := check(policy.FilterColumns, native.FilterColumns); err != nil {
		return Relation{}, err
	}
	if err := check(policy.SortColumns, native.SortColumns); err != nil {
		return Relation{}, err
	}
	return Relation{Name: table.Name, PrimaryKey: native.PrimaryKey, ReadColumns: append([]string(nil), policy.ReadColumns...), FilterColumns: append([]string(nil), policy.FilterColumns...), SortColumns: append([]string(nil), policy.SortColumns...)}, nil
}

func validateReadExposure(table Table, policy ReadExposure) error {
	if policy.Mode == "private" {
		if policy.Writes != nil || policy.OwnerColumn != "" || len(policy.ReadColumns)+len(policy.FilterColumns)+len(policy.SortColumns)+len(policy.Relationships) != 0 {
			return ErrQuery
		}
		return validateServerWriteExposure(policy.ServerWrites)
	}
	if policy.ServerReads || len(policy.ServerWrites) != 0 {
		return ErrQuery // Server-only publication must remain private to application actors.
	}
	if _, err := PublishedRelation(table, policy); err != nil {
		return err
	}
	if err := validateOwnerWrites(table, policy); err != nil {
		return err
	}
	return validateRelationshipExposures(table, policy)
}

func exposureDigest(policy ReadExposure) string {
	encoded, _ := json.Marshal(policy) // Only strings and string slices.
	sum := sha256.Sum256(encoded)
	return "brain.read-exposure.sha256:" + hex.EncodeToString(sum[:])
}

// ReadExposurePlan creates reviewed read and optional owner-write policies. Owner values are the full
// trusted auth user ID (project:account), not a client-provided principal.
// Only the offline owner may execute this plan.
func ReadExposurePlan(ns Namespace, table Table, policy ReadExposure) ([]string, error) {
	if err := validateReadExposure(table, policy); err != nil {
		return nil, err
	}
	if _, err := schemaObjectName(table.Name); err != nil {
		return nil, err
	}
	target, err := qualifiedRelation(ns, table.Name)
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(ns.Runtime)
	if err != nil {
		return nil, err
	}
	plan := []string{
		"DROP POLICY IF EXISTS _brain_server_read ON " + target,
		"DROP POLICY IF EXISTS _brain_server_write_select ON " + target,
		"DROP POLICY IF EXISTS _brain_server_insert ON " + target,
		"DROP POLICY IF EXISTS _brain_server_update ON " + target,
		"DROP POLICY IF EXISTS _brain_server_delete ON " + target,
		"DROP POLICY IF EXISTS _brain_published_read ON " + target,
		"DROP POLICY IF EXISTS _brain_published_insert ON " + target,
		"DROP POLICY IF EXISTS _brain_published_update ON " + target,
		"DROP POLICY IF EXISTS _brain_published_delete ON " + target,
		"DROP POLICY IF EXISTS _brain_operator ON " + target,
		"CREATE POLICY _brain_operator ON " + target + " TO " + runtime + ` USING (pg_catalog.current_setting('brain.actor_id',true) LIKE 'operator:%') WITH CHECK (pg_catalog.current_setting('brain.actor_id',true) LIKE 'operator:%')`,
	}
	if policy.Mode == "private" {
		if policy.ServerReads {
			credentials, err := qualifiedRelation(ns, "_brain_server_credentials")
			if err != nil {
				return nil, err
			}
			// The host installs these transaction-local bindings only after
			// checking the exact compiled columns under the durable row lock.
			condition := "pg_catalog.current_setting('brain.actor_id',true)='" + ServerCredentialPrincipal + "'" +
				" AND pg_catalog.current_setting('brain.server_read_table',true)='" + table.Name + "'" +
				" AND EXISTS (SELECT 1 FROM " + credentials + " AS credential WHERE credential.id=pg_catalog.current_setting('brain.server_read_id',true)" +
				" AND credential.generation::text=pg_catalog.current_setting('brain.server_read_generation',true)" +
				" AND NOT credential.revoked AND credential.expires_at>pg_catalog.clock_timestamp()" +
				" AND credential.scope @> '[{\"database\":\"database\",\"table\":\"" + table.Name + "\",\"operation\":\"read\"}]'::jsonb)"
			plan = append(plan, "CREATE POLICY _brain_server_read ON "+target+" FOR SELECT TO "+runtime+" USING ("+condition+")",
				"COMMENT ON POLICY _brain_server_read ON "+target+" IS '"+exposureDigest(policy)+"'")
		}
		writes, err := serverWriteExposurePlan(ns, table.Name, target, runtime, policy)
		if err != nil {
			return nil, err
		}
		return append(plan, writes...), nil
	}
	const actor = "pg_catalog.current_setting('brain.actor_id',true)"
	const prefix = "('user:' || pg_catalog.current_setting('brain.project_id',true) || ':')"
	condition := actor + " = 'public'"
	if policy.Mode != "public" {
		condition = "pg_catalog.starts_with(" + actor + "," + prefix + ") AND pg_catalog.length(" + actor + ") > pg_catalog.length(" + prefix + ")"
	}
	if policy.Mode == "owner" {
		owner, _ := QuoteIdentifier(policy.OwnerColumn)
		condition += " AND " + owner + ` COLLATE pg_catalog."C" = pg_catalog.substr(` + actor + `,6) COLLATE pg_catalog."C"`
	}
	plan = append(plan,
		"CREATE POLICY _brain_published_read ON "+target+" FOR SELECT TO "+runtime+" USING ("+condition+")",
		"COMMENT ON POLICY _brain_published_read ON "+target+" IS '"+exposureDigest(policy)+"'",
	)
	writeCheck, err := ownerWriteCheckCondition(ns, condition, policy)
	if err != nil {
		return nil, err
	}
	return append(plan, ownerWritePolicies(target, runtime, condition, writeCheck, policy.Writes)...), nil
}
