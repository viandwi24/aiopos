package dbtest

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Parent, as an override value, forces a nullable foreign key column to point at a real parent row.
const Parent = parentMarker("parent")

type parentMarker string

// Overrides fixes column values per table, for columns whose rule the catalog cannot show
// (a regular expression check, a cross-column rule). Keyed table -> column -> value.
type Overrides map[string]map[string]any

// DefaultOverrides covers the schema in db/migrations. A new table that needs one fails the
// isolation test with the database's own message, which names the column to add here.
var DefaultOverrides = Overrides{
	"outlets":                     {"code": "AB"}, // check (code ~ '^[A-Z]{2,5}$')
	"devices":                     {"code": "K1"}, // check (code ~ '^K[0-9]{1,3}$')
	"payments":                    {"order_id": Parent},
	"payment_intents":             {"status": "pending"},                                                                                                                               // check: captured iff captured_amount and captured_at (0026)
	"payment_orphan_resolutions":  {"action": "refunded_outside"},                                                                                                                      // check: linked iff order_id and payment_id (0026)
	"insights_daily_tally":        {"hour_start": "2026-01-01T00:00:00Z"},                                                                                                              // check: a whole hour
	"open_order_claims":           {"claimed_at": "2026-01-01T00:00:00Z", "expires_at": "2026-01-01T00:02:00Z"},                                                                        // check (expires_at > claimed_at)
	"support_access_grants":       {"starts_at": "2026-01-01T00:00:00Z", "expires_at": "2026-01-02T00:00:00Z"},                                                                         // check (expires_at > starts_at); the database clock may run ahead of the test's
	"fnb_ingredient_movements":    {"reason": "initial"},                                                                                                                               // check: a sales reason iff ref_line_id is set (0029)
	"stock_movements":             {"reason": "sale"},                                                                                                                                  // two in-list checks name a reason column (reason, adjust_reason); the reader mixes them up
	"billing_invoices":            {"outlets": 1},                                                                                                                                      // check: a plan invoice names its outlets (0033)
	"billing_invoice_payments":    {"period_start": "2026-01-01T00:00:00Z", "period_end": "2026-02-01T00:00:00Z"},                                                                      // check (period_end > period_start) (0033)
	"online_inbound_orders":       {"lines": "[]"},                                                                                                                                     // check: lines is a JSON array (0032)
	"accounting_lines":            {"debit": 5, "credit": 0},                                                                                                                           // one side per line; Seed adds the balancing line (0037)
	"staff_attendance_schedules":  {"start_time": "08:00", "end_time": "16:00"},                                                                                                        // check (end_time <> start_time); no generator for time (0036)
	"broadcast_consents":          {"status": "opted_out"},                                                                                                                             // check: opted_in needs phone_digits (0038)
	"api_keys":                    {"prefix": "pak_abcd1234"},                                                                                                                          // check: prefix is 8 to 16 characters (0042)
	"webhook_endpoints":           {"url": "https://example.test/hook", "secret_hint": "abcd"},                                                                                         // check: url 10 to 500 characters (0042)
	"webhook_deliveries":          {"event_type": "order.paid"},                                                                                                                        // check: event_type 3 to 60 characters (0042)
	"files":                       {"sha256": "0000000000000000000000000000000000000000000000000000000000000000", "content_type": "image/png"},                                         // check: sha256 is 64 hex characters (0043)
	"loyalty_point_rules":         {"scope": "product", "product_id": Parent, "mode": "per_unit"},                                                                                      // check: a product rule names a product, not a category; per_unit has no amount (0054)
	"storefront_orders":           {"total": 0, "goods_total": 0, "shipping_fee": 0},                                                                                                   // check: total = goods_total + shipping_fee (all zero) (0055)
	"storefront_links":            {"url": "https://example.test/x"},                                                                                                                   // check: url 8 to 300 characters (0055)
	"accounting_sync_connections": {"provider": "mock"},                                                                                                                                // check: a one-value in-list the reader cannot see (0058)
	"purchasing_invoice_scans":    {"sha256": "0000000000000000000000000000000000000000000000000000000000000000", "content_type": "image/jpeg", "status": "ready", "provider": "mock"}, // check: sha256 is 64 hex characters (0060)
	"users":                       {"email": "seed@example.test"},                                                                                                                      // check: email or phone is required // must belong to an order, a receivable or be orphan
}

// Generator builds valid rows for any table straight from the catalog: it fills every required
// column, follows foreign keys to create parents and reads `col = ANY (ARRAY[...])` checks. Because
// it reads the catalog, a table added by a later migration is covered without writing fixtures.
// One Generator holds one row per table per business, reused as the parent of later rows.
type Generator struct {
	cat       *Catalog
	overrides Overrides
	seq       int
	rows      map[rowKey]map[string]any
}

