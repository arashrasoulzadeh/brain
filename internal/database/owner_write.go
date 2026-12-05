package database

import (
	"strconv"
	"strings"
)

// OwnerWriteExposure is an optional, explicitly reviewed extension of owner
// reads. It never permits a client to select a record ID or assign ownership.
type OwnerWriteExposure struct {
	AllowInsert   bool     `json:"allow_insert,omitempty"`
	InsertColumns []string `json:"insert_columns,omitempty"`
	UpdateColumns []string `json:"update_columns,omitempty"`
	AllowDelete   bool     `json:"allow_delete,omitempty"`
}

func validateOwnerWrites(table Table, policy ReadExposure) error {
	writes := policy.Writes
	if writes == nil {
		return nil
	}
	if policy.Mode != "owner" || (!writes.AllowInsert && len(writes.InsertColumns) != 0) ||
		(!writes.AllowInsert && len(writes.UpdateColumns) == 0 && !writes.AllowDelete) {
		return ErrQuery
	}
	if _, err := allowedIdentifier(VersionColumn, policy.ReadColumns); err != nil {
		return err
	}
	if writes.AllowInsert && !table.Column(policy.OwnerColumn).Insertable {
		return ErrQuery
	}
	check := func(columns, allowed []string) error {
		seen := map[string]bool{}
		for _, column := range columns {
			if column == policy.OwnerColumn || column == "id" || strings.HasPrefix(column, "_brain_") || seen[column] {
				return ErrQuery
			}
			if _, err := allowedIdentifier(column, allowed); err != nil {
				return err
			}
			seen[column] = true
		}
		return nil
	}
	native := table.Relation()
	if err := check(writes.InsertColumns, native.InsertColumns); err != nil {
		return err
	}
	return check(writes.UpdateColumns, native.UpdateColumns)
}

func ownerIdentity(ns Namespace, actor string) (string, error) {
	identity, ok := strings.CutPrefix(actor, "user:")
	projectID, username, split := strings.Cut(identity, ":")
	names, err := Names(projectID)
	if !ok || !split || err != nil || ns != names || len(username) > 128 {
		return "", ErrScopeRequired
	}
	if _, err := Names(username); err != nil {
		return "", ErrScopeRequired
	}
	return identity, nil
}

// BuildOwnerMutation accepts a decoded command and a trusted host principal.
// PostgreSQL RLS enforces the same owner predicate on existing/new rows.
// Only the primary key and version are returned, never arbitrary fields.
func BuildOwnerMutation(ns Namespace, table Table, policy ReadExposure, actor string, command Command) (Statement, error) {
	identity, err := ownerIdentity(ns, actor)
	if err != nil {
		return Statement{}, err
	}
	if command.Table != table.Name || command.digest == "" || policy.Writes == nil {
		return Statement{}, ErrQuery
	}
	if err := validateReadExposure(table, policy); err != nil {
		return Statement{}, err
	}
	writes := policy.Writes
	relation := table.Relation()
	var allowed []string
	switch command.Kind {
	case "records.insert":
		if !writes.AllowInsert {
			return Statement{}, ErrScopeRequired
		}
		allowed = writes.InsertColumns
	case "records.update":
		if len(writes.UpdateColumns) == 0 {
			return Statement{}, ErrScopeRequired
		}
		allowed = writes.UpdateColumns
	case "records.delete":
		if !writes.AllowDelete {
			return Statement{}, ErrScopeRequired
		}
		version, _ := strconv.ParseInt(command.Version, 10, 64)
		return BuildDelete(ns, relation, command.ID, version)
	default:
		return Statement{}, ErrScopeRequired
	}
	fields := make(map[string]interface{}, len(command.Fields)+1)
	for name, value := range command.Fields {
		if _, err := allowedIdentifier(name, allowed); err != nil {
			return Statement{}, err
		}
		normalized, err := NormalizeValue(table.Column(name), value)
		if err != nil {
			return Statement{}, err
		}
		fields[name] = normalized
	}
	if command.Kind == "records.insert" {
		fields[policy.OwnerColumn] = identity
		relation.InsertColumns = append(append([]string(nil), allowed...), policy.OwnerColumn)
		return BuildInsert(ns, relation, fields)
	}
	relation.UpdateColumns = allowed
	version, _ := strconv.ParseInt(command.Version, 10, 64)
	return BuildUpdate(ns, relation, command.ID, version, fields)
}

func ownerWritePolicies(target, runtime, usingCondition, checkCondition string, writes *OwnerWriteExposure) []string {
	if writes == nil {
		return nil
	}
	var plan []string
	if writes.AllowInsert {
		plan = append(plan, "CREATE POLICY _brain_published_insert ON "+target+" FOR INSERT TO "+runtime+" WITH CHECK ("+checkCondition+")")
	}
	if len(writes.UpdateColumns) != 0 {
		plan = append(plan, "CREATE POLICY _brain_published_update ON "+target+" FOR UPDATE TO "+runtime+" USING ("+usingCondition+") WITH CHECK ("+checkCondition+")")
	}
	if writes.AllowDelete {
		plan = append(plan, "CREATE POLICY _brain_published_delete ON "+target+" FOR DELETE TO "+runtime+" USING ("+usingCondition+")")
	}
	return plan
}
