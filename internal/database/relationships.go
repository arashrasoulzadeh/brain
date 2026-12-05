package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"brain/internal/project"
)

const (
	MaxRelationshipExposures = 8
	MaxRelationshipIncludes  = 4
	MaxIncludeLimit          = 25
	DefaultIncludeLimit      = 10
	MaxIncludedRows          = 200
)

// RelationshipExposure is owner-reviewed metadata authorizing bounded
// relationship traversal and/or owner-scoped foreign-key writes.
type RelationshipExposure struct {
	Name           string   `json:"name"`
	Constraint     string   `json:"constraint"`
	Direction      string   `json:"direction"`
	TargetTable    string   `json:"target_table"`
	Columns        []string `json:"columns"`
	TargetColumns  []string `json:"target_columns"`
	ReadColumns    []string `json:"read_columns,omitempty"`
	AllowReference bool     `json:"allow_reference,omitempty"`
	ParentMode     string   `json:"parent_mode,omitempty"`
	ParentOwnerCol string   `json:"parent_owner_column,omitempty"`
}

// RelationshipInclude requests bounded nested rows along one reviewed or
// operator-authorized foreign-key relationship.
type RelationshipInclude struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns,omitempty"`
	Limit   *int     `json:"limit,omitempty"`
}

// RelatedTableAuthorizer checks exact host installation grants and access
// rules for a traversed or referenced table. Returning an error aborts before
// any related SQL runs or commits.
type RelatedTableAuthorizer func(table, kind string) error

type relatedAuthorizerKey struct{}

// WithRelatedTableAuthorizer binds a host cross-table authorization callback
// to ctx for relationship traversal and relationship-aware owner writes.
func WithRelatedTableAuthorizer(ctx context.Context, authorize RelatedTableAuthorizer) context.Context {
	return context.WithValue(ctx, relatedAuthorizerKey{}, authorize)
}

func relatedTableAuthorizer(ctx context.Context) RelatedTableAuthorizer {
	fn, _ := ctx.Value(relatedAuthorizerKey{}).(RelatedTableAuthorizer)
	return fn
}

func validateRelationshipExposures(table Table, policy ReadExposure) error {
	if len(policy.Relationships) == 0 {
		return nil
	}
	if policy.Mode == "private" || len(policy.Relationships) > MaxRelationshipExposures {
		return ErrQuery
	}
	tableCols := make(map[string]bool, len(table.Columns))
	for _, col := range table.Columns {
		tableCols[col.Name] = true
	}
	readCols := make(map[string]bool, len(policy.ReadColumns))
	for _, col := range policy.ReadColumns {
		readCols[col] = true
	}
	names := map[string]bool{}
	constraints := map[string]bool{}
	for _, rel := range policy.Relationships {
		if _, err := schemaObjectName(rel.Name); err != nil || names[rel.Name] || tableCols[rel.Name] {
			return ErrQuery
		}
		if _, err := schemaObjectName(rel.Constraint); err != nil || constraints[rel.Constraint] {
			return ErrQuery
		}
		if _, err := schemaObjectName(rel.TargetTable); err != nil {
			return ErrQuery
		}
		if rel.Direction != "outgoing" && rel.Direction != "incoming" {
			return ErrQuery
		}
		if len(rel.Columns) < 1 || len(rel.Columns) > 8 || len(rel.Columns) != len(rel.TargetColumns) {
			return ErrQuery
		}
		if _, err := schemaObjectColumns(rel.Columns, readCols); err != nil {
			return ErrQuery
		}
		if _, err := schemaObjectColumns(rel.TargetColumns, nil); err != nil {
			return ErrQuery
		}
		if len(rel.ReadColumns) == 0 && !rel.AllowReference {
			return ErrQuery
		}
		if len(rel.ReadColumns) > 0 {
			if len(rel.ReadColumns) > 64 {
				return ErrQuery
			}
			seen := map[string]bool{}
			hasID := false
			for _, col := range rel.ReadColumns {
				if seen[col] {
					return ErrQuery
				}
				if _, err := QuoteIdentifier(col); err != nil {
					return ErrQuery
				}
				seen[col] = true
				if col == "id" {
					hasID = true
				}
			}
			if !hasID {
				return ErrQuery
			}
		}
		if rel.AllowReference {
			if policy.Mode != "owner" || policy.Writes == nil || rel.Direction != "outgoing" {
				return ErrQuery
			}
			switch rel.ParentMode {
			case "owner":
				if _, err := schemaObjectName(rel.ParentOwnerCol); err != nil {
					return ErrQuery
				}
			case "authenticated", "public":
				if rel.ParentOwnerCol != "" {
					return ErrQuery
				}
			default:
				return ErrQuery
			}
		} else if rel.ParentMode != "" || rel.ParentOwnerCol != "" {
			return ErrQuery
		}
		names[rel.Name] = true
		constraints[rel.Constraint] = true
	}
	return nil
}

