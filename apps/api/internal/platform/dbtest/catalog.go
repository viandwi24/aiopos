package dbtest

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Catalog is the shape of the public schema as Postgres reports it.
type Catalog struct {
	Tables  map[string]*Table
	Checks  map[string][]string // table -> pg_get_constraintdef of its check constraints
	FKs     []FK
	Tenant  []string // tables with row level security and a business scope, sorted
	Exempt  []string // tables without RLS, sorted
	refCols map[string]map[string]bool
}

// Table is one table with its columns in order.
type Table struct {
	Name    string
	Columns []Column
	RLS     bool // enabled
	Forced  bool // FORCE ROW LEVEL SECURITY
}

// Column of a table.
type Column struct {
	Name       string
	Type       string // information_schema data_type
	UDT        string
	NotNull    bool
	HasDefault bool
}

// FK is a foreign key.
type FK struct {
	Table, RefTable string
	Cols, RefCols   []string
}

// LoadCatalog reads the public schema (except the migration ledger).
func LoadCatalog(ctx context.Context, pool *pgxpool.Pool) (*Catalog, error) {
	c := &Catalog{Tables: map[string]*Table{}, Checks: map[string][]string{}, refCols: map[string]map[string]bool{}}

	rows, err := pool.Query(ctx, `
		select c.relname, c.relrowsecurity, c.relforcerowsecurity
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = 'public' and c.relkind = 'r' and c.relname <> 'schema_migrations'
		order by c.relname`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		t := &Table{}
		if err := rows.Scan(&t.Name, &t.RLS, &t.Forced); err != nil {
			return nil, err
		}
		c.Tables[t.Name] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = pool.Query(ctx, `
		select table_name, column_name, data_type, udt_name, is_nullable = 'NO',
		       column_default is not null or is_identity = 'YES'
		from information_schema.columns
		where table_schema = 'public' order by table_name, ordinal_position`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tn string
		var col Column
		if err := rows.Scan(&tn, &col.Name, &col.Type, &col.UDT, &col.NotNull, &col.HasDefault); err != nil {
			return nil, err
		}
		if t := c.Tables[tn]; t != nil {
			t.Columns = append(t.Columns, col)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = pool.Query(ctx, `
		select cl.relname, pg_get_constraintdef(c.oid)
		from pg_constraint c join pg_class cl on cl.oid = c.conrelid
		join pg_namespace n on n.oid = cl.relnamespace
		where c.contype = 'c' and n.nspname = 'public'
		order by cl.relname, c.conname`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tn, def string
		if err := rows.Scan(&tn, &def); err != nil {
			return nil, err
		}
		c.Checks[tn] = append(c.Checks[tn], def)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = pool.Query(ctx, `
		select cl.relname, fc.relname,
		  (select array_agg(a.attname::text order by k.ord) from unnest(c.conkey) with ordinality k(attnum, ord)
		     join pg_attribute a on a.attrelid = c.conrelid and a.attnum = k.attnum),
		  (select array_agg(a.attname::text order by k.ord) from unnest(c.confkey) with ordinality k(attnum, ord)
		     join pg_attribute a on a.attrelid = c.confrelid and a.attnum = k.attnum)
		from pg_constraint c
		join pg_class cl on cl.oid = c.conrelid
		join pg_class fc on fc.oid = c.confrelid
		join pg_namespace n on n.oid = cl.relnamespace
		where c.contype = 'f' and n.nspname = 'public'
		order by cl.relname, c.conname`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var fk FK
		if err := rows.Scan(&fk.Table, &fk.RefTable, &fk.Cols, &fk.RefCols); err != nil {
			return nil, err
		}
		c.FKs = append(c.FKs, fk)
		if c.refCols[fk.RefTable] == nil {
			c.refCols[fk.RefTable] = map[string]bool{}
		}
		for _, rc := range fk.RefCols {
			c.refCols[fk.RefTable][rc] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, t := range c.Tables {
		if t.RLS {
			c.Tenant = append(c.Tenant, t.Name)
		} else {
			c.Exempt = append(c.Exempt, t.Name)
		}
	}
	sortStrings(c.Tenant)
	sortStrings(c.Exempt)
	return c, nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// HasColumn reports whether the table has the column.
func (t *Table) HasColumn(name string) bool {
	for _, c := range t.Columns {
		if c.Name == name {
			return true
		}
	}
	return false
}
