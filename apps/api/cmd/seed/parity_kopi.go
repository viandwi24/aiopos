package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/customers"
)

// parityKopi is the data of Kopi Senja Demo (see docs/qa/seed-spec.md section 10). Each block checks its
// own rows first.
func parityKopi(x *sx, b business, biz uuid.UUID, now time.Time) error {
	outlet := sid(b.key, "outlet", "KSM")
	owner := sid(b.key, "member", "rani")
	today := daysAgo(now, 0)

	kopiDiscountPresets(x, b, biz)
	kopiSettings(x, b, biz)
	custs := kopiCustomers(x, b, biz, now)
	kopiLoyalty(x, b, biz, now, owner)
	groups := kopiCommission(x, b, biz, today)
	kopiTablesAndQR(x, b, biz, outlet, now)
	kopiPurchasing(x, b, biz, outlet, owner, now)
	kopiAttendance(x, b, biz, outlet, now)
	kopiBundles(x, b, biz)
	kopiStorefront(x, b, biz, outlet, now)

	// History: closed by Dewi, Eko and Sari (the commission members).
	rate := func(member uuid.UUID, it hItem) int64 {
		switch member {
		case sid(b.key, "member", "sari"): // Barista
			if it.key == "p14" {
				return groups.baristaProduct
			}
			return groups.barista
		default: // Kasir
			if it.key == "p16" || it.key == "p17" || it.key == "p15" {
				return groups.kasirNonKopi
			}
			return groups.kasir
		}
	}
	// ten debtors: Rina, Anton, Lia and seven of the generated customers; two overdue.
	kc := func(key string) uuid.UUID { return sid(b.key, "customer", key) }
	kasbon := []kasbonSpec{
		{day: 3, customer: kc("rina"), dueDays: 11, repaid: 0},
		{day: 6, customer: kc("anton"), dueDays: 8, repaid: 30},
		{day: 9, customer: kc("lia"), dueDays: 5, repaid: 0},
		{day: 12, customer: kc("c05"), dueDays: 2, repaid: 0},
		{day: 17, customer: kc("c09"), dueDays: -3, repaid: 0}, // overdue
		{day: 23, customer: kc("c14"), dueDays: 14, repaid: 50},
		{day: 30, customer: kc("c21"), dueDays: -10, repaid: 20}, // overdue
		{day: 38, customer: kc("c27"), dueDays: 20, repaid: 0},
		{day: 44, customer: kc("c33"), dueDays: 6, repaid: 0},
		{day: 52, customer: kc("c40"), dueDays: 1, repaid: 0},
	}
	seedHistory(x, b, biz, now, histConfig{
		items: []string{"p2", "p3", "p4", "p6", "p10", "p12", "p13", "p14", "p16", "p17", "p18", "p19", "p20"},
		staff: []string{"dewi", "eko", "sari"}, customers: custs, days: 60, weekday: 7, weekend: 11,
		taxRateBP: int64(b.settings.taxRateBP), kasbon: kasbon, rateFor: rate,
	})
	kopiReviews(x, b, biz, now, owner)
	kopiFinance(x, b, biz, outlet, owner, now)
	return x.err
}

func kopiDiscountPresets(x *sx, b business, biz uuid.UUID) {
	if x.has(`select 1 from discount_presets where business_id = $1`, biz) {
		return
	}
	for i, p := range []struct {
		name, kind, scope string
		value             int64
	}{
		{"Diskon Member (contoh)", "percent", "both", 1000},
		{"Potongan Rp5.000", "amount", "order", 5000},
		{"Promo Akhir Pekan (contoh)", "percent", "order", 1500},
		{"Diskon Karyawan (contoh)", "percent", "line", 2000},
	} {
		x.do(`insert into discount_presets (id, business_id, name, kind, value, scope, sort) values ($1, $2, $3, $4, $5, $6, $7)`,
			sid(b.key, "preset", fmt.Sprint(i)), biz, p.name, p.kind, p.value, p.scope, i)
	}
}

// kopiSettings turns on the advanced receipt options and the reviews (receipts spec).
func kopiSettings(x *sx, b business, biz uuid.UUID) {
	if x.has(`select 1 from business_settings where business_id = $1 and receipt_number_prefix = 'KMG-'`, biz) {
		return
	}
	x.do(`update business_settings set receipt_reviews_enabled = true, receipt_show_total_qty = true, receipt_show_sequence = true,
		receipt_show_points = true, receipt_show_customer_address = true, receipt_show_debt_signature = true, receipt_number_prefix = 'KMG-'
		where business_id = $1`, biz)
}

var firstNames = []string{"Ahmad", "Budi", "Citra", "Dian", "Eka", "Fajar", "Gita", "Hadi", "Indah", "Joko", "Kiki", "Lestari", "Maya", "Nanda",
	"Oki", "Putri", "Rizki", "Sari", "Tia", "Umar", "Vina", "Wati", "Yoga", "Zahra", "Agus", "Bayu", "Dewi", "Evi", "Galih", "Hana"}
var lastNames = []string{"Pratama", "Santoso", "Wijaya", "Lestari", "Hidayat", "Kusuma", "Saputra", "Rahman", "Utami", "Nugroho", "Permana", "Susanto", "Maulana", "Firmansyah"}