// ownerWriteCheckCondition appends relationship-aware EXISTS predicates for
// every outgoing AllowReference relationship so PostgreSQL RLS prevents
// referencing another owner's rows or inferring hidden parent existence.
func ownerWriteCheckCondition(ns Namespace, baseCondition string, policy ReadExposure) (string, error) {
	if policy.Writes == nil {
		return baseCondition, nil
	}
	condition := baseCondition
	const actor = "pg_catalog.current_setting('brain.actor_id',true)"
	for i, rel := range policy.Relationships {
		if !rel.AllowReference {
			continue
		}
		target, err := qualifiedRelation(ns, rel.TargetTable)
		if err != nil {
			return "", err
		}
		alias := fmt.Sprintf("_brain_rel_%d", i)
		var nullChecks, joinChecks []string
		for idx := range rel.Columns {
			localCol, err := QuoteIdentifier(rel.Columns[idx])
			if err != nil {
				return "", err
			}
			targetCol, err := QuoteIdentifier(rel.TargetColumns[idx])
			if err != nil {
				return "", err
			}
			nullChecks = append(nullChecks, localCol+" IS NULL")
			joinChecks = append(joinChecks, alias+"."+targetCol+" = "+localCol)
		}
		if rel.ParentMode == "owner" {
			parentOwner, err := QuoteIdentifier(rel.ParentOwnerCol)
			if err != nil {
				return "", err
			}
			joinChecks = append(joinChecks, alias+"."+parentOwner+` COLLATE pg_catalog."C" = pg_catalog.substr(`+actor+`,6) COLLATE pg_catalog."C"`)
		}
		predicate := "((" + strings.Join(nullChecks, " AND ") + ") OR EXISTS (SELECT 1 FROM " + target + " AS " + alias + " WHERE " + strings.Join(joinChecks, " AND ") + "))"
		condition += " AND " + predicate
	}
	return condition, nil
}

func verifyRelationshipCatalog(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, policy ReadExposure) error {
	if len(policy.Relationships) == 0 {
		return nil
	}
	edges, err := LoadCascadeEdges(ctx, tx, ns)
	if err != nil {
		return err
	}
	for _, rel := range policy.Relationships {
		matched := false
		for _, edge := range edges {
			if edge.ConstraintName != rel.Constraint {
				continue
			}
			if rel.Direction == "outgoing" && edge.SourceTable == table.Name && edge.TargetTable == rel.TargetTable &&
				slices.Equal(edge.Columns, rel.Columns) && slices.Equal(edge.ReferenceColumns, rel.TargetColumns) {
				matched = true
				break
			}
			if rel.Direction == "incoming" && edge.SourceTable == rel.TargetTable && edge.TargetTable == table.Name &&
				slices.Equal(edge.ReferenceColumns, rel.Columns) && slices.Equal(edge.Columns, rel.TargetColumns) {
				matched = true
				break
			}
		}
		if !matched {
			return ErrSchemaDrift
		}
		targetTable, err := Inspect(ctx, tx, ns, rel.TargetTable)
		if err != nil {
			return err
		}
		targetPolicy, err := readRawStoredExposure(ctx, tx, ns, targetTable)
		if err != nil {
			return err
		}
		if targetPolicy.Mode == "private" {
			return ErrSchemaDrift
		}
		if policy.Mode == "public" && targetPolicy.Mode != "public" {
			return ErrSchemaDrift
		}
		for _, col := range rel.ReadColumns {
			if !slices.Contains(targetPolicy.ReadColumns, col) {
				return ErrSchemaDrift
			}
		}
		for _, col := range rel.TargetColumns {
			if targetTable.Column(col).Name == "" {
				return ErrSchemaDrift
			}
		}
		if rel.AllowReference {
			if targetPolicy.Mode != rel.ParentMode {
				return ErrSchemaDrift
			}
			if rel.ParentMode == "owner" && targetPolicy.OwnerColumn != rel.ParentOwnerCol {
				return ErrSchemaDrift
			}
		}
	}
	return nil
}

