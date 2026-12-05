package database

import (
	"encoding/json"
	"strings"
)

type ColumnDefinition struct {
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	Nullable bool            `json:"nullable"`
	Default  json.RawMessage `json:"default,omitempty"`
}

type TableDefinition struct {
	Name              string                 `json:"name"`
	Columns           []ColumnDefinition     `json:"columns"`
	Indexes           []IndexDefinition      `json:"indexes,omitempty"`
	UniqueConstraints []UniqueDefinition     `json:"unique_constraints,omitempty"`
	ForeignKeys       []ForeignKeyDefinition `json:"foreign_keys,omitempty"`
	Checks            []CheckDefinition      `json:"checks,omitempty"`
}

var columnTypes = map[string]string{
	"uuid": "UUID", "string": "TEXT", "integer": "INTEGER", "bigint": "BIGINT",
	"float": "DOUBLE PRECISION", "decimal": "NUMERIC", "boolean": "BOOLEAN",
	"date": "DATE", "timestamp": "TIMESTAMPTZ", "json": "JSONB", "binary": "BYTEA",
}

// CreateTablePlan creates a managed table with database-maintained versions
// and fail-closed RLS. Execute only through the trusted schema owner.
func CreateTablePlan(namespace Namespace, definition TableDefinition) ([]string, error) {
	if len(definition.Columns) > 124 || strings.HasPrefix(definition.Name, "_brain_") {
		return nil, ErrQuery
	}
	table, err := qualifiedRelation(namespace, definition.Name)
	if err != nil {
		return nil, err
	}
	runtime, err := QuoteIdentifier(namespace.Runtime)
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(namespace, "_brain_record_version")
	if err != nil {
		return nil, err
	}
	capture, err := qualifiedRelation(namespace, "_brain_capture")
	if err != nil {
		return nil, err
	}
	columns := []string{
		`"id" UUID PRIMARY KEY DEFAULT pg_catalog.gen_random_uuid()`,
		`"_brain_version" BIGINT NOT NULL DEFAULT 1 CHECK ("_brain_version" > 0)`,
		`"_brain_created_at" TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp()`,
		`"_brain_updated_at" TIMESTAMPTZ NOT NULL DEFAULT pg_catalog.clock_timestamp()`,
	}
	seen := map[string]bool{"id": true}
	metadata := map[string]Column{"id": {Name: "id", Type: "uuid", Nullable: false, HasDefault: true}}
	for _, column := range definition.Columns {
		sqlType, ok := columnTypes[column.Type]
		if !ok || seen[column.Name] || strings.HasPrefix(column.Name, "_brain_") {
			return nil, ErrQuery
		}
		name, err := QuoteIdentifier(column.Name)
		if err != nil {
			return nil, err
		}
		seen[column.Name] = true
		entry := name + " " + sqlType
		if !column.Nullable {
			entry += " NOT NULL"
		}
		meta := Column{Name: column.Name, Type: column.Type, Nullable: column.Nullable, HasDefault: column.Default != nil}
		metadata[column.Name] = meta
		if column.Default != nil {
			literal, err := schemaLiteral(meta, column.Default)
			if err != nil {
				return nil, err
			}
			entry += " DEFAULT " + literal
		}
		columns = append(columns, entry)
	}
	constraints, indexes, err := schemaObjectPlan(namespace, definition, table, seen, metadata)
	if err != nil {
		return nil, err
	}
	if len(definition.Checks)+len(definition.Indexes)+len(definition.UniqueConstraints)+len(definition.ForeignKeys) > 32 {
		return nil, ErrQuery
	}
	objects := map[string]bool{definition.Name: true}
	for _, item := range definition.Indexes {
		objects[item.Name] = true
	}
	for _, item := range definition.UniqueConstraints {
		objects[item.Name] = true
	}
	for _, item := range definition.ForeignKeys {
		objects[item.Name] = true
	}
	for _, item := range definition.Checks {
		if objects[item.Name] {
			return nil, ErrQuery
		}
		objects[item.Name] = true
		clause, err := checkClause(item, metadata)
		if err != nil {
			return nil, err
		}
		constraints = append(constraints, clause)
	}
	columns = append(columns, constraints...)
	plan := []string{
		"CREATE TABLE " + table + " (" + strings.Join(columns, ", ") + ")",
		"CREATE OR REPLACE FUNCTION " + function + `() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $brain$
BEGIN
  NEW."_brain_version" := OLD."_brain_version" + 1;
  NEW."_brain_created_at" := OLD."_brain_created_at";
  NEW."_brain_updated_at" := pg_catalog.clock_timestamp();
  RETURN NEW;
END;
$brain$`,
		"REVOKE ALL ON FUNCTION " + function + "() FROM PUBLIC",
		`CREATE TRIGGER "_brain_record_version" BEFORE UPDATE ON ` + table + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
		`CREATE TRIGGER "_brain_capture" AFTER INSERT OR UPDATE OR DELETE ON ` + table + " FOR EACH ROW EXECUTE FUNCTION " + capture + "()",
		"ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY",
		`CREATE POLICY "_brain_operator" ON ` + table + " TO " + runtime +
			` USING (pg_catalog.current_setting('brain.actor_id', true) LIKE 'operator:%') WITH CHECK (pg_catalog.current_setting('brain.actor_id', true) LIKE 'operator:%')`,
		"REVOKE ALL ON " + table + " FROM PUBLIC",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON " + table + " TO " + runtime,
	}
	return append(plan, indexes...), nil
}
