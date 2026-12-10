package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/sales/money"
)

// parityGrosir is the data of Toko Grosir Demo: units and wholesale tiers, price types, serial numbers,
// two taxes and a packaging fee (all rates are samples, labelled "contoh"), a small purchase and 60 days
// of sales.
func parityGrosir(x *sx, b business, biz uuid.UUID, now time.Time) error {
	outlet := sid(b.key, "outlet", "TGP")
	owner := sid(b.key, "member", "rani")

	grosirTaxes(x, b, biz)
	grosirUnits(x, b, biz)
	typed := grosirPriceTypes(x, b, biz)
	_ = typed

	cust := func(k string) *uuid.UUID { id := sid(b.key, "customer", k); return &id }
	var ids []uuid.UUID
	for _, c := range b.customers {
		ids = append(ids, sid(b.key, "customer", c.key))
	}
	// One order sells a phone with its IMEI; the IMEI block below marks that unit sold.
	specials := []orderSpec{{key: "imei1", day: 5, hour: 11, minute: 20, staff: 0, lines: []lineSpec{{"d11", 1}}, customer: cust("toko1"), pay: "transfer"}}
	seedHistory(x, b, biz, now, histConfig{
		items: []string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "d9", "d10"},
		staff: []string{"yuni", "zaki"}, customers: ids, days: 60, weekday: 4, weekend: 3,
		taxes: []money.TaxInput{{RateBP: 1000}, {RateBP: 500}}, taxNames: []string{"Pajak (contoh)", "Pajak daerah (contoh)"}, taxRateBP: 1000,
		fees:     []feeSpec{{name: "Biaya kemasan (contoh)", kind: "amount", value: 1000}},
		specials: specials,
	})
	grosirIMEI(x, b, biz, outlet, owner, now)
	grosirPurchasing(x, b, biz, outlet, owner, now)
	return x.err
}

// grosirTaxes sets the second tax and the packaging fee of the "pajak ganda" demo. The numbers are
// examples for the tester, not rates in force anywhere.
func grosirTaxes(x *sx, b business, biz uuid.UUID) {
	if x.has(`select 1 from business_settings where business_id = $1 and tax_name = 'Pajak (contoh)'`, biz) {
		return
	}
	extra, _ := json.Marshal([]map[string]any{{"id": sid(b.key, "tax", "daerah"), "name": "Pajak daerah (contoh)", "rate_bp": 500, "compound": false}})
	fees, _ := json.Marshal([]map[string]any{{"id": sid(b.key, "fee", "kemasan"), "name": "Biaya kemasan (contoh)", "kind": "amount", "value": 1000, "taxable": false, "order_types": []string{}}})
	x.do(`update business_settings set tax_name = 'Pajak (contoh)', tax_rate_bp = 1000, extra_taxes = $2::jsonb, fees = $3::jsonb where business_id = $1`,
		biz, string(extra), string(fees))
}

func grosirUnits(x *sx, b business, biz uuid.UUID) {
	if x.has(`select 1 from units_variants where business_id = $1`, biz) {
		return
	}
	type tier struct {
		minQty float64
		price  int64
	}
	for _, u := range []struct {
		item, base, other string
		factor            float64
		price             int64
		tier              *tier
	}{
		{"d1", "pcs", "dus", 40, 135000, &tier{12, 3300}},
		{"d2", "kg", "karung", 25, 340000, &tier{5, 13500}},
		{"d3", "liter", "jeriken", 5, 85000, nil},
		{"d4", "botol", "dus", 24, 60000, nil},
		{"d5", "kg", "karung", 50, 760000, nil},
	} {
		v := x.variant(b, biz, u.item)
		x.do(`insert into units_variants (business_id, variant_id, base_unit) values ($1, $2, $3)`, biz, v, u.base)
		unit := sid(b.key, "unit", u.item)
		x.do(`insert into units_variant_units (id, business_id, variant_id, name, factor, price, sort) values ($1, $2, $3, $4, $5, $6, 0)`,
			unit, biz, v, u.other, u.factor, u.price)
		if u.tier != nil {
			x.do(`insert into units_price_tiers (id, business_id, variant_id, unit_id, min_qty, price) values ($1, $2, $3, null, $4, $5)`,
				sid(b.key, "tier", u.item), biz, v, u.tier.minQty, u.tier.price)
		}
	}
}