// kopiCustomers makes 60 customers (the three of the plan plus 57): ten with debt, six with a limit, a few
// without a phone number, one archived. It returns the ids the history may pick for its sales.
func kopiCustomers(x *sx, b business, biz uuid.UUID, now time.Time) []uuid.UUID {
	var ids []uuid.UUID
	for _, c := range b.customers {
		ids = append(ids, sid(b.key, "customer", c.key))
	}
	limits := map[int]int64{3: 150000, 11: 300000, 25: 500000}
	for i := 1; i <= 57; i++ {
		key := fmt.Sprintf("c%02d", i)
		id := sid(b.key, "customer", key)
		name := firstNames[i%len(firstNames)] + " " + lastNames[(i*5+2)%len(lastNames)]
		var phone *string
		if i%7 != 0 { // some customers have no number
			p, _ := customers.NormalizePhone(fmt.Sprintf("0899 0001 %04d", i))
			phone = &p
		}
		var limit *int64
		if l, ok := limits[i]; ok {
			limit = &l
		}
		var archived *time.Time
		if i == 55 {
			t := now.AddDate(0, 0, -10)
			archived = &t
		}
		note := ""
		if i%9 == 0 {
			note = "Pelanggan langganan"
		}
		x.do(`insert into customers (id, business_id, name, phone, note, receivable_limit, created_at, archived_at)
			values ($1, $2, $3, $4, nullif($5, ''), $6, $7, $8) on conflict (id) do nothing`,
			id, biz, name, phone, note, limit, now.AddDate(0, 0, -90+i), archived)
		if archived == nil {
			ids = append(ids, id)
		}
	}
	// Three customers with points have an address (receipt option "alamat pelanggan").
	for _, c := range []struct{ key, addr string }{{"rina", "Jl. Melati No. 12, Menteng"}, {"anton", "Jl. Kenanga No. 5, Cikini"}, {"lia", "Jl. Anggrek No. 8, Gondangdia"}} {
		x.do(`update customers set address = $3 where business_id = $1 and id = $2 and address is null`, biz, sid(b.key, "customer", c.key), c.addr)
	}
	return ids
}

func kopiLoyalty(x *sx, b business, biz uuid.UUID, now time.Time, owner uuid.UUID) {
	if x.has(`select 1 from loyalty_rewards where business_id = $1`, biz) {
		return
	}
	x.do(`insert into loyalty_settings (business_id) values ($1) on conflict do nothing`, biz)
	x.do(`insert into loyalty_point_rules (id, business_id, scope, category_id, mode, points) values ($1, $2, 'category', $3, 'per_unit', 2)`,
		sid(b.key, "pointrule", "kopi"), biz, sid(b.key, "category", "kopi"))
	x.do(`insert into loyalty_point_rules (id, business_id, scope, product_id, mode, points, amount) values ($1, $2, 'product', $3, 'per_amount', 1, 5000)`,
		sid(b.key, "pointrule", "p4"), biz, sid(b.key, "product", "p4"))
	x.do(`insert into loyalty_rewards (id, business_id, name, variant_id, points_cost) values ($1, $2, 'Kopi gratis', $3, 50)`,
		sid(b.key, "reward", "kopi"), biz, x.variant(b, biz, "p14"))
	x.do(`insert into loyalty_rewards (id, business_id, name, variant_id, points_cost) values ($1, $2, 'Teh gratis', $3, 30)`,
		sid(b.key, "reward", "teh"), biz, x.variant(b, biz, "p15"))
	type entry struct {
		cust, note string
		pts        int
	}
	for i, e := range []entry{
		{"rina", "saldo awal dari buku lama", 100}, {"rina", "Bonus ulang tahun", 20},
		{"anton", "Poin sambutan", 45}, {"lia", "Poin sambutan", 30},
	} {
		c := sid(b.key, "customer", e.cust)
		x.do(`insert into loyalty_points_ledger (id, business_id, customer_id, kind, points, source_key, note, created_by, created_at)
			values ($1, $2, $3, 'adjust', $4, $5, $6, $7, $8)`,
			sid(b.key, "pointledger", fmt.Sprint(i)), biz, c, e.pts, fmt.Sprintf("seed:%s:%d", e.cust, i), e.note, owner, now.AddDate(0, 0, -20+i))
	}
	for _, bal := range []struct {
		cust   string
		pts    int
		active bool
	}{{"rina", 120, true}, {"anton", 45, true}, {"lia", 30, false}} { // Lia is the inactive member with a balance
		x.do(`insert into loyalty_balances (business_id, customer_id, points, lifetime_points, active) values ($1, $2, $3, $3, $4)`,
			biz, sid(b.key, "customer", bal.cust), bal.pts, bal.active)
	}
}

type commissionRates struct{ kasir, kasirNonKopi, barista, baristaProduct int64 }

func kopiCommission(x *sx, b business, biz uuid.UUID, today time.Time) commissionRates {
	r := commissionRates{kasir: 200, kasirNonKopi: 500, barista: 300, baristaProduct: 0}
	if x.has(`select 1 from commission_groups where business_id = $1`, biz) {
		return r
	}
	kasir, barista := sid(b.key, "commgroup", "kasir"), sid(b.key, "commgroup", "barista")
	x.do(`insert into commission_groups (id, business_id, name, rate_bp) values ($1, $2, 'Kasir', 200), ($3, $2, 'Barista', 300)`, kasir, biz, barista)
	x.do(`insert into commission_rules (id, business_id, group_id, scope, target_id, rate_bp) values ($1, $2, $3, 'category', $4, 500)`,
		sid(b.key, "commrule", "kasir-nonkopi"), biz, kasir, sid(b.key, "category", "nonkopi"))
	x.do(`insert into commission_rules (id, business_id, group_id, scope, target_id, rate_bp) values ($1, $2, $3, 'product', $4, 0)`,
		sid(b.key, "commrule", "barista-p14"), biz, barista, sid(b.key, "product", "p14"))
	from := today.AddDate(0, 0, -90)
	for _, m := range []struct {
		key string
		grp uuid.UUID
	}{{"dewi", kasir}, {"eko", kasir}, {"sari", barista}} {
		x.do(`insert into commission_members (id, business_id, membership_id, group_id, valid_from) values ($1, $2, $3, $4, $5)`,
			sid(b.key, "commmember", m.key), biz, sid(b.key, "member", m.key), m.grp, from)
	}
	return r
}