func validateIncludeRequests(includes []RelationshipInclude) error {
	if len(includes) == 0 || len(includes) > MaxRelationshipIncludes {
		return ErrQuery
	}
	seen := map[string]bool{}
	for _, inc := range includes {
		if _, err := schemaObjectName(inc.Name); err != nil || seen[inc.Name] {
			return ErrQuery
		}
		seen[inc.Name] = true
		if inc.Limit != nil && (*inc.Limit < 1 || *inc.Limit > MaxIncludeLimit) {
			return ErrQuery
		}
		if len(inc.Columns) > 64 {
			return ErrQuery
		}
		colSeen := map[string]bool{}
		for _, col := range inc.Columns {
			if colSeen[col] {
				return ErrQuery
			}
			if _, err := QuoteIdentifier(col); err != nil {
				return ErrQuery
			}
			colSeen[col] = true
		}
	}
	return nil
}

type resolvedRelationship struct {
	name          string
	direction     string
	targetTable   Table
	targetRel     Relation
	localCols     []string
	targetCols    []string
	projectCols   []string
	limit         int
	targetVisible bool
}

func resolveCommandIncludes(ctx context.Context, tx *sql.Tx, ns Namespace, table Table, publishedPolicy *ReadExposure, includes []RelationshipInclude) ([]resolvedRelationship, error) {
	if len(includes) == 0 {
		return nil, nil
	}
	authorizeRelated := relatedTableAuthorizer(ctx)
	if authorizeRelated == nil {
		return nil, ErrScopeRequired
	}
	caller, _ := project.CallerFromContext(ctx)
	var edges []CascadeEdge
	if publishedPolicy == nil {
		var err error
		edges, err = LoadCascadeEdges(ctx, tx, ns)
		if err != nil {
			return nil, err
		}
	}
	resolved := make([]resolvedRelationship, 0, len(includes))
	for _, inc := range includes {
		limit := DefaultIncludeLimit
		if inc.Limit != nil {
			limit = *inc.Limit
		}
		var rel RelationshipExposure
		found := false
		if publishedPolicy != nil {
			for _, candidate := range publishedPolicy.Relationships {
				if candidate.Name == inc.Name && len(candidate.ReadColumns) > 0 {
					rel = candidate
					found = true
					break
				}
			}
			if !found {
				return nil, ErrScopeRequired
			}
		} else {
			for _, edge := range edges {
				if edge.ConstraintName == inc.Name && edge.SourceTable == table.Name {
					rel = RelationshipExposure{
						Name: inc.Name, Constraint: edge.ConstraintName, Direction: "outgoing",
						TargetTable: edge.TargetTable, Columns: edge.Columns, TargetColumns: edge.ReferenceColumns,
					}
					found = true
					break
				}
				if edge.ConstraintName == inc.Name && edge.TargetTable == table.Name {
					rel = RelationshipExposure{
						Name: inc.Name, Constraint: edge.ConstraintName, Direction: "incoming",
						TargetTable: edge.SourceTable, Columns: edge.ReferenceColumns, TargetColumns: edge.Columns,
					}
					found = true
					break
				}
			}
			if !found {
				return nil, ErrQuery
			}
		}
		if err := authorizeRelated(rel.TargetTable, "records.list"); err != nil {
			return nil, err
		}
		targetTable, err := Inspect(ctx, tx, ns, rel.TargetTable)
		if err != nil {
			return nil, err
		}
		var targetRel Relation
		if publishedPolicy != nil {
			targetPolicy, err := storedReadExposure(ctx, tx, ns, targetTable)
			if err != nil {
				return nil, err
			}
			if targetPolicy.Mode == "private" || (caller.ActorID == "public" && targetPolicy.Mode != "public") {
				return nil, ErrScopeRequired
			}
			targetRel, err = PublishedRelation(targetTable, targetPolicy)
			if err != nil {
				return nil, err
			}
			// Narrow ReadColumns to the explicitly reviewed relationship subset.
			allowed := make([]string, 0, len(rel.ReadColumns))
			for _, col := range rel.ReadColumns {
				if !slices.Contains(targetRel.ReadColumns, col) {
					return nil, ErrSchemaDrift
				}
				allowed = append(allowed, col)
			}
			targetRel.ReadColumns = allowed
		} else {
			targetRel = targetTable.Relation().Relation
		}
		projectCols := targetRel.ReadColumns
		if len(inc.Columns) > 0 {
			for _, col := range inc.Columns {
				if !slices.Contains(targetRel.ReadColumns, col) {
					return nil, ErrQuery
				}
			}
			projectCols = inc.Columns
		}
		// Ensure target join columns are readable for lookup.
		for _, tc := range rel.TargetColumns {
			if targetTable.Column(tc).Name == "" {
				return nil, ErrSchemaDrift
			}
		}
		resolved = append(resolved, resolvedRelationship{
			name:        rel.Name,
			direction:   rel.Direction,
			targetTable: targetTable,
			targetRel:   targetRel,
			localCols:   rel.Columns,
			targetCols:  rel.TargetColumns,
			projectCols: projectCols,
			limit:       limit,
		})
	}
	return resolved, nil
}

