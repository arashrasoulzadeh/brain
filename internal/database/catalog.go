package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/lib/pq"
)

var ErrSchemaDrift = errors.New("database table is unavailable or requires validation")

type Column struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	Readable   bool   `json:"readable"`
	Insertable bool   `json:"insertable"`
	Updatable  bool   `json:"updatable"`
	HasDefault bool   `json:"has_default,omitempty"`
	Generated  bool   `json:"generated,omitempty"`
	Identity   bool   `json:"identity,omitempty"`
}

type Table struct {
	Name    string   `json:"name"`
	Columns []Column `json:"columns"`
}

var catalogTypes = map[string]string{
	"uuid": "uuid", "text": "string", "varchar": "string", "int4": "integer",
	"int8": "bigint", "float8": "float", "numeric": "decimal", "bool": "boolean",
	"date": "date", "timestamptz": "timestamp", "jsonb": "json", "bytea": "binary",
}

// Inspect discovers managed native tables through the restricted runtime role.
// It refuses unmanaged relations, schema ownership drift, disabled RLS, and
// missing or disabled version triggers. Exposure policy may narrow this view.
func Inspect(ctx context.Context, tx *sql.Tx, namespace Namespace, name string) (Table, error) {
	table, err := inspectCatalog(ctx, tx, namespace, name)
	if err != nil {
		return Table{}, err
	}
	if err := verifyFingerprint(ctx, tx, namespace, name); err != nil {
		return Table{}, err
	}
	if err := verifyImportGate(ctx, tx, namespace, name); err != nil {
		return Table{}, err
	}
	return table, nil
}