// grosirPriceTypes makes Umum, Reseller (about 10% under the normal price) and Grosir (about 15%) for ten
// products, and types the customers: 2 Reseller, 2 Grosir, 1 Umum, 1 without a type.
func grosirPriceTypes(x *sx, b business, biz uuid.UUID) bool {
	if x.has(`select 1 from pricetypes_types where business_id = $1`, biz) {
		return false
	}
	types := []struct {
		key, name string
		pct       int64
	}{{"umum", "Umum", 100}, {"reseller", "Reseller", 90}, {"grosir", "Grosir", 85}}
	for i, t := range types {
		x.do(`insert into pricetypes_types (id, business_id, name, sort) values ($1, $2, $3, $4)`, sid(b.key, "pricetype", t.key), biz, t.name, i)
	}
	for _, it := range b.items[:10] {
		v := x.variant(b, biz, it.key)
		for _, t := range types[1:] {
			price := (it.price*t.pct/100 + 50) / 100 * 100 // to the nearest Rp100
			if price == 0 {
				price = it.price * t.pct / 100
			}
			x.do(`insert into pricetypes_variant_prices (id, business_id, type_id, variant_id, price) values ($1, $2, $3, $4, $5)`,
				sid(b.key, "ptprice", t.key, it.key), biz, sid(b.key, "pricetype", t.key), v, price)
		}
	}
	for _, c := range []struct{ cust, typ string }{{"toko1", "reseller"}, {"toko2", "reseller"}, {"toko3", "grosir"}, {"toko4", "grosir"}, {"umum1", "umum"}} {
		x.do(`insert into pricetypes_customer_types (business_id, customer_id, type_id) values ($1, $2, $3)`,
			biz, sid(b.key, "customer", c.cust), sid(b.key, "pricetype", c.typ))
	}
	return true
}