func attachIncludedRows(ctx context.Context, tx *sql.Tx, ns Namespace, rows []map[string]interface{}, includes []resolvedRelationship) error {
	if len(rows) == 0 || len(includes) == 0 {
		return nil
	}
	totalNested := 0
	for _, rel := range includes {
		targetQualified, err := qualifiedRelation(ns, rel.targetTable.Name)
		if err != nil {
			return err
		}
		selectCols := make([]string, 0, len(rel.projectCols))
		for _, col := range rel.projectCols {
			quoted, err := QuoteIdentifier(col)
			if err != nil {
				return err
			}
			selectCols = append(selectCols, quoted)
		}
		whereParts := make([]string, 0, len(rel.targetCols))
		for idx, tc := range rel.targetCols {
			quoted, err := QuoteIdentifier(tc)
			if err != nil {
				return err
			}
			whereParts = append(whereParts, fmt.Sprintf("%s = $%d", quoted, idx+1))
		}
		sqlText := "SELECT " + strings.Join(selectCols, ", ") + " FROM " + targetQualified + " WHERE " + strings.Join(whereParts, " AND ")
		if rel.direction == "incoming" {
			sqlText += fmt.Sprintf(` ORDER BY "id" ASC LIMIT %d`, rel.limit)
		} else {
			sqlText += " LIMIT 1"
		}
		for _, row := range rows {
			args := make([]interface{}, 0, len(rel.localCols))
			hasNull := false
			for _, lc := range rel.localCols {
				val, ok := row[lc]
				if !ok || val == nil {
					hasNull = true
					break
				}
				args = append(args, val)
			}
			if hasNull {
				if rel.direction == "outgoing" {
					row[rel.name] = nil
				} else {
					row[rel.name] = []map[string]interface{}{}
				}
				continue
			}
			maxRows := 1
			if rel.direction == "incoming" {
				maxRows = rel.limit
			}
			related, err := ExecuteRows(ctx, tx, Statement{SQL: sqlText, Args: args}, maxRows)
			if err != nil {
				return err
			}
			totalNested += len(related)
			if totalNested > MaxIncludedRows {
				return ErrQuery
			}
			if rel.direction == "outgoing" {
				if len(related) == 0 {
					row[rel.name] = nil
				} else {
					row[rel.name] = related[0]
				}
			} else {
				if related == nil {
					related = []map[string]interface{}{}
				}
				row[rel.name] = related
			}
		}
	}
	return nil
}