func inspectCatalog(ctx context.Context, tx *sql.Tx, namespace Namespace, name string) (Table, error) {
	if strings.HasPrefix(name, "_brain_") {
		return Table{}, ErrSchemaDrift
	}
	if _, err := QuoteIdentifier(name); err != nil {
		return Table{}, err
	}
	target, err := qualifiedRelation(namespace, name)
	if err != nil {
		return Table{}, err
	}
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY "+target+" IN ACCESS SHARE MODE"); err != nil {
		return Table{}, ErrSchemaDrift
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.attname, typ.typname, tn.nspname, NOT a.attnotnull,
pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT'),
pg_catalog.has_column_privilege(c.oid, a.attnum, 'INSERT') AND a.attgenerated='' AND a.attidentity='',
pg_catalog.has_column_privilege(c.oid, a.attnum, 'UPDATE') AND a.attgenerated='' AND a.attidentity='',
a.atthasdef,a.attgenerated<>'',a.attidentity<>''
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid
JOIN pg_catalog.pg_type typ ON typ.oid=a.atttypid
JOIN pg_catalog.pg_namespace tn ON tn.oid=typ.typnamespace
WHERE n.nspname=$1 AND c.relname=$2 AND pg_catalog.pg_get_userbyid(c.relowner)=$3
AND c.relkind='r' AND c.relrowsecurity AND c.relforcerowsecurity
AND a.attnum>0 AND NOT a.attisdropped
AND EXISTS (SELECT 1 FROM pg_catalog.pg_constraint pk
 WHERE pk.conrelid=c.oid AND pk.contype='p' AND pg_catalog.array_length(pk.conkey, 1)=1
 AND pk.conkey[1]=(SELECT attnum FROM pg_catalog.pg_attribute WHERE attrelid=c.oid AND attname='id' AND NOT attisdropped))
AND EXISTS (SELECT 1 FROM pg_catalog.pg_trigger tr JOIN pg_catalog.pg_proc fn ON fn.oid=tr.tgfoid
 WHERE tr.tgrelid=c.oid AND tr.tgname='_brain_record_version' AND tr.tgenabled IN ('O','A')
 AND fn.pronamespace=n.oid AND fn.proname='_brain_record_version')
AND EXISTS (SELECT 1 FROM pg_catalog.pg_trigger tr JOIN pg_catalog.pg_proc fn ON fn.oid=tr.tgfoid
 WHERE tr.tgrelid=c.oid AND tr.tgname='_brain_capture' AND tr.tgenabled IN ('O','A')
 AND fn.pronamespace=n.oid AND fn.proname IN ('_brain_capture','_brain_capture_scoped_v1'))
ORDER BY a.attnum LIMIT 129`, namespace.Schema, name, namespace.Owner)
	if err != nil {
		return Table{}, err
	}
	defer rows.Close()
	table := Table{Name: name, Columns: []Column{}}
	for rows.Next() {
		var column Column
		var native, typeSchema string
		if err := rows.Scan(&column.Name, &native, &typeSchema, &column.Nullable, &column.Readable, &column.Insertable, &column.Updatable, &column.HasDefault, &column.Generated, &column.Identity); err != nil {
			return Table{}, err
		}
		column.Type = catalogTypes[native]
		if typeSchema != "pg_catalog" || column.Type == "" || len(table.Columns) == 128 {
			return Table{}, ErrSchemaDrift
		}
		if strings.HasPrefix(column.Name, "_brain_") {
			column.Insertable, column.Updatable = false, false
		}
		if column.Name == "id" {
			column.Updatable = false
		}
		table.Columns = append(table.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return Table{}, err
	}
	id, version := table.Column("id"), table.Column(VersionColumn)
	if id.Type != "uuid" || version.Type != "bigint" || !id.Readable || !version.Readable || id.Nullable || version.Nullable {
		return Table{}, ErrSchemaDrift
	}
	return table, nil
}

func (table Table) Column(name string) Column {
	for _, column := range table.Columns {
		if column.Name == name {
			return column
		}
	}
	return Column{}
}

func (table Table) Relation() WritableRelation {
	relation := WritableRelation{Relation: Relation{Name: table.Name, PrimaryKey: "id"}}
	for _, column := range table.Columns {
		if column.Readable {
			relation.ReadColumns = append(relation.ReadColumns, column.Name)
			if column.Type != "json" && column.Type != "binary" {
				relation.FilterColumns = append(relation.FilterColumns, column.Name)
				relation.SortColumns = append(relation.SortColumns, column.Name)
			}
		}
		if column.Insertable {
			relation.InsertColumns = append(relation.InsertColumns, column.Name)
		}
		if column.Updatable {
			relation.UpdateColumns = append(relation.UpdateColumns, column.Name)
		}
	}
	return relation
}

// TableInventoryScope is a trusted host policy snapshot. It is never
// decoded from a database command or a plugin request.
type TableInventoryScope struct {
	AllowAll, DenyAll, Restricted bool
	Allowed, Denied, GrantKeys    []string
}

// ListTables is a bounded operator inventory, never a list of other schemas.
func ListTables(ctx context.Context, tx *sql.Tx, namespace Namespace, after string, limit int) ([]string, error) {
	return ListTablesFiltered(ctx, tx, namespace, after, "", limit, TableInventoryScope{AllowAll: true})
}

// ListTablesFiltered applies the host's exact table grants, explicit denies,
// and literal search before limiting rows. Only visible names become cursors.
func ListTablesFiltered(ctx context.Context, tx *sql.Tx, namespace Namespace, after, search string, limit int, scope TableInventoryScope) ([]string, error) {
	if limit < 1 || limit > 100 || len(search) > 256 || strings.ContainsRune(search, 0) ||
		len(scope.Allowed) > 4096 || len(scope.Denied) > 4096 || len(scope.GrantKeys) > 4096 {
		return nil, ErrQuery
	}
	names := []string{}
	if scope.DenyAll || (!scope.AllowAll && len(scope.Allowed) == 0) || (scope.Restricted && len(scope.GrantKeys) == 0) {
		return names, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.relname FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=$1 AND pg_catalog.pg_get_userbyid(c.relowner)=$2
AND c.relkind='r' AND c.relrowsecurity AND c.relforcerowsecurity
AND c.relname::text !~ '^_brain_'
AND pg_catalog.has_any_column_privilege(c.oid,'SELECT')
AND c.relname::text COLLATE "C" > $3::text COLLATE "C"
AND ($4::boolean OR c.relname::text COLLATE "C" = ANY($5::text[]))
AND NOT (c.relname::text COLLATE "C" = ANY($6::text[]))
AND ($7::boolean OR c.relname::text COLLATE "C" = ANY($8::text[]))
AND ($9::text='' OR pg_catalog.strpos(pg_catalog.lower(c.relname::text COLLATE "C"),pg_catalog.lower($9::text COLLATE "C"))>0)
ORDER BY c.relname::text COLLATE "C" LIMIT $10`, namespace.Schema, namespace.Owner, after,
		scope.AllowAll, pq.Array(append([]string{}, scope.Allowed...)),
		pq.Array(append([]string{}, scope.Denied...)), !scope.Restricted,
		pq.Array(append([]string{}, scope.GrantKeys...)), search, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

var ErrConflict = errors.New("record missing or version conflict")
