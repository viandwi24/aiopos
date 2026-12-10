package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/store"
)

// exportFile is one .csv in the export zip. The select lists are explicit on purpose: a new column
// (or a secret such as a PIN hash, password hash, device token or QR payload) never leaks into an
// export by itself (CORE-36, T36.3). Each query runs in the business transaction, so RLS keeps
// other businesses out; business_id is also named for the planner.
type exportFile struct {
	name  string
	query string
}

// The export reads tables of several domains directly. It is a read-only snapshot for the owner,
// the one place that needs every table at once; it changes nothing and no domain depends on it.
var exportFiles = []exportFile{
	{"produk.csv", `
select p.id as product_id, v.id as variant_id, c.name as category, p.name as product, v.name as variant,
       v.sku, v.barcode, v.price, v.cost, v.min_stock, p.kind, p.track_stock, p.tax_exempt, v.is_default,
       p.archived_at as product_archived_at, v.archived_at as variant_archived_at, v.updated_at
from products p
join product_variants v on v.business_id = p.business_id and v.product_id = p.id
left join categories c on c.business_id = p.business_id and c.id = p.category_id
where p.business_id = $1
order by p.name, v.sort, v.id`},
	{"kategori.csv", `
select id, name, sort, archived_at, updated_at from categories where business_id = $1 order by sort, name, id`},
	{"pelanggan.csv", `
select id, name, phone, note, receivable_limit, created_at, archived_at
from customers where business_id = $1 order by created_at, id`},
	{"transaksi.csv", `
select o.id, o.number, ou.code as outlet, o.status, o.channel, o.order_type, o.label, o.customer_id,
       o.subtotal, o.discount_total, o.service_charge_total, o.tax_total, o.rounding, o.total,
       o.paid_total, o.refunded_total, o.tax_rate_bp, o.tax_inclusive, o.service_charge_bp,
       cm.display_name as created_by, o.created_at, o.closed_at,
       vm.display_name as voided_by, o.void_reason, o.voided_at
from orders o
join outlets ou on ou.business_id = o.business_id and ou.id = o.outlet_id
left join memberships cm on cm.business_id = o.business_id and cm.id = o.created_by
left join memberships vm on vm.business_id = o.business_id and vm.id = o.voided_by
where o.business_id = $1
order by o.created_at, o.id`},
	{"transaksi_item.csv", `
select l.id, l.order_id, o.number as order_number, l.variant_id, l.product_name, l.variant_name, l.qty,
       l.unit_price, l.modifiers_total, l.gross, l.line_discount, l.order_discount_alloc, l.net, l.tax_alloc,
       l.tax_exempt, l.cost_snapshot, l.note, l.status, l.void_reason, l.created_at
from order_lines l
join orders o on o.business_id = l.business_id and o.id = l.order_id
where l.business_id = $1
order by o.created_at, l.created_at, l.id`},
	{"pembayaran.csv", `
select p.id, p.order_id, o.number as order_number, p.receivable_id, ou.code as outlet, p.method_code,
       p.status, p.amount, p.tendered, p.change_due, p.reference, p.provider_fee, p.created_at
from payments p
join outlets ou on ou.business_id = p.business_id and ou.id = p.outlet_id
left join orders o on o.business_id = p.business_id and o.id = p.order_id
where p.business_id = $1
order by p.created_at, p.id`},
	{"refund.csv", `
select r.id, r.order_id, o.number as order_number, ou.code as outlet, r.reason_code, r.reason_note,
       r.restock, r.total, cm.display_name as created_by, am.display_name as approved_by, r.created_at
from refunds r
join outlets ou on ou.business_id = r.business_id and ou.id = r.outlet_id
join orders o on o.business_id = r.business_id and o.id = r.order_id
left join memberships cm on cm.business_id = r.business_id and cm.id = r.created_by
left join memberships am on am.business_id = r.business_id and am.id = r.approved_by
where r.business_id = $1
order by r.created_at, r.id`},
	{"stok.csv", `
select ou.code as outlet, b.variant_id, v.sku, p.name as product, v.name as variant, b.on_hand, b.updated_at
from stock_balances b
join outlets ou on ou.business_id = b.business_id and ou.id = b.outlet_id
join product_variants v on v.business_id = b.business_id and v.id = b.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where b.business_id = $1
order by ou.code, p.name, v.sku`},
	{"pergerakan_stok.csv", `
select m.id, ou.code as outlet, m.variant_id, v.sku, m.qty_delta, m.reason, m.ref_type, m.ref_id, m.note,
       m.created_at
from stock_movements m
join outlets ou on ou.business_id = m.business_id and ou.id = m.outlet_id
join product_variants v on v.business_id = m.business_id and v.id = m.variant_id
where m.business_id = $1
order by m.created_at, m.id`},
}

// buildExportZip writes every export file into one zip and returns it with the row count per file.
func buildExportZip(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) ([]byte, map[string]int, error) {
	tz, err := store.New(tx).BusinessTimezone(ctx, businessID)
	if err != nil {
		return nil, nil, fmt.Errorf("business timezone: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	counts := make(map[string]int, len(exportFiles))
	for _, f := range exportFiles {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return nil, nil, fmt.Errorf("zip %s: %w", f.name, err)
		}
		n, err := writeCSV(ctx, tx, w, f.query, businessID, loc)
		if err != nil {
			return nil, nil, fmt.Errorf("export %s: %w", f.name, err)
		}
		counts[f.name] = n
	}
	if err := zw.Close(); err != nil {
		return nil, nil, fmt.Errorf("close zip: %w", err)
	}
	return buf.Bytes(), counts, nil
}

type writer interface{ Write([]byte) (int, error) }

func writeCSV(ctx context.Context, tx pgx.Tx, w writer, query string, businessID uuid.UUID, loc *time.Location) (int, error) {
	// UTF-8 byte order mark: spreadsheet apps on Windows read the names right.
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, query, businessID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cw := csv.NewWriter(w)
	fields := rows.FieldDescriptions()
	header := make([]string, len(fields))
	for i, f := range fields {
		header[i] = f.Name
	}
	if err := cw.Write(header); err != nil {
		return 0, err
	}
	n := 0
	rec := make([]string, len(fields))
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return 0, err
		}
		for i, v := range vals {
			rec[i] = csvCell(v, loc)
		}
		if err := cw.Write(rec); err != nil {
			return 0, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	cw.Flush()
	return n, cw.Error()
}

// csvCell renders one value. Text that a spreadsheet would run as a formula is prefixed with a
// quote (CSV injection); numbers and times are written as they are.
func csvCell(v any, loc *time.Location) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return safeText(x)
	case bool:
		return strconv.FormatBool(x)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case time.Time:
		return x.In(loc).Format(time.RFC3339)
	case [16]byte:
		return uuid.UUID(x).String()
	case uuid.UUID:
		return x.String()
	case pgtype.Numeric:
		if !x.Valid {
			return ""
		}
		b, err := x.MarshalJSON()
		if err != nil {
			return ""
		}
		return strings.Trim(string(b), `"`)
	case []byte:
		return safeText(string(x))
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return safeText(string(b))
	}
}

func safeText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func uniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