// luhnComplete appends the check digit to a 14 digit body.
func luhnComplete(body string) string {
	sum := 0
	for i := len(body) - 1; i >= 0; i-- {
		d := int(body[i] - '0')
		if (len(body)-i)%2 == 1 { // positions that get doubled once the check digit is appended
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return body + fmt.Sprint((10-sum%10)%10)
}

func grosirIMEI(x *sx, b business, biz, outlet, owner uuid.UUID, now time.Time) {
	if x.has(`select 1 from imei_units where business_id = $1`, biz) {
		return
	}
	type unit struct {
		item, serial, status string
	}
	units := []unit{
		{"d11", "490154203237518", "sold"}, {"d11", "356938035643809", "in_stock"}, {"d11", "353879234252633", "in_stock"},
		{"d11", luhnComplete("35693803564381"), "in_stock"}, {"d11", luhnComplete("35387923425264"), "in_stock"},
		{"d12", luhnComplete("86767204061320"), "in_stock"}, {"d12", luhnComplete("86767204061338"), "in_stock"},
		{"d12", luhnComplete("86767204061346"), "in_stock"}, {"d12", luhnComplete("86767204061353"), "returned"},
		{"d13", "LTP-0001", "in_stock"}, {"d13", "LTP-0002", "in_stock"}, {"d13", "LTP-0003", "in_stock"},
	}
	for _, it := range []struct{ key, kind string }{{"d11", "imei"}, {"d12", "imei"}, {"d13", "serial"}} {
		x.do(`insert into imei_variants (business_id, variant_id, kind) values ($1, $2, $3)`, biz, x.variant(b, biz, it.key), it.kind)
	}
	order, line := sid(b.key, "order", "imei1"), sid(b.key, "orderline", "imei1", "0")
	for i, u := range units {
		id := sid(b.key, "imei", u.serial)
		v := x.variant(b, biz, u.item)
		if u.status == "sold" {
			x.do(`insert into imei_units (id, business_id, variant_id, serial, status, outlet_id, reference, sold_order_id, sold_order_line_id, sold_at, created_by)
				values ($1, $2, $3, $4, 'sold', $5, 'DEMO-IMEI', $6, $7, $8, $9)`, id, biz, v, u.serial, outlet, order, line, daysAgo(now, 5).Add(11*time.Hour+20*time.Minute), owner)
			x.do(`insert into imei_order_lines (id, business_id, order_id, order_line_id, variant_id, serial, unit_id, created_by, created_at)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, sid(b.key, "imeiline", u.serial), biz, order, line, v, u.serial, id, owner, daysAgo(now, 5).Add(11*time.Hour+20*time.Minute))
		} else {
			x.do(`insert into imei_units (id, business_id, variant_id, serial, status, outlet_id, reference, created_by)
				values ($1, $2, $3, $4, $5, $6, 'DEMO-IMEI', $7)`, id, biz, v, u.serial, u.status, outlet, owner)
		}
		x.do(`insert into imei_events (id, business_id, unit_id, event, outlet_id, note, actor_id, created_at) values ($1, $2, $3, 'received', $4, 'DEMO-IMEI', $5, $6)`,
			sid(b.key, "imeievent", fmt.Sprint(i), "received"), biz, id, outlet, owner, now.AddDate(0, 0, -30))
		if u.status == "sold" {
			x.do(`insert into imei_events (id, business_id, unit_id, event, order_id, order_line_id, outlet_id, actor_id, created_at) values ($1, $2, $3, 'sold', $4, $5, $6, $7, $8)`,
				sid(b.key, "imeievent", fmt.Sprint(i), "sold"), biz, id, order, line, outlet, owner, daysAgo(now, 5).Add(11*time.Hour+20*time.Minute))
		}
		if u.status == "returned" {
			x.do(`insert into imei_events (id, business_id, unit_id, event, outlet_id, note, actor_id, created_at) values ($1, $2, $3, 'returned', $4, 'Retur pelanggan', $5, $6)`,
				sid(b.key, "imeievent", fmt.Sprint(i), "returned"), biz, id, outlet, owner, now.AddDate(0, 0, -6))
		}
	}
}

// grosirPurchasing is a small purchase flow with the "last cost" method (the cafe uses "average").
func grosirPurchasing(x *sx, b business, biz, outlet, owner uuid.UUID, now time.Time) {
	if x.has(`select 1 from purchase_suppliers where business_id = $1`, biz) {
		return
	}
	x.do(`insert into purchasing_settings (business_id, cost_method) values ($1, 'last') on conflict (business_id) do update set cost_method = 'last'`, biz)
	for _, s := range []struct {
		key, name string
		term      int
	}{{"indo", "PT Sembako Nusantara", 14}, {"minuman", "CV Minuman Segar", 7}, {"elektronik", "PT Gawai Utama", 30}} {
		x.do(`insert into purchase_suppliers (id, business_id, name, contact, phone, term_days) values ($1, $2, $3, 'Sales', '021 555 0201', $4)`,
			sid(b.key, "supplier", s.key), biz, s.name, s.term)
	}
	d1 := x.variant(b, biz, "d1")
	po, rc := sid(b.key, "po", "1"), sid(b.key, "receipt", "1")
	at := now.AddDate(0, 0, -9)
	x.do(`insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, status, total, created_by, created_at, ordered_at)
		values ($1, $2, 'PO-0001', $3, $4, 'received', 280000, $5, $6, $6)`, po, biz, sid(b.key, "supplier", "indo"), outlet, owner, at)
	x.do(`insert into purchase_order_lines (id, business_id, order_id, item_kind, item_id, name, unit, qty, received, unit_cost) values ($1, $2, $3, 'variant', $4, 'Mie Instan Goreng', 'pcs', 100, 100, 2800)`,
		sid(b.key, "poline", "1"), biz, po, d1)
	x.do(`insert into purchase_receipts (id, business_id, number, order_id, supplier_id, outlet_id, total, received_by, received_at) values ($1, $2, 'GR-0001', $3, $4, $5, 280000, $6, $7)`,
		rc, biz, po, sid(b.key, "supplier", "indo"), outlet, owner, at)
	x.do(`insert into purchase_receipt_lines (id, business_id, receipt_id, order_line_id, item_kind, item_id, name, qty, unit_cost, line_total) values ($1, $2, $3, $4, 'variant', $5, 'Mie Instan Goreng', 100, 2800, 280000)`,
		sid(b.key, "receiptline", "1"), biz, rc, sid(b.key, "poline", "1"), d1)
	x.do(`insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at) values ($1, $2, $3, $4, 100, 'purchase', 'purchase_receipt', $5, 'Penerimaan seed demo', $6, $7)`,
		sid(b.key, "stockrecv", "1"), biz, outlet, d1, rc, owner, at)
	x.do(`update stock_balances set on_hand = on_hand + 100 where business_id = $1 and outlet_id = $2 and variant_id = $3`, biz, outlet, d1)
	x.do(`insert into supplier_bills (id, business_id, supplier_id, receipt_id, number, amount, due_date, created_at) values ($1, $2, $3, $4, 'TG-0001', 280000, $5, $6)`,
		sid(b.key, "bill", "1"), biz, sid(b.key, "supplier", "indo"), rc, daysAgo(now, 9).AddDate(0, 0, 14), at)
	x.do(`insert into purchasing_variant_costs (business_id, variant_id, average_cost, last_cost, qty_milli, receipt_id) values ($1, $2, 2800, 2800, 580000, $3)`, biz, d1, rc)
}