// globalTables belong to no business and have unique columns without a business part, so one
// generated row serves all businesses.
var globalTables = map[string]bool{"users": true, "sessions": true, "otp_challenges": true, "auth_attempts": true}

// configTables are global configuration the migration seeds itself (the plan catalogue, 0033): a generated
// row would only clash with the real ones. billing_bundles (0063) is an empty list whose months column has a
// check that a generated integer would break.
var configTables = map[string]bool{"billing_plans": true, "billing_bundles": true}

type rowKey struct {
	business uuid.UUID
	table    string
}

// NewGenerator returns a generator; overrides may be nil (DefaultOverrides is used).
func NewGenerator(cat *Catalog, overrides Overrides) *Generator {
	if overrides == nil {
		overrides = DefaultOverrides
	}
	return &Generator{cat: cat, overrides: overrides, rows: map[rowKey]map[string]any{}}
}

// Seed inserts one row in every table for the business and returns the business id. It runs as the
// connection's own role with app.business_id set, so it works for a non-superuser owner too.
func (g *Generator) Seed(ctx context.Context, pool *pgxpool.Pool, business uuid.UUID) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", business.String()); err != nil {
		return err
	}
	for _, name := range g.tableNames() {
		if configTables[name] {
			continue
		}
		if _, err := g.ensure(ctx, tx, name, business); err != nil {
			return err
		}
		if name == "accounting_lines" {
			// The seed line is a debit; an entry must balance, so the credit side is added in the same
			// transaction as the entry (0037 refuses lines added later).
			if _, err := tx.Exec(ctx, `insert into accounting_lines (id, business_id, entry_id, line_no, account_id, debit, credit)
				select gen_random_uuid(), business_id, entry_id, line_no + 1, account_id, 0, debit
				from accounting_lines where business_id = $1`, business); err != nil {
				return fmt.Errorf("balance seed journal line: %w", err)
			}
		}
	}
	return tx.Commit(ctx)
}

func (g *Generator) tableNames() []string {
	names := make([]string, 0, len(g.cat.Tables))
	for n := range g.cat.Tables {
		names = append(names, n)
	}
	sortStrings(names)
	return names
}

// Values returns the columns and values of a fresh row of table for the business, without inserting.
// Parents that do not exist yet are inserted through tx. Used to attempt a forbidden insert.
func (g *Generator) Values(ctx context.Context, tx pgx.Tx, table string, business uuid.UUID) ([]string, []any, error) {
	m, err := g.build(ctx, tx, table, business)
	if err != nil {
		return nil, nil, err
	}
	cols := make([]string, 0, len(m))
	for _, c := range g.cat.Tables[table].Columns {
		if _, ok := m[c.Name]; ok {
			cols = append(cols, c.Name)
		}
	}
	vals := make([]any, len(cols))
	for i, c := range cols {
		vals[i] = m[c]
	}
	return cols, vals, nil
}

// InsertSQL renders "insert into t (cols) values ($1, ...)".
func InsertSQL(table string, cols []string) string {
	ph := make([]string, len(cols))
	q := make([]string, len(cols))
	for i, c := range cols {
		ph[i] = "$" + strconv.Itoa(i+1)
		q[i] = pgx.Identifier{c}.Sanitize()
	}
	return "insert into " + pgx.Identifier{table}.Sanitize() + " (" + strings.Join(q, ", ") + ") values (" + strings.Join(ph, ", ") + ")"
}

// ensure returns the cached row of table for the business, inserting it first when missing.
func (g *Generator) ensure(ctx context.Context, tx pgx.Tx, table string, business uuid.UUID) (map[string]any, error) {
	if globalTables[table] {
		business = uuid.Nil // global table: one row serves every business
	}
	k := rowKey{business, table}
	if r, ok := g.rows[k]; ok {
		return r, nil
	}
	m, err := g.build(ctx, tx, table, business)
	if err != nil {
		return nil, err
	}
	cols := make([]string, 0, len(m))
	for _, c := range g.cat.Tables[table].Columns {
		if _, ok := m[c.Name]; ok {
			cols = append(cols, c.Name)
		}
	}
	vals := make([]any, len(cols))
	for i, c := range cols {
		vals[i] = m[c]
	}
	if _, err := tx.Exec(ctx, InsertSQL(table, cols), vals...); err != nil {
		return nil, fmt.Errorf("seed %s: %w", table, err)
	}
	g.rows[k] = m
	return m, nil
}