func randomToken() string {
	// The shape the public QR route accepts: 22 base64url characters (16 random bytes), like the API makes them.
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

// kopiTablesAndQR makes the tables, their QR links (one expired) and a product marked sold out.
func kopiTablesAndQR(x *sx, b business, biz, outlet uuid.UUID, now time.Time) {
	if x.has(`select 1 from fnb_tables where business_id = $1`, biz) {
		return
	}
	for i, area := range []string{"Dalam", "Teras"} {
		x.do(`insert into fnb_areas (id, business_id, outlet_id, name, sort) values ($1, $2, $3, $4, $5)`,
			sid(b.key, "area", area), biz, outlet, area, i)
	}
	for i := 1; i <= 6; i++ {
		area := "Dalam"
		if i > 4 {
			area = "Teras"
		}
		tid := sid(b.key, "table", fmt.Sprint(i))
		x.do(`insert into fnb_tables (id, business_id, outlet_id, area_id, name, seats, sort) values ($1, $2, $3, $4, $5, $6, $7)`,
			tid, biz, outlet, sid(b.key, "area", area), fmt.Sprintf("Meja %d", i), 2+i%3*2, i)
		rotated := now.Add(-10 * time.Minute)
		if i == 6 {
			rotated = now.Add(-30 * time.Hour) // expired: the lifetime below is 3 hours
		}
		x.do(`insert into fnb_qr_tables (id, business_id, table_id, token, rotated_at) values ($1, $2, $3, $4, $5)`,
			sid(b.key, "qrtable", fmt.Sprint(i)), biz, tid, randomToken(), rotated)
	}
	x.do(`insert into fnb_qr_settings (business_id, accepting, token_ttl_hours, pay_mode, category_filter) values ($1, true, 3, 'now', false)
		on conflict (business_id) do update set token_ttl_hours = 3, pay_mode = 'now'`, biz)
	x.do(`insert into fnb_qr_sold_out (business_id, product_id) values ($1, $2) on conflict do nothing`, biz, sid(b.key, "product", "p20"))
}

func kopiPurchasing(x *sx, b business, biz, outlet, owner uuid.UUID, now time.Time) {
	if x.has(`select 1 from purchase_suppliers where business_id = $1`, biz) {
		return
	}
	x.do(`insert into purchasing_settings (business_id, cost_method) values ($1, 'average') on conflict (business_id) do update set cost_method = 'average'`, biz)
	suppliers := []struct {
		key, name, contact, phone string
		term                      int
	}{
		{"kopijaya", "CV Kopi Jaya", "Pak Hendra", "021 555 0101", 14},
		{"gulamanis", "PT Gula Manis", "Bu Ratna", "021 555 0102", 7},
		{"tehnusantara", "UD Teh Nusantara", "Pak Slamet", "021 555 0103", 0},
		{"susu", "Toko Susu Segar", "Bu Wati", "021 555 0104", 30},
		{"kemasan", "CV Kemasan Prima", "Pak Anwar", "021 555 0105", 14},
	}
	for _, s := range suppliers {
		x.do(`insert into purchase_suppliers (id, business_id, name, contact, phone, term_days) values ($1, $2, $3, $4, $5, $6)`,
			sid(b.key, "supplier", s.key), biz, s.name, s.contact, s.phone, s.term)
	}
	sup := func(k string) uuid.UUID { return sid(b.key, "supplier", k) }

	// PO-0001: milk from CV Kopi Jaya, three receipts at three prices (moving average shows).
	po1, p24 := sid(b.key, "po", "1"), x.variant(b, biz, "p24")
	x.do(`insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, status, total, created_by, created_at, ordered_at)
		values ($1, $2, 'PO-0001', $3, $4, 'received', 640000, $5, $6, $6)`, po1, biz, sup("kopijaya"), outlet, owner, now.AddDate(0, 0, -22))
	x.do(`insert into purchase_order_lines (id, business_id, order_id, item_kind, item_id, name, unit, qty, received, unit_cost)
		values ($1, $2, $3, 'variant', $4, 'Susu UHT 1 L', 'dus', 40, 40, 16000)`, sid(b.key, "poline", "1"), biz, po1, p24)
	type rc struct {
		n         int
		qty, cost int64
		ago       int
	}
	var avgQty, avgSum int64 = 30, 30 * 16000 // the opening stock counts at its cost
	for _, r := range []rc{{1, 10, 16000, 20}, {2, 10, 17000, 11}, {3, 20, 18000, 4}} {
		rid := sid(b.key, "receipt", fmt.Sprint(r.n))
		at := now.AddDate(0, 0, -r.ago)
		x.do(`insert into purchase_receipts (id, business_id, number, order_id, supplier_id, outlet_id, total, received_by, received_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, rid, biz, fmt.Sprintf("GR-%04d", r.n), po1, sup("kopijaya"), outlet, r.qty*r.cost, owner, at)
		x.do(`insert into purchase_receipt_lines (id, business_id, receipt_id, order_line_id, item_kind, item_id, name, qty, unit_cost, line_total)
			values ($1, $2, $3, $4, 'variant', $5, 'Susu UHT 1 L', $6, $7, $8)`, sid(b.key, "receiptline", fmt.Sprint(r.n)), biz, rid, sid(b.key, "poline", "1"), p24, r.qty, r.cost, r.qty*r.cost)
		x.do(`insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at)
			values ($1, $2, $3, $4, $5, 'purchase', 'purchase_receipt', $6, 'Penerimaan seed demo', $7, $8)`, sid(b.key, "stockrecv", fmt.Sprint(r.n)), biz, outlet, p24, r.qty, rid, owner, at)
		x.do(`update stock_balances set on_hand = on_hand + $4 where business_id = $1 and outlet_id = $2 and variant_id = $3`, biz, outlet, p24, r.qty)
		x.do(`insert into supplier_bills (id, business_id, supplier_id, receipt_id, number, amount, due_date, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8)`,
			sid(b.key, "bill", fmt.Sprint(r.n)), biz, sup("kopijaya"), rid, fmt.Sprintf("TG-%04d", r.n), r.qty*r.cost, daysAgo(now, r.ago).AddDate(0, 0, 14), at)
		avgSum += r.qty * r.cost
		avgQty += r.qty
	}
	// bill 1 is overdue (6 days), bill 2 falls due in 3 days, bill 3 in 10 days.

	// PO-0002: sugar from PT Gula Manis, partly received and paid in cash.
	po2, p25 := sid(b.key, "po", "2"), x.variant(b, biz, "p25")
	x.do(`insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, status, total, created_by, created_at, ordered_at)
		values ($1, $2, 'PO-0002', $3, $4, 'partial', 435000, $5, $6, $6)`, po2, biz, sup("gulamanis"), outlet, owner, now.AddDate(0, 0, -8))
	x.do(`insert into purchase_order_lines (id, business_id, order_id, item_kind, item_id, name, unit, qty, received, unit_cost)
		values ($1, $2, $3, 'variant', $4, 'Gula Pasir 1 kg', 'kg', 30, 10, 14500)`, sid(b.key, "poline", "2"), biz, po2, p25)
	r4 := sid(b.key, "receipt", "4")
	at4 := now.AddDate(0, 0, -5)
	x.do(`insert into purchase_receipts (id, business_id, number, order_id, supplier_id, outlet_id, total, received_by, received_at)
		values ($1, $2, 'GR-0004', $3, $4, $5, 145000, $6, $7)`, r4, biz, po2, sup("gulamanis"), outlet, owner, at4)
	x.do(`insert into purchase_receipt_lines (id, business_id, receipt_id, order_line_id, item_kind, item_id, name, qty, unit_cost, line_total)
		values ($1, $2, $3, $4, 'variant', $5, 'Gula Pasir 1 kg', 10, 14500, 145000)`, sid(b.key, "receiptline", "4"), biz, r4, sid(b.key, "poline", "2"), p25)
	x.do(`insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at)
		values ($1, $2, $3, $4, 10, 'purchase', 'purchase_receipt', $5, 'Penerimaan seed demo', $6, $7)`, sid(b.key, "stockrecv", "4"), biz, outlet, p25, r4, owner, at4)
	x.do(`update stock_balances set on_hand = on_hand + 10 where business_id = $1 and outlet_id = $2 and variant_id = $3`, biz, outlet, p25)
	x.do(`insert into supplier_bills (id, business_id, supplier_id, receipt_id, number, amount, paid, due_date, created_at) values ($1, $2, $3, $4, 'TG-0004', 145000, 145000, $5, $6)`,
		sid(b.key, "bill", "4"), biz, sup("gulamanis"), r4, daysAgo(now, 5).AddDate(0, 0, 7), at4)
	x.do(`insert into supplier_payments (id, business_id, bill_id, supplier_id, amount, method, paid_at, note, created_by) values ($1, $2, $3, $4, 145000, 'cash', $5, 'Lunas tunai', $6)`,
		sid(b.key, "billpay", "4"), biz, sid(b.key, "bill", "4"), sup("gulamanis"), at4, owner)
	// PO-0003 ordered (nothing received), PO-0004 a draft.
	x.do(`insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, status, total, created_by, created_at, ordered_at, expected_date)
		values ($1, $2, 'PO-0003', $3, $4, 'ordered', 180000, $5, $6, $6, $7)`, sid(b.key, "po", "3"), biz, sup("tehnusantara"), outlet, owner, now.AddDate(0, 0, -1), daysAgo(now, 0).AddDate(0, 0, 3))
	x.do(`insert into purchase_order_lines (id, business_id, order_id, item_kind, item_id, name, unit, qty, unit_cost) values ($1, $2, $3, 'variant', $4, 'Teh Celup Box', 'box', 20, 9000)`,
		sid(b.key, "poline", "3"), biz, sid(b.key, "po", "3"), x.variant(b, biz, "p26"))
	x.do(`insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, status, total, created_by) values ($1, $2, 'PO-0004', $3, $4, 'draft', 0, $5)`,
		sid(b.key, "po", "4"), biz, sup("kemasan"), outlet, owner)

	// moving average of Susu UHT and the last cost of sugar
	x.do(`insert into purchasing_variant_costs (business_id, variant_id, average_cost, last_cost, qty_milli, receipt_id) values ($1, $2, $3, 18000, $4, $5)`,
		biz, p24, (avgSum+avgQty/2)/avgQty, avgQty*1000, sid(b.key, "receipt", "3"))
	x.do(`insert into purchasing_variant_costs (business_id, variant_id, average_cost, last_cost, qty_milli, receipt_id) values ($1, $2, 14100, 14500, 50000, $3)`, biz, p25, r4)

	// Returns: PR-0001 settled on a bill (2 x 16.000 on the oldest open bill), PR-0002 a credit note, PR-0003 a draft.
	ret1 := sid(b.key, "return", "1")
	rat := now.AddDate(0, 0, -3)
	// A sent return is frozen by a trigger (migration 0067), so each is made as a draft, given its lines, then sent.
	x.do(`insert into purchase_returns (id, business_id, number, supplier_id, outlet_id, status, note, total, created_by)
		values ($1, $2, 'PR-0001', $3, $4, 'draft', 'Kemasan penyok', 32000, $5)`, ret1, biz, sup("kopijaya"), outlet, owner)
	x.do(`insert into purchase_return_lines (id, business_id, return_id, variant_id, name, qty, unit_cost, line_total) values ($1, $2, $3, $4, 'Susu UHT 1 L', 2, 16000, 32000)`,
		sid(b.key, "returnline", "1"), biz, ret1, p24)
	x.do(`update purchase_returns set status = 'sent', settlement = 'bill', sent_at = $3 where business_id = $1 and id = $2`, biz, ret1, rat)
	x.do(`insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at)
		values ($1, $2, $3, $4, -2, 'purchase_return', 'purchase_return', $5, 'Retur seed demo', $6, $7)`, sid(b.key, "stockret", "1"), biz, outlet, p24, ret1, owner, rat)
	x.do(`update stock_balances set on_hand = on_hand - 2 where business_id = $1 and outlet_id = $2 and variant_id = $3`, biz, outlet, p24)
	x.do(`insert into supplier_credits (id, business_id, supplier_id, return_id, number, amount, used) values ($1, $2, $3, $4, 'NK-0001', 32000, 32000)`,
		sid(b.key, "credit", "1"), biz, sup("kopijaya"), ret1)
	x.do(`insert into supplier_payments (id, business_id, bill_id, supplier_id, amount, method, paid_at, note, created_by) values ($1, $2, $3, $4, 32000, 'credit', $5, 'Nota kredit NK-0001', $6)`,
		sid(b.key, "billpay", "credit1"), biz, sid(b.key, "bill", "1"), sup("kopijaya"), rat, owner)
	x.do(`insert into supplier_credit_uses (id, business_id, credit_id, bill_id, payment_id, amount, created_by) values ($1, $2, $3, $4, $5, 32000, $6)`,
		sid(b.key, "credituse", "1"), biz, sid(b.key, "credit", "1"), sid(b.key, "bill", "1"), sid(b.key, "billpay", "credit1"), owner)
	x.do(`update supplier_bills set paid = 32000 where business_id = $1 and id = $2`, biz, sid(b.key, "bill", "1"))

	ret2 := sid(b.key, "return", "2")
	x.do(`insert into purchase_returns (id, business_id, number, supplier_id, outlet_id, status, note, total, created_by)
		values ($1, $2, 'PR-0002', $3, $4, 'draft', 'Karung sobek', 29000, $5)`, ret2, biz, sup("gulamanis"), outlet, owner)
	x.do(`insert into purchase_return_lines (id, business_id, return_id, variant_id, name, qty, unit_cost, line_total) values ($1, $2, $3, $4, 'Gula Pasir 1 kg', 2, 14500, 29000)`,
		sid(b.key, "returnline", "2"), biz, ret2, p25)
	x.do(`update purchase_returns set status = 'sent', settlement = 'credit', sent_at = $3 where business_id = $1 and id = $2`, biz, ret2, now.AddDate(0, 0, -2))
	x.do(`insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at)
		values ($1, $2, $3, $4, -2, 'purchase_return', 'purchase_return', $5, 'Retur seed demo', $6, $7)`, sid(b.key, "stockret", "2"), biz, outlet, p25, ret2, owner, now.AddDate(0, 0, -2))
	x.do(`update stock_balances set on_hand = on_hand - 2 where business_id = $1 and outlet_id = $2 and variant_id = $3`, biz, outlet, p25)
	x.do(`insert into supplier_credits (id, business_id, supplier_id, return_id, number, amount) values ($1, $2, $3, $4, 'NK-0002', 29000)`,
		sid(b.key, "credit", "2"), biz, sup("gulamanis"), ret2)
	ret3 := sid(b.key, "return", "3")
	x.do(`insert into purchase_returns (id, business_id, number, supplier_id, outlet_id, status, total, created_by) values ($1, $2, 'PR-0003', $3, $4, 'draft', 16000, $5)`,
		ret3, biz, sup("kopijaya"), outlet, owner)
	x.do(`insert into purchase_return_lines (id, business_id, return_id, variant_id, name, qty, unit_cost, line_total) values ($1, $2, $3, $4, 'Susu UHT 1 L', 1, 16000, 16000)`,
		sid(b.key, "returnline", "3"), biz, ret3, p24)
}

func kopiAttendance(x *sx, b business, biz, outlet uuid.UUID, now time.Time) {
	if x.has(`select 1 from staff_attendance_settings where business_id = $1`, biz) {
		return
	}
	x.do(`insert into staff_attendance_settings (business_id, attendance_radius_m) values ($1, 100)`, biz)
	// A sample point (not a real address) for the first outlet; the archived outlet has none, so
	// "Lokasi tidak diperiksa" can be seen there.
	x.do(`insert into staff_attendance_locations (business_id, outlet_id, latitude, longitude) values ($1, $2, -6.1951, 106.8341)`, biz, outlet)

	member := func(k string) uuid.UUID { return sid(b.key, "member", k) }
	for d := -7; d <= 7; d++ {
		day := daysAgo(now, -d) // d days from today
		for _, k := range []string{"rani", "budi", "sari", "dewi"} {
			if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
				continue
			}
			x.do(`insert into staff_attendance_schedules (id, business_id, membership_id, work_date, start_time, end_time) values ($1, $2, $3, $4, '08:00', '16:00')`,
				sid(b.key, "sched", k, day.Format("2006-01-02")), biz, member(k), day.Format("2006-01-02"))
		}
		x.do(`insert into staff_attendance_schedules (id, business_id, membership_id, work_date, start_time, end_time) values ($1, $2, $3, $4, '22:00', '06:00')`,
			sid(b.key, "sched", "eko", day.Format("2006-01-02")), biz, member("eko"), day.Format("2006-01-02"))
	}
	yest := daysAgo(now, 1)
	at := func(base time.Time, hh, mm int) time.Time {
		return base.Add(time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute)
	}
	type ev struct {
		who, kind string
		t         time.Time
		dist      *int
	}
	d40, d180, d12 := 40, 180, 12
	for i, e := range []ev{
		{"dewi", "clock_in", at(yest, 8, 2), &d40}, {"dewi", "clock_out", at(yest, 17, 30), nil}, // overtime 90 minutes
		{"budi", "clock_in", at(yest, 8, 5), &d180}, {"budi", "clock_out", at(yest, 16, 0), nil}, // outside the radius
		{"sari", "clock_in", at(yest, 8, 10), nil}, {"sari", "clock_out", at(yest, 16, 5), nil}, // no location sent
		{"rani", "clock_in", at(yest, 8, 0), &d12}, {"rani", "clock_out", at(yest, 16, 0), nil},
		{"eko", "clock_in", at(yest.AddDate(0, 0, -1), 22, 0), &d12}, {"eko", "clock_out", at(yest, 7, 15), nil}, // night shift, overtime 75 minutes
	} {
		var outside *bool
		if e.dist != nil {
			o := *e.dist > 100
			outside = &o
		}
		x.do(`insert into staff_attendance_events (id, business_id, outlet_id, membership_id, kind, device_time, effective_at, source, created_by, distance_m, outside_radius)
			values ($1, $2, $3, $4, $5, $6, $6, 'device', $4, $7, $8)`,
			sid(b.key, "attevent", fmt.Sprint(i)), biz, outlet, member(e.who), e.kind, e.t, e.dist, outside)
	}
}

func kopiBundles(x *sx, b business, biz uuid.UUID) {
	defer kopiBundleVersions(x, b, biz)
	if x.has(`select 1 from bundles_products where business_id = $1`, biz) {
		return
	}
	type comp struct {
		item string
		qty  int
	}
	for _, p := range []struct {
		key   string
		comps []comp
	}{
		{"p21", []comp{{"p1", 2}, {"p5", 1}}},
		{"p22", []comp{{"p5", 1}, {"p15", 1}}},
		{"p23", []comp{{"p1", 4}, {"p5", 2}, {"p15", 2}}},
	} {
		x.do(`insert into bundles_products (business_id, product_id) values ($1, $2)`, biz, sid(b.key, "product", p.key))
		for i, c := range p.comps {
			x.do(`insert into bundles_items (business_id, product_id, component_variant_id, qty, sort) values ($1, $2, $3, $4, $5)`,
				biz, sid(b.key, "product", p.key), x.variant(b, biz, c.item), c.qty, i)
		}
	}
}

// kopiBundleVersions gives every bundle without one its content version 1 (migration 0066), the way the bundles
// module writes it on save: the items as they are now, valid from the bundle's creation. Safe to run again.
func kopiBundleVersions(x *sx, b business, biz uuid.UUID) {
	x.do(`insert into bundles_versions (id, business_id, product_id, version, removed, valid_from)
		select uuidv7(), p.business_id, p.product_id, 1, false, p.created_at from bundles_products p
		where p.business_id = $1 and not exists (select 1 from bundles_versions v where v.business_id = p.business_id and v.product_id = p.product_id)`, biz)
	x.do(`insert into bundles_version_items (business_id, version_id, component_variant_id, qty, sort)
		select i.business_id, v.id, i.component_variant_id, i.qty, i.sort
		from bundles_items i
		join bundles_versions v on v.business_id = i.business_id and v.product_id = i.product_id and v.version = 1
		where i.business_id = $1 and not exists (select 1 from bundles_version_items vi where vi.business_id = v.business_id and vi.version_id = v.id)`, biz)
}

func kopiStorefront(x *sx, b business, biz, outlet uuid.UUID, now time.Time) {
	if x.has(`select 1 from storefront_settings where business_id = $1`, biz) {
		return
	}
	x.do(`insert into storefront_settings (business_id, slug, outlet_id, enabled, accepting, store_name, tagline, description, opens_text,
			pay_qris, pay_transfer, pay_cod, transfer_info, ship_pickup, ship_courier, ship_own, origin_city, link_title, link_bio, latitude, longitude)
		values ($1, 'kopi-kenangan-demo', $2, true, true, 'Kopi Kenangan Demo', 'Kopi enak, dekat di hati',
			'Toko demo untuk uji coba. Data dan rekening di sini contoh, bukan nyata.', 'Setiap hari 08.00 sampai 21.00 WIB',
			true, true, true, 'Transfer ke rekening contoh (bukan rekening nyata)', true, true, true, 'Bandung', 'Kopi Kenangan Demo', 'Pesan kopi dari rumah', -6.9175, 107.6191)`, biz, outlet)
	prods := []string{"p1", "p2", "p3", "p4", "p5", "p12", "p13", "p14", "p15", "p16", "p17", "p27"} // p27 has no stock
	for i, k := range prods {
		x.do(`insert into storefront_products (business_id, product_id, description, weight_g, sort) values ($1, $2, $3, $4, $5)`,
			biz, sid(b.key, "product", k), "Dibuat segar setiap hari", 300+i*20, i)
	}
	for i, r := range []struct {
		city string
		fee  int64
		eta  int
	}{{"Bandung", 12000, 1}, {"Cimahi", 15000, 2}, {"Lembang", 20000, 2}} { // sample fees, not real rates ("contoh")
		x.do(`insert into storefront_rates (id, business_id, city, fee, eta_days) values ($1, $2, $3, $4, $5)`,
			sid(b.key, "rate", fmt.Sprint(i)), biz, r.city, r.fee, r.eta)
	}
	for i, l := range []struct{ kind, label, url string }{
		{"store", "Toko online", "https://toko.contoh.invalid/kopi-kenangan-demo"},
		{"social", "Instagram", "https://instagram.com/kopikenangan.demo"},
		{"custom", "WhatsApp", "https://wa.me/628990000000"},
	} {
		x.do(`insert into storefront_links (id, business_id, kind, label, url, sort) values ($1, $2, $3, $4, $5, $6)`,
			sid(b.key, "link", fmt.Sprint(i)), biz, l.kind, l.label, l.url, i)
	}

	type so struct {
		status, pay, payStatus, fulfil, city string
		items                                []string
		ago                                  int
	}
	orders := []so{
		{"awaiting_payment", "transfer", "unpaid", "courier", "Bandung", []string{"p1", "p5"}, 0},
		{"confirmed", "qris", "paid", "pickup", "", []string{"p2", "p12"}, 1},
		{"processing", "qris", "paid", "courier", "Cimahi", []string{"p3", "p13", "p5"}, 2},
		{"shipped", "transfer", "paid", "courier", "Lembang", []string{"p1", "p14"}, 3},
		{"delivered", "qris", "paid", "courier", "Bandung", []string{"p4"}, 5},
		{"completed", "cod", "paid", "own_courier", "Bandung", []string{"p1", "p2"}, 8},
		{"completed", "qris", "paid", "pickup", "", []string{"p15", "p16"}, 12},
		{"cancelled", "transfer", "unpaid", "courier", "Cimahi", []string{"p17"}, 6},
		{"returned", "qris", "paid", "courier", "Lembang", []string{"p3"}, 15},
	}
	fees := map[string]int64{"Bandung": 12000, "Cimahi": 15000, "Lembang": 20000}
	for i, o := range orders {
		id := sid(b.key, "sforder", fmt.Sprint(i))
		at := now.AddDate(0, 0, -o.ago)
		var goods int64
		type ln struct {
			key string
			qty int
		}
		var lines []ln
		for j, k := range o.items {
			it := itemOf(b, k)
			qty := 1 + (i+j)%2
			lines = append(lines, ln{k, qty})
			goods += it.price * int64(qty)
		}
		ship := int64(0)
		if o.fulfil == "courier" || o.fulfil == "own_courier" {
			ship = fees[o.city]
		}
		hash := sha256.Sum256([]byte(randomToken()))
		x.do(`insert into storefront_orders (id, business_id, outlet_id, code, token_hash, status, fulfillment, pay_method, payment_status, goods_total, shipping_fee, total,
				bill_id, note, created_at, status_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15)`,
			id, biz, outlet, fmt.Sprintf("KK-%04d", i+1), hex.EncodeToString(hash[:]), o.status, o.fulfil, o.pay, o.payStatus, goods, ship, goods+ship,
			sid(b.key, "sfbill", fmt.Sprint(i)), "Pesanan contoh", at)
		for j, l := range lines {
			it := itemOf(b, l.key)
			x.do(`insert into storefront_order_lines (id, business_id, order_id, line_no, variant_id, product_id, product_name, category_id, qty, unit_price, gross)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
				sid(b.key, "sfline", fmt.Sprint(i), fmt.Sprint(j)), biz, id, j, x.variant(b, biz, l.key), sid(b.key, "product", l.key), it.name,
				sid(b.key, "category", it.category), l.qty, it.price, it.price*int64(l.qty))
		}
		phone := fmt.Sprintf("0899 0002 %04d", i+1)
		addr := ""
		if o.city != "" {
			addr = "Jl. Contoh No. " + fmt.Sprint(i+1)
		}
		x.do(`insert into storefront_buyers (business_id, order_id, recipient, phone, address, city, created_at) values ($1, $2, $3, $4, nullif($5, ''), nullif($6, ''), $7)`,
			biz, id, firstNames[(i*3)%len(firstNames)]+" "+lastNames[i%len(lastNames)], phone, addr, o.city, at)
		x.do(`insert into storefront_order_events (id, business_id, order_id, kind, to_status, created_at) values ($1, $2, $3, 'created', 'awaiting_payment', $4)`,
			sid(b.key, "sfevent", fmt.Sprint(i), "0"), biz, id, at)
		if o.status != "awaiting_payment" {
			x.do(`insert into storefront_order_events (id, business_id, order_id, kind, from_status, to_status, created_at) values ($1, $2, $3, 'status', 'awaiting_payment', $4, $5)`,
				sid(b.key, "sfevent", fmt.Sprint(i), "1"), biz, id, o.status, at.Add(time.Hour))
		}
		if o.status == "shipped" || o.status == "delivered" || o.status == "returned" {
			ss := "in_transit"
			if o.status == "delivered" {
				ss = "delivered"
			}
			x.do(`insert into storefront_shipments (id, business_id, order_id, kind, provider_code, courier_name, service, fee, sample, weight_g, tracking_no, provider_ref, status)
				values ($1, $2, $3, 'provider', 'mock', 'Kurir Tiruan', 'Reguler', $4, true, 600, $5, $6, $7)`,
				sid(b.key, "sfship", fmt.Sprint(i)), biz, id, ship, fmt.Sprintf("MOCK%08d", i+1), fmt.Sprintf("MOCK-REF-%06d", i+1), ss)
		}
	}
}

