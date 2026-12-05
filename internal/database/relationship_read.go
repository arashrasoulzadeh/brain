package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"brain/internal/project"
)

// RelationshipFilter follows one named foreign key from a source record to
// the result table. It cannot supply join columns or SQL. Forward traverses
// the referencing row to its parent, reverse traverses parent to children.
type RelationshipFilter struct {
	SourceTable string `json:"source_table"`
	SourceID    string `json:"source_id"`
	Constraint  string `json:"constraint"`
	Direction   string `json:"direction"`
}

func (filter RelationshipFilter) valid(target string) bool {
	_, sourceErr := schemaObjectName(filter.SourceTable)
	_, targetErr := schemaObjectName(target)
	_, constraintErr := schemaObjectName(filter.Constraint)
	return sourceErr == nil && targetErr == nil && constraintErr == nil &&
		uuidPattern.MatchString(filter.SourceID) && (filter.Direction == "forward" || filter.Direction == "reverse")
}

type relatedSelect struct {
	source                       Relation
	sourceID                     string
	sourceColumns, targetColumns []string
}

func (r relatedSelect) condition(ns Namespace, target Relation, statement *Statement) (string, error) {
	source, err := qualifiedRelation(ns, r.source.Name)
	if err != nil || len(r.sourceColumns) == 0 || len(r.sourceColumns) != len(r.targetColumns) || len(r.sourceColumns) > 8 {
		return "", ErrQuery
	}
	id, err := allowedIdentifier(r.source.PrimaryKey, r.source.ReadColumns)
	if err != nil {
		return "", err
	}
	var from, to []string
	for i, name := range r.sourceColumns {
		left, err := allowedIdentifier(name, r.source.FilterColumns)
		if err != nil {
			return "", err
		}
		right, err := allowedIdentifier(r.targetColumns[i], target.FilterColumns)
		if err != nil {
			return "", err
		}
		from = append(from, "s."+left)
		to = append(to, right)
	}
	return "(" + strings.Join(to, ", ") + ") IN (SELECT " + strings.Join(from, ", ") + " FROM " + source + " AS s WHERE s." + id + " = " + statement.bind(r.sourceID) + "::uuid)", nil
}

// resolveRelationship discovers only a reviewed, validated, ordinary
// same-project foreign key. Both managed relations have already been locked
// and inspected by the caller. Composite columns preserve catalog order.
func resolveRelationship(ctx context.Context, tx *sql.Tx, ns Namespace, source, target Relation, filter RelationshipFilter) (*relatedSelect, error) {
	child, parent := source.Name, target.Name
	if filter.Direction == "reverse" {
		child, parent = parent, child
	}
	rows, err := tx.QueryContext(ctx, `SELECT ca.attname, pa.attname
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid=k.conrelid
JOIN pg_catalog.pg_class p ON p.oid=k.confrelid
JOIN pg_catalog.pg_namespace cn ON cn.oid=c.relnamespace
JOIN pg_catalog.pg_namespace pn ON pn.oid=p.relnamespace
JOIN LATERAL pg_catalog.unnest(k.conkey) WITH ORDINALITY AS ck(attnum,ord) ON true
JOIN LATERAL pg_catalog.unnest(k.confkey) WITH ORDINALITY AS pk(attnum,ord) ON pk.ord=ck.ord
JOIN pg_catalog.pg_attribute ca ON ca.attrelid=c.oid AND ca.attnum=ck.attnum AND NOT ca.attisdropped
JOIN pg_catalog.pg_attribute pa ON pa.attrelid=p.oid AND pa.attnum=pk.attnum AND NOT pa.attisdropped
WHERE cn.nspname=$1 AND pn.nspname=$1 AND c.relname=$2 AND p.relname=$3 AND k.conname=$4
AND k.contype='f' AND k.convalidated AND NOT k.condeferrable AND k.confmatchtype='s'
AND k.confupdtype='a' AND k.confdeltype='a'
ORDER BY ck.ord LIMIT 9`, ns.Schema, child, parent, filter.Constraint)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := &relatedSelect{source: source, sourceID: filter.SourceID}
	for rows.Next() {
		var left, right string
		if err := rows.Scan(&left, &right); err != nil {
			return nil, err
		}
		if filter.Direction == "reverse" {
			left, right = right, left
		}
		result.sourceColumns = append(result.sourceColumns, left)
		result.targetColumns = append(result.targetColumns, right)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result.sourceColumns) == 0 || len(result.sourceColumns) > 8 {
		return nil, ErrQuery
	}
	return result, nil
}

func relationshipRelation(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, actor string) (Relation, error) {
	if strings.HasPrefix(actor, "operator:") && len(actor) > len("operator:") {
		return table.Relation().Relation, nil
	}
	policy, err := storedReadExposure(ctx, tx, ns, table)
	if err != nil {
		return Relation{}, err
	}
	if (policy.Mode == "public" && actor != "public") ||
		((policy.Mode == "authenticated" || policy.Mode == "owner") && !strings.HasPrefix(actor, "user:")) || policy.Mode == "private" {
		return Relation{}, ErrScopeRequired
	}
	return PublishedRelation(table, policy)
}

// ReadRelated is a trusted host primitive. The authorize callback must
// independently approve both the source get and target list at admission
// and commit. Both tables use the same transaction and caller identity;
// absent and RLS-hidden source records produce the same empty page.
func (s *Store) ReadRelated(ctx context.Context, command Command, authorize func() error) (json.RawMessage, error) {
	caller, ok := project.CallerFromContext(ctx)
	if !ok || authorize == nil || command.Kind != "records.list" || command.digest == "" ||
		command.RelatedTo == nil || !command.RelatedTo.valid(command.Table) || len(command.OrderBy) != 0 {
		return nil, ErrScopeRequired
	}
	prefix := "user:" + caller.ProjectID + ":"
	if caller.ActorID != "public" && !(strings.HasPrefix(caller.ActorID, prefix) && len(caller.ActorID) > len(prefix)) &&
		!(strings.HasPrefix(caller.ActorID, "operator:") && len(caller.ActorID) > len("operator:")) {
		return nil, ErrScopeRequired
	}
	if err := authorize(); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err := s.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns Namespace) error {
		source, err := Inspect(ctx, tx, ns, command.RelatedTo.SourceTable)
		if err != nil {
			return err
		}
		target, err := Inspect(ctx, tx, ns, command.Table)
		if err != nil {
			return err
		}
		from, err := relationshipRelation(ctx, tx, ns, source, caller.ActorID)
		if err != nil {
			return err
		}
		to, err := relationshipRelation(ctx, tx, ns, target, caller.ActorID)
		if err != nil {
			return err
		}
		related, err := resolveRelationship(ctx, tx, ns, from, to, *command.RelatedTo)
		if err != nil {
			return err
		}
		plain := command
		plain.RelatedTo = nil
		query, order, scope, err := plain.readQuery(target, to)
		if err != nil {
			return err
		}
		query.related = related
		statement, err := BuildSelect(ns, to, query)
		if err != nil {
			return err
		}
		result, err = command.executeCompiledRead(ctx, tx, statement, query, order, scope)
		return err
	}, authorize)
	if err != nil {
		return nil, err
	}
	return result, nil
}