func (g *Generator) build(ctx context.Context, tx pgx.Tx, table string, business uuid.UUID) (map[string]any, error) {
	t := g.cat.Tables[table]
	if t == nil {
		return nil, fmt.Errorf("unknown table %s", table)
	}
	ov := g.overrides[table]
	out := map[string]any{}

	// Every business-scoped row needs its business row first (single column FK to businesses).
	if table != "businesses" && table != "users" && business != uuid.Nil {
		if _, err := g.ensure(ctx, tx, "businesses", business); err != nil {
			return nil, err
		}
	}

	// Foreign keys first: they decide several columns at once.
	fkCols := map[string]bool{}
	for _, fk := range g.cat.FKs {
		if fk.Table != table {
			continue
		}
		required := false
		for _, cn := range fk.Cols {
			if col := t.col(cn); col != nil && col.NotNull && cn != "business_id" {
				required = true
			}
			if v, ok := ov[cn]; ok && v == Parent {
				required = true
			}
		}
		for _, cn := range fk.Cols {
			fkCols[cn] = true
		}
		if !required {
			continue
		}
		parentBusiness := business
		if fk.RefTable == "users" {
			parentBusiness = uuid.Nil // global table
		}
		if fk.RefTable == table {
			continue
		}
		parent, err := g.ensure(ctx, tx, fk.RefTable, parentBusiness)
		if err != nil {
			return nil, err
		}
		for i, cn := range fk.Cols {
			v, ok := parent[fk.RefCols[i]]
			if !ok {
				return nil, fmt.Errorf("%s.%s: parent %s has no value for %s", table, cn, fk.RefTable, fk.RefCols[i])
			}
			out[cn] = v
		}
	}

	for _, col := range t.Columns {
		if _, done := out[col.Name]; done {
			continue
		}
		if v, ok := ov[col.Name]; ok && v != Parent {
			out[col.Name] = v
			continue
		}
		switch {
		case col.Name == "business_id" && table != "users":
			out[col.Name] = business
			continue
		case col.Name == "id" && table == "businesses":
			out[col.Name] = business
			continue
		}
		referenced := g.cat.refCols[table][col.Name]
		if fkCols[col.Name] || !col.NotNull && !referenced {
			continue // nullable foreign key or plain nullable column: leave NULL
		}
		if col.HasDefault && !referenced {
			continue // the database fills it
		}
		v, err := g.value(table, col)
		if err != nil {
			return nil, err
		}
		out[col.Name] = v
	}
	return out, nil
}

func (t *Table) col(name string) *Column {
	for i := range t.Columns {
		if t.Columns[i].Name == name {
			return &t.Columns[i]
		}
	}
	return nil
}

// value makes a value for a required column from its type and its IN-list check.
func (g *Generator) value(table string, col Column) (any, error) {
	g.seq++
	first, isNum := g.firstAllowed(table, col.Name)
	switch col.Type {
	case "uuid":
		return uuid.New(), nil
	case "text", "character varying":
		if first != "" && !isNum {
			return first, nil
		}
		return "x" + strconv.Itoa(g.seq), nil
	case "USER-DEFINED": // citext
		return "x" + strconv.Itoa(g.seq) + "@example.test", nil
	case "character":
		return "IDR", nil
	case "bigint", "integer", "smallint":
		if isNum {
			n, _ := strconv.ParseInt(first, 10, 64)
			return n, nil
		}
		return int64(1), nil
	case "numeric":
		return int64(1), nil
	case "double precision", "real":
		return float64(1), nil
	case "boolean":
		return false, nil
	case "timestamp with time zone", "timestamp without time zone":
		return time.Now().UTC(), nil
	case "date":
		return time.Now().UTC(), nil
	case "jsonb", "json":
		return "{}", nil
	case "bytea":
		return []byte{1}, nil
	case "ARRAY":
		return []string{}, nil
	}
	return nil, fmt.Errorf("%s.%s: no generator for type %s; add one to dbtest/rowgen.go or an override", table, col.Name, col.Type)
}

var listRE = `%s(?:\)::text)? = ANY \(\(?ARRAY\[([^\]]*)\]`

// firstAllowed reads the first value of `col = ANY (ARRAY[...])` among the table's checks.
func (g *Generator) firstAllowed(table, col string) (val string, numeric bool) {
	re := regexp.MustCompile(fmt.Sprintf(listRE, regexp.QuoteMeta(col)))
	for _, def := range g.cat.Checks[table] {
		m := re.FindStringSubmatch(def)
		if m == nil {
			continue
		}
		item := strings.TrimSpace(strings.SplitN(m[1], ",", 2)[0])
		if strings.HasPrefix(item, "'") {
			end := strings.Index(item[1:], "'")
			return item[1 : 1+end], false
		}
		return item, true
	}
	return "", false
}

// Row returns the values seeded for the table and business (nil if none), for tests that need an id
// of a seeded parent. Global tables (users) are stored under uuid.Nil.
func (g *Generator) Row(business uuid.UUID, table string) map[string]any {
	return g.rows[rowKey{business, table}]
}
