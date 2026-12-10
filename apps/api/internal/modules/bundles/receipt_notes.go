package bundles

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReceiptNotes returns, per order line of the order, the text rows a digital receipt shows under a bundle line:
// "isi: 2× Kopi, 1× Roti Bakar". The contents come from the copy made when the sale was paid (bundles_order_lines), so
// a later edit of the bundle changes no receipt. An order without bundle lines (or paid while the module was off)
// yields an empty map. The receipts domain calls this through a function it is given (receipts.WithLineNotes); it
// does not import this package.
func ReceiptNotes(ctx context.Context, tx pgx.Tx, businessID, orderID uuid.UUID) (map[uuid.UUID][]string, error) {
	rows, err := tx.Query(ctx, `
select bol.order_line_id,
       bol.qty_per,
       case when pv.name <> '' then p.name || ' ' || pv.name else p.name end
from bundles_order_lines bol
join product_variants pv on pv.business_id = bol.business_id and pv.id = bol.component_variant_id
join products p on p.business_id = pv.business_id and p.id = pv.product_id
where bol.business_id = $1 and bol.order_id = $2
order by bol.order_line_id, p.name, pv.name, bol.qty_per desc, bol.id`, businessID, orderID)
	if err != nil {
		return nil, fmt.Errorf("bundle receipt notes: %w", err)
	}
	defer rows.Close()
	parts := map[uuid.UUID][]string{}
	for rows.Next() {
		var line uuid.UUID
		var qty int32
		var name string
		if err := rows.Scan(&line, &qty, &name); err != nil {
			return nil, err
		}
		parts[line] = append(parts[line], fmt.Sprintf("%d× %s", qty, name))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]string, len(parts))
	for line, p := range parts {
		out[line] = []string{"isi: " + strings.Join(p, ", ")}
	}
	return out, nil
}
