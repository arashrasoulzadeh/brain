package database

import (
	"encoding/hex"
	"encoding/json"
	"strings"
)

// MigrationDefinition describes a single-table, forward-only, guided migration.
// A reviewed pre-migration fingerprint and sequential version are mandatory.
type MigrationDefinition struct {
	ID                  string          `json:"id"`
	Version             int64           `json:"version"`
	Table               string          `json:"table"`
	ExpectedFingerprint string          `json:"expected_fingerprint"`
	Steps               []MigrationStep `json:"steps"`
	ReadExposure        *ReadExposure   `json:"read_exposure,omitempty"`
}

type MigrationStep struct {
	Kind                 string                `json:"kind"`
	Name                 string                `json:"name,omitempty"`
	NewName              string                `json:"new_name,omitempty"`
	Column               *ColumnDefinition     `json:"column,omitempty"`
	Index                *IndexDefinition      `json:"index,omitempty"`
	Unique               *UniqueDefinition     `json:"unique,omitempty"`
	Default              json.RawMessage       `json:"default,omitempty"`
	Check                *CheckDefinition      `json:"check,omitempty"`
	ForeignKey           *ForeignKeyDefinition `json:"foreign_key,omitempty"`
	ReferenceFingerprint string                `json:"reference_fingerprint,omitempty"`
}

func validFingerprint(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
}