func itemOf(b business, key string) item {
	for _, it := range b.items {
		if it.key == key {
			return it
		}
	}
	panic("seed plan has no item " + key)
}

// kopiReviews adds 25 reviews on paid orders of the last 30 days: stars 5:10 4:7 3:4 2:2 1:2, two 1-star
// hidden as fake.
func kopiReviews(x *sx, b business, biz uuid.UUID, now time.Time, owner uuid.UUID) {
	if x.err != nil || x.has(`select 1 from receipt_reviews where business_id = $1`, biz) {
		return
	}
	rows, err := x.tx.Query(x.ctx, `select id, created_at from orders where business_id = $1 and status in ('paid', 'partially_refunded')
		and created_at >= $2 order by created_at desc`, biz, now.AddDate(0, 0, -30))
	if err != nil {
		x.err = err
		return
	}
	type ord struct {
		id uuid.UUID
		at time.Time
	}
	var all []ord
	for rows.Next() {
		var o ord
		if err := rows.Scan(&o.id, &o.at); err != nil {
			rows.Close()
			x.err = err
			return
		}
		all = append(all, o)
	}
	rows.Close()
	var recent, older []ord
	for _, o := range all {
		if o.at.After(now.AddDate(0, 0, -7)) {
			recent = append(recent, o)
		} else {
			older = append(older, o)
		}
	}
	if len(recent) < 4 || len(older) < 21 {
		return // not enough history to spread them: nothing is better than a wrong spread
	}
	pick := append(append([]ord{}, recent[:4]...), nil...)
	step := len(older) / 21
	for i := 0; i < 21; i++ {
		pick = append(pick, older[i*step])
	}
	stars := []int{5, 4, 5, 3, 5, 4, 1, 5, 2, 4, 5, 3, 4, 5, 1, 5, 4, 3, 5, 2, 4, 5, 3, 5, 4}
	comments := map[int][]string{5: {"Kopinya enak", "Pelayanan ramah", "Tempatnya nyaman"}, 4: {"Enak, harga pas", "Lumayan, nanti balik lagi"},
		3: {"Antre agak lama"}, 2: {"Kopi kurang panas"}, 1: {"Pesanan salah"}}
	nick := []string{"Budi", "Sari"}
	hidden := 0
	for i, o := range pick {
		comment, nickname := "", ""
		if i%5 == 0 || i%5 == 2 || i%5 == 4 {
			c := comments[stars[i]]
			comment = c[i%len(c)]
		}
		if i%5 < 2 {
			nickname = nick[i%2]
		}
		var hat *time.Time
		var reason *string
		var by *uuid.UUID
		if stars[i] == 1 && hidden < 2 {
			hidden++
			t, r := o.at.Add(24*time.Hour), "Ulasan palsu"
			hat, reason, by = &t, &r, &owner
		}
		x.do(`insert into receipt_reviews (id, business_id, order_id, rating, comment, nickname, created_at, hidden_at, hidden_reason, hidden_by)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, sid(b.key, "review", fmt.Sprint(i)), biz, o.id, stars[i], comment, nickname, o.at.Add(time.Hour), hat, reason, by)
	}
}

// kopiFinance adds the 13 finance rows of the finance spec in the current month (dates after today fall
// in the month before) and the reversal.
func kopiFinance(x *sx, b business, biz, outlet, owner uuid.UUID, now time.Time) {
	if x.err != nil || x.has(`select 1 from finance_entries where business_id = $1`, biz) {
		return
	}
	today := daysAgo(now, 0)
	date := func(day int) time.Time {
		d := time.Date(today.Year(), today.Month(), day, 0, 0, 0, 0, today.Location())
		if d.After(today) {
			d = d.AddDate(0, -1, 0)
		}
		return d
	}
	cat := func(name string) uuid.UUID {
		return x.uuidOf(`select id from finance_categories where business_id = $1 and name = $2`, biz, name)
	}
	type fe struct {
		key, kind, cat, note string
		amount               int64
		day                  int
	}
	entries := []fe{
		{"sewa", "expense", "Sewa", "Sewa tempat bulan ini", 3500000, 1},
		{"listrik", "expense", "Listrik dan air", "Listrik", 650000, 5},
		{"air", "expense", "Listrik dan air", "Air", 180000, 12},
		{"gaji1", "expense", "Gaji", "Gaji kasir", 1800000, 25},
		{"gaji2", "expense", "Gaji", "Gaji barista", 1600000, 25},
		{"bahan1", "expense", "Bahan dan belanja", "Belanja susu dan gula", 420000, 3},
		{"bahan2", "expense", "Bahan dan belanja", "Belanja bahan", 275000, 8},
		{"bahan3", "expense", "Bahan dan belanja", "Belanja bahan (dicatat ulang)", 310000, 8},
		{"transport", "expense", "Transport", "Ongkos antar", 90000, 10},
		{"lain", "expense", "Lain-lain", "Perlengkapan kebersihan", 45000, 14},
		{"parkir", "income", "Pemasukan lain", "Sewa tempat parkir", 250000, 15},
		{"kardus", "income", "Pemasukan lain", "Jual kardus bekas", 125000, 17},
	}
	for _, e := range entries {
		x.do(`insert into finance_entries (id, business_id, outlet_id, kind, category_id, amount, occurred_on, note, created_by, created_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			sid(b.key, "fin", e.key), biz, outlet, e.kind, cat(e.cat), e.amount, date(e.day), e.note, owner, date(e.day).Add(9*time.Hour))
	}
	// The wrong amount (275.000) is reversed with a reason; the entry above it (310.000) is the correction.
	x.do(`insert into finance_entries (id, business_id, outlet_id, kind, category_id, amount, occurred_on, note, created_by, voids_entry_id, created_at)
		values ($1, $2, $3, 'expense', $4, 275000, $5, 'salah catat jumlah', $6, $7, $8)`,
		sid(b.key, "fin", "bahan2-void"), biz, outlet, cat("Bahan dan belanja"), date(8), owner, sid(b.key, "fin", "bahan2"), date(8).Add(10*time.Hour))
}