// BuildMigrationPlan uses trusted catalog metadata, never caller SQL. It
// simulates each step's column changes to validate later steps. Destructive
// changes and type conversions need a separate recovery-aware workflow.
func BuildMigrationPlan(namespace Namespace, table Table, definition MigrationDefinition) ([]string, error) {
	if !keyPattern.MatchString(definition.ID) || definition.Version < 1 || table.Name != definition.Table || !validFingerprint(definition.ExpectedFingerprint) || len(definition.Steps) > 32 || (definition.ReadExposure == nil && len(definition.Steps) == 0) || (definition.ReadExposure != nil && len(definition.Steps) != 0) {
		return nil, ErrQuery
	}
	if _, err := schemaObjectName(definition.Table); err != nil {
		return nil, err
	}
	if definition.ReadExposure != nil {
		return ReadExposurePlan(namespace, table, *definition.ReadExposure)
	}
	target, err := qualifiedRelation(namespace, definition.Table)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	metadata := map[string]Column{}
	for _, col := range table.Columns {
		allowed[col.Name] = true
		metadata[col.Name] = col
	}
	names := map[string]bool{definition.Table: true}
	plan := make([]string, 0, len(definition.Steps))
	for _, step := range definition.Steps {
		if (step.Default != nil && step.Kind != "set_default") || (step.Check != nil && step.Kind != "add_check") ||
			((step.ForeignKey != nil || step.ReferenceFingerprint != "") && step.Kind != "add_foreign_key") {
			return nil, ErrQuery
		}
		switch step.Kind {
		case "add_foreign_key":
			// A two-table reviewed migration must be independent of other
			// column or schema changes. Reuse the creation-time key compiler.
			if len(definition.Steps) != 1 || step.ForeignKey == nil || !validFingerprint(step.ReferenceFingerprint) ||
				step.Name != "" || step.NewName != "" || step.Column != nil || step.Index != nil || step.Unique != nil {
				return nil, ErrQuery
			}
			constraints, _, err := schemaObjectPlan(namespace, TableDefinition{Name: table.Name, ForeignKeys: []ForeignKeyDefinition{*step.ForeignKey}}, target, allowed)
			if err != nil {
				return nil, err
			}
			return []string{"ALTER TABLE " + target + " ADD " + constraints[0]}, nil
		case "set_default", "drop_default", "set_not_null", "drop_not_null":
			if step.NewName != "" || step.Column != nil || step.Index != nil || step.Unique != nil || step.Name == "id" || !allowed[step.Name] {
				return nil, ErrQuery
			}
			name, err := schemaObjectName(step.Name)
			if err != nil {
				return nil, err
			}
			meta := metadata[step.Name]
			prefix := "ALTER TABLE " + target + " ALTER COLUMN " + name + " "
			switch step.Kind {
			case "set_default":
				literal, err := schemaLiteral(meta, step.Default)
				if err != nil {
					return nil, err
				}
				plan = append(plan, prefix+"SET DEFAULT "+literal)
			case "drop_default":
				plan = append(plan, prefix+"DROP DEFAULT")
			case "set_not_null":
				meta.Nullable = false
				plan = append(plan, prefix+"SET NOT NULL")
			case "drop_not_null":
				meta.Nullable = true
				plan = append(plan, prefix+"DROP NOT NULL")
			}
			metadata[step.Name] = meta
		case "add_check":
			if step.Check == nil || step.Name != "" || step.NewName != "" || step.Column != nil || step.Index != nil || step.Unique != nil || names[step.Check.Name] {
				return nil, ErrQuery
			}
			clause, err := checkClause(*step.Check, metadata)
			if err != nil {
				return nil, err
			}
			names[step.Check.Name] = true
			plan = append(plan, "ALTER TABLE "+target+" ADD "+clause)
		case "enable_scoped_capture":
			if len(definition.Steps) != 1 || step.Name != "" || step.NewName != "" || step.Column != nil || step.Index != nil || step.Unique != nil {
				return nil, ErrQuery
			}
			return scopedCaptureTablePlan(namespace, definition.Table)
		case "add_column":
			if step.Column == nil || step.Name != "" || step.NewName != "" || step.Index != nil || step.Unique != nil {
				return nil, ErrQuery
			}
			col := step.Column
			typ := columnTypes[col.Type]
			if (!col.Nullable && col.Default == nil) || typ == "" || allowed[col.Name] || col.Name == "id" || len(allowed) >= 128 {
				return nil, ErrQuery
			}
			name, err := schemaObjectName(col.Name)
			if err != nil {
				return nil, err
			}
			meta := Column{Name: col.Name, Type: col.Type, Nullable: col.Nullable}
			statement := "ALTER TABLE " + target + " ADD COLUMN " + name + " " + typ
			if !col.Nullable {
				statement += " NOT NULL"
			}
			if col.Default != nil {
				literal, err := schemaLiteral(meta, col.Default)
				if err != nil {
					return nil, err
				}
				statement += " DEFAULT " + literal
			}
			plan = append(plan, statement)
			allowed[col.Name] = true
			metadata[col.Name] = meta
		case "rename_column":
			if step.Column != nil || step.Index != nil || step.Unique != nil || !allowed[step.Name] || allowed[step.NewName] || step.Name == "id" || step.NewName == "id" {
				return nil, ErrQuery
			}
			from, err := schemaObjectName(step.Name)
			if err != nil {
				return nil, err
			}
			to, err := schemaObjectName(step.NewName)
			if err != nil {
				return nil, err
			}
			plan = append(plan, "ALTER TABLE "+target+" RENAME COLUMN "+from+" TO "+to)
			delete(allowed, step.Name)
			allowed[step.NewName] = true
			meta := metadata[step.Name]
			delete(metadata, step.Name)
			meta.Name = step.NewName
			metadata[step.NewName] = meta
		case "add_index", "add_unique":
			if step.Name != "" || step.NewName != "" || step.Column != nil {
				return nil, ErrQuery
			}
			var name string
			var columns []string
			if step.Kind == "add_index" {
				if step.Index == nil || step.Unique != nil {
					return nil, ErrQuery
				}
				name = step.Index.Name
				columns = step.Index.Columns
			} else {
				if step.Unique == nil || step.Index != nil {
					return nil, ErrQuery
				}
				name = step.Unique.Name
				columns = step.Unique.Columns
			}
			if names[name] {
				return nil, ErrQuery
			}
			names[name] = true
			object, err := schemaObjectName(name)
			if err != nil {
				return nil, err
			}
			cols, err := schemaObjectColumns(columns, allowed)
			if err != nil {
				return nil, err
			}
			if step.Kind == "add_unique" {
				plan = append(plan, "ALTER TABLE "+target+" ADD CONSTRAINT "+object+" UNIQUE ("+cols+")")
			} else {
				prefix := "CREATE INDEX "
				if step.Index.Unique {
					prefix = "CREATE UNIQUE INDEX "
				}
				plan = append(plan, prefix+object+" ON "+target+" ("+cols+")")
			}
		default:
			return nil, ErrQuery
		}
	}
	return plan, nil
}
