package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
)

// The order history of the parity demo: 60 days of cash, QRIS (mock), card, transfer, mixed, kasbon,
// voided and refunded orders, one closed shift per day. Totals and refunds come from sales/money (the
// application's own arithmetic), so the reports add up. Orders carry the rates the business has now:
// the history is a snapshot like any order. Sales of the history do not move stock, so the stock numbers
// of the catalog stay what the products say (the history uses goods without stock tracking, except the
// retail shop where stock is set by the opening balance).

// queue collects statements and sends them in one round trip.
func (x *sx) queue(b *pgx.Batch, sql string, args ...any) { b.Queue(sql, args...) }

func (x *sx) flush(b *pgx.Batch) {
	if x.err != nil || b.Len() == 0 {
		return
	}
	br := x.tx.SendBatch(x.ctx, b)
	defer br.Close()
	for i := 0; i < b.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			x.err = fmt.Errorf("history statement %d (%s): %w", i, firstLine(b.QueuedQueries[i].SQL), err)
			return
		}
	}
}

type hItem struct {
	key       string
	product   uuid.UUID
	variant   uuid.UUID
	name      string
	category  *uuid.UUID
	price     int64
	cost      int64
	taxExempt bool
	service   bool
}

// histConfig describes how a business's history looks.
type histConfig struct {
	items     []string // product keys sold by the random orders
	staff     []string // member keys that close orders (the first one opens the shifts)
	customers []uuid.UUID
	days      int
	weekday   int // orders on a weekday
	weekend   int
	taxes     []money.TaxInput // empty: use the business tax rate
	taxNames  []string
	taxRateBP int64
	fees      []feeSpec
	kasbon    []kasbonSpec
	specials  []orderSpec
	// rateFor gives the commission rate (basis points) of a member for a product; nil: no commission.
	rateFor func(member uuid.UUID, it hItem) int64
}

type feeSpec struct {
	name    string
	kind    string
	value   int64
	taxable bool
}

type kasbonSpec struct {
	day      int // days ago the sale happened
	customer uuid.UUID
	dueDays  int // due date, days from today (negative: overdue)
	repaid   int // percent of the debt already repaid
}

type lineSpec struct {
	item string
	qty  int
}

type orderSpec struct {
	key      string
	day      int
	hour     int
	minute   int
	staff    int
	lines    []lineSpec
	customer *uuid.UUID
	pay      string // cash, qris, card, transfer, mixed, kasbon
	discount bool   // 10% on the first line
	void     bool
	refund   bool
	kasbon   *kasbonSpec
}

type builtOrder struct {
	spec    orderSpec
	id      uuid.UUID
	number  string
	at      time.Time
	staffID uuid.UUID
	lines   []builtLine
	res     money.OrderResult
	in      money.OrderInput
	charges []byte
	cashIn  int64
	cashOut int64
}

type builtLine struct {
	id   uuid.UUID
	it   hItem
	qty  int
	disc *money.Discount
}

// seedHistory writes the shifts and orders of one business. It does nothing when the history is there.
func seedHistory(x *sx, b business, biz uuid.UUID, now time.Time, cfg histConfig) map[string]uuid.UUID {
	made := map[string]uuid.UUID{}
	if x.err != nil || x.has(`select 1 from orders where business_id = $1 and number like 'H-%'`, biz) {
		return made
	}
	outlet := firstOutlet(b, biz)
	owner := sid(b.key, "member", b.owner)
	staff := make([]uuid.UUID, len(cfg.staff))
	for i, k := range cfg.staff {
		staff[i] = sid(b.key, "member", k)
	}

	// The device and drawer the history belongs to: revoked at once, with a hash of random bytes that is
	// never kept, so nobody can sign in with it.
	var junk [32]byte
	_, _ = rand.Read(junk[:])
	hash := sha256.Sum256(junk[:])
	device := sid(b.key, "device", "history")
	drawer := sid(b.key, "drawer", "history")
	x.do(`insert into devices (id, business_id, outlet_id, code, name, role, platform, token_hash, paired_by, revoked_at)
		values ($1, $2, $3, 'K9', 'Riwayat seed (tidak dipakai)', 'cashier', 'web', $4, $5, now()) on conflict (id) do nothing`,
		device, biz, outlet, hex.EncodeToString(hash[:]), owner)
	x.do(`insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, 'Laci riwayat', $4) on conflict (id) do nothing`,
		drawer, biz, outlet, device)

	items := map[string]hItem{}
	for _, key := range cfg.items {
		items[key] = loadItem(x, b, biz, key)
	}
	for _, sp := range cfg.specials {
		for _, l := range sp.lines {
			if _, ok := items[l.item]; !ok {
				items[l.item] = loadItem(x, b, biz, l.item)
			}
		}
	}
	if x.err != nil {
		return made
	}

	rng := mrand.New(mrand.NewSource(int64(len(b.key))*7919 + 42))
	specs := randomOrders(rng, now, cfg)
	specs = append(specs, cfg.specials...)
	for i := range cfg.kasbon {
		k := cfg.kasbon[i]
		specs = append(specs, orderSpec{
			key: fmt.Sprintf("kasbon%02d", i+1), day: k.day, hour: 10 + i%7, minute: 5 + i*3, staff: i % len(staff),
			lines:    []lineSpec{{cfg.items[i%len(cfg.items)], 1 + i%2}, {cfg.items[(i+3)%len(cfg.items)], 1}},
			customer: &cfg.kasbon[i].customer, pay: "kasbon", kasbon: &cfg.kasbon[i],
		})
	}

	// Group by day, oldest first, so order numbers grow with time.
	byDay := map[int][]orderSpec{}
	for _, sp := range specs {
		byDay[sp.day] = append(byDay[sp.day], sp)
	}
	seq := 0
	for day := cfg.days; day >= 1; day-- {
		list := byDay[day]
		if len(list) == 0 {
			continue
		}
		sortSpecs(list)
		var built []builtOrder
		for _, sp := range list {
			seq++
			built = append(built, buildOrder(b, now, cfg, items, staff, seq, sp, rng))
			bo := &built[len(built)-1]
			if sp.key != "" {
				made[sp.key] = bo.id
			}
		}
		insertDay(x, b, biz, now, cfg, outlet, device, drawer, owner, staff[0], day, built, rng)
		if x.err != nil {
			return made
		}
	}
	return made
}

func firstOutlet(b business, biz uuid.UUID) uuid.UUID {
	for _, o := range b.outlets {
		if !o.archived {
			return sid(b.key, "outlet", o.code)
		}
	}
	return uuid.Nil
}

func loadItem(x *sx, b business, biz uuid.UUID, key string) hItem {
	it := hItem{key: key, product: sid(b.key, "product", key)}
	if x.err != nil {
		return it
	}
	var cat *uuid.UUID
	var cost *int64
	err := x.tx.QueryRow(x.ctx, `
		select v.id, p.name, v.price, v.cost, p.category_id, p.tax_exempt, p.kind = 'service'
		from products p join product_variants v on v.business_id = p.business_id and v.product_id = p.id and v.is_default
		where p.business_id = $1 and p.id = $2`, biz, it.product).Scan(&it.variant, &it.name, &it.price, &cost, &cat, &it.taxExempt, &it.service)
	if err != nil {
		x.err = fmt.Errorf("history item %s: %w", key, err)
	}
	it.category = cat
	if cost != nil {
		it.cost = *cost
	}
	return it
}

// peak hours of a small shop: breakfast, lunch and early evening.
var hourWeights = map[int]int{7: 2, 8: 6, 9: 7, 10: 5, 11: 4, 12: 8, 13: 8, 14: 4, 15: 3, 16: 3, 17: 5, 18: 7, 19: 6, 20: 4, 21: 2}

func pickHour(rng *mrand.Rand) int {
	total := 0
	for h := 7; h <= 21; h++ {
		total += hourWeights[h]
	}
	n := rng.Intn(total)
	for h := 7; h <= 21; h++ {
		n -= hourWeights[h]
		if n < 0 {
			return h
		}
	}
	return 12
}

func randomOrders(rng *mrand.Rand, now time.Time, cfg histConfig) []orderSpec {
	var out []orderSpec
	for day := 1; day <= cfg.days; day++ {
		base := cfg.weekday
		if wd := daysAgo(now, day).Weekday(); wd == time.Saturday || wd == time.Sunday {
			base = cfg.weekend
		}
		n := base + rng.Intn(5) - 2
		if n < 1 {
			n = 1
		}
		for i := 0; i < n; i++ {
			sp := orderSpec{day: day, hour: pickHour(rng), minute: rng.Intn(60), staff: rng.Intn(len(cfg.staff))}
			for l, nl := 0, 1+rng.Intn(3); l < nl; l++ {
				key := cfg.items[rng.Intn(len(cfg.items))]
				dup := false
				for _, e := range sp.lines {
					dup = dup || e.item == key
				}
				if !dup {
					sp.lines = append(sp.lines, lineSpec{key, 1 + rng.Intn(3)})
				}
			}
			if len(cfg.customers) > 0 && rng.Intn(100) < 45 {
				c := cfg.customers[rng.Intn(len(cfg.customers))]
				sp.customer = &c
			}
			roll := rng.Intn(100)
			switch {
			case roll < 50:
				sp.pay = "cash"
			case roll < 62:
				sp.pay = "qris"
			case roll < 70:
				sp.pay = "card"
			case roll < 75:
				sp.pay = "transfer"
			case roll < 83:
				sp.pay = "mixed"
			default:
				sp.pay = "cash"
			}
			r2 := rng.Intn(100)
			switch {
			case r2 < 4:
				sp.void = true
			case r2 < 10:
				sp.refund = true
			}
			sp.discount = rng.Intn(100) < 8
			out = append(out, sp)
		}
	}
	return out
}

func sortSpecs(l []orderSpec) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && less(l[j], l[j-1]); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

func less(a, b orderSpec) bool {
	if a.hour != b.hour {
		return a.hour < b.hour
	}
	return a.minute < b.minute
}

func buildOrder(b business, now time.Time, cfg histConfig, items map[string]hItem, staff []uuid.UUID, seq int, sp orderSpec, rng *mrand.Rand) builtOrder {
	key := sp.key
	if key == "" {
		key = fmt.Sprintf("h%04d", seq)
	}
	bo := builtOrder{spec: sp, id: sid(b.key, "order", key), number: fmt.Sprintf("H-%05d", seq), staffID: staff[sp.staff%len(staff)]}
	bo.at = daysAgo(now, sp.day).Add(time.Duration(sp.hour)*time.Hour + time.Duration(sp.minute)*time.Minute)
	for i, l := range sp.lines {
		it := items[l.item]
		qty := l.qty
		if it.service {
			qty = 1
		}
		bl := builtLine{id: sid(b.key, "orderline", key, fmt.Sprint(i)), it: it, qty: qty}
		if sp.discount && i == 0 {
			bl.disc = &money.Discount{Kind: "percent", Value: 1000}
		}
		bo.lines = append(bo.lines, bl)
		bo.in.Lines = append(bo.in.Lines, money.LineInput{UnitPrice: it.price, QtyMilli: int64(qty) * 1000, Discount: bl.disc, TaxExempt: it.taxExempt})
	}
	bo.in.TaxRateBP = cfg.taxRateBP
	bo.in.RoundingMode = "none"
	bo.in.RoundingUnit = 100
	if len(cfg.taxes) > 0 {
		bo.in.Taxes = cfg.taxes
	}
	for _, f := range cfg.fees {
		bo.in.Fees = append(bo.in.Fees, money.FeeInput{Kind: f.kind, Value: f.value, Taxable: f.taxable})
	}
	bo.res = money.Compute(bo.in)

	charges := map[string]any{}
	if len(cfg.taxes) > 0 {
		var taxes []map[string]any
		for i, t := range cfg.taxes {
			line := map[string]any{"name": cfg.taxNames[i], "rate_bp": t.RateBP, "compound": t.Compound, "amount": bo.res.TaxLines[i]}
			// The base the tax was computed on, as the server stores it (core/sales/charges.go): the tax report's
			// "Dasar" column sums it, and a missing base made the column read Rp0.
			if i < len(bo.res.TaxBases) {
				line["base"] = bo.res.TaxBases[i]
			}
			taxes = append(taxes, line)
		}
		charges["taxes"] = taxes
	}
	if len(cfg.fees) > 0 {
		var fees []map[string]any
		for i, f := range cfg.fees {
			fees = append(fees, map[string]any{"name": f.name, "kind": f.kind, "value": f.value, "taxable": f.taxable, "amount": bo.res.FeeLines[i]})
		}
		charges["fees"] = fees
	}
	bo.charges, _ = json.Marshal(charges)
	return bo
}

func roundUp(v, unit int64) int64 { return (v + unit - 1) / unit * unit }

func insertDay(x *sx, b business, biz uuid.UUID, now time.Time, cfg histConfig, outlet, device, drawer, owner, opener uuid.UUID, day int,
	built []builtOrder, rng *mrand.Rand) {
	shift := sid(b.key, "shift", fmt.Sprint(day))

	// First pass: money of the day, to close the shift.
	var cashIn, cashOut int64
	type payPart struct {
		method string
		amount int64
	}
	type dayPlan struct {
		parts  []payPart
		refund *money.RefundResult
		paid   int64
	}
	plans := make([]dayPlan, len(built))
	for i := range built {
		bo := &built[i]
		total := bo.res.Total
		p := &plans[i]
		if bo.spec.void {
			continue
		}
		p.paid = total
		switch bo.spec.pay {
		case "cash":
			p.parts = []payPart{{"cash", total}}
		case "qris", "card", "transfer":
			p.parts = []payPart{{bo.spec.pay, total}}
		case "mixed":
			first := total / 2
			if first < 1 {
				first = total
				p.parts = []payPart{{"cash", total}}
			} else {
				p.parts = []payPart{{"cash", first}, {"qris", total - first}}
			}
		case "kasbon":
			p.parts = []payPart{{"receivable", total}}
		}
		for _, pt := range p.parts {
			if pt.method == "cash" {
				cashIn += pt.amount
				bo.cashIn += pt.amount
			}
		}
		if bo.spec.refund && bo.spec.pay != "kasbon" {
			// Refund the first line completely (the whole order when it has one line).
			in := money.RefundInput{ServiceCharge: bo.res.ServiceChargeTotal, Tax: bo.res.TaxTotal, Rounding: bo.res.Rounding}
			if len(bo.res.TaxLines) > 0 {
				in.TaxAmounts, in.FeeAmounts = bo.res.TaxLines, bo.res.FeeLines
			}
			for li, l := range bo.res.Lines {
				rl := money.RefundLine{Net: l.Net, QtyMilli: int64(bo.lines[li].qty) * 1000, TaxExempt: bo.lines[li].it.taxExempt}
				if li == 0 {
					rl.QtyMilliNow = rl.QtyMilli
				}
				in.Lines = append(in.Lines, rl)
			}
			rr := money.Refund(in)
			p.refund = &rr
			if p.parts[0].method == "cash" {
				cashOut += rr.Total
				bo.cashOut += rr.Total
			}
		}
	}
	opening := int64(200000)
	expected := opening + cashIn - cashOut
	counted := expected
	if day%9 == 0 {
		counted -= 2000
	}
	closedAt := daysAgo(now, day).Add(22*time.Hour + 30*time.Minute)
	bt := &pgx.Batch{}
	x.queue(bt, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, status, opened_by, opened_at, opening_cash,
			closed_by, closed_at, counted_cash, expected_cash, variance, recorded_at)
		values ($1, $2, $3, $4, $5, 'closed', $6, $7, $8, $6, $9, $10, $11, $12, $9)`,
		shift, biz, outlet, drawer, device, opener, daysAgo(now, day).Add(7*time.Hour), opening, closedAt, counted, expected, counted-expected)
	x.flush(bt)

	bt = &pgx.Batch{}
	for i := range built {
		bo := &built[i]
		p := plans[i]
		status := "paid"
		var closedBy *uuid.UUID
		var closedAtP *time.Time
		var voidedBy *uuid.UUID
		var voidReason *string
		var voidedAt *time.Time
		var approved *uuid.UUID
		var refunded int64
		switch {
		case bo.spec.void:
			status = "voided"
			reason := salesapi.VoidReasonCustomerCancelled
			voidReason, voidedBy, approved = &reason, &bo.staffID, &owner
			t := bo.at.Add(4 * time.Minute)
			voidedAt = &t
		default:
			t := bo.at
			closedAtP, closedBy = &t, &bo.staffID
			if p.refund != nil {
				refunded = p.refund.Total
				status = "partially_refunded"
				if p.refund.Full {
					status = "refunded"
				}
			}
		}
		paid := p.paid
		x.queue(bt, `insert into orders (id, business_id, outlet_id, device_id, shift_id, number, channel, order_type, customer_id, status,
				tax_rate_bp, tax_inclusive, tax_includes_service, service_charge_bp, rounding_mode, rounding_unit,
				subtotal, discount_total, service_charge_total, tax_total, rounding, total, paid_total, refunded_total,
				created_by, created_at, closed_by, closed_at, voided_by, void_approved_by, void_reason, voided_at, fee_total, charges)
			values ($1, $2, $3, $4, $5, $6, 'pos', $7, $8, $9, $10, false, false, 0, 'none', 100, $11, $12, 0, $13, 0, $14, $15, $16,
				$17, $18, $19, $20, $21, $22, $23, $24, $25, $26::jsonb)`,
			bo.id, biz, outlet, device, shift, bo.number, orderType(b, i), bo.spec.customer, status,
			cfg.taxRateBP, bo.res.Subtotal, bo.res.DiscountTotal, bo.res.TaxTotal, bo.res.Total, paid, refunded,
			bo.staffID, bo.at, closedBy, closedAtP, voidedBy, approved, voidReason, voidedAt, bo.res.FeeTotal, string(bo.charges))
		for li, l := range bo.lines {
			r := bo.res.Lines[li]
			var cost *int64
			if l.it.cost > 0 {
				c := l.it.cost
				cost = &c
			}
			x.queue(bt, `insert into order_lines (id, business_id, order_id, variant_id, product_name, category_id, qty, unit_price,
					gross, line_discount, order_discount_alloc, net, tax_exempt, cost_snapshot, created_by, created_at)
				values ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
				l.id, biz, bo.id, l.it.variant, l.it.name, l.it.category, l.qty, l.it.price, r.Gross, r.LineDiscount, r.OrderDiscountAlloc,
				r.Net, l.it.taxExempt, cost, bo.staffID, bo.at)
			if l.disc != nil {
				x.queue(bt, `insert into order_discounts (id, business_id, order_id, order_line_id, kind, value, amount, reason, created_by, created_at)
					values ($1, $2, $3, $4, 'percent', $5, $6, 'Diskon Member (contoh)', $7, $8)`,
					sid(b.key, "orderdisc", bo.id.String()), biz, bo.id, l.id, l.disc.Value, r.LineDiscount, bo.staffID, bo.at)
			}
		}
		for pi, pt := range p.parts {
			var tendered, change *int64
			var ref, provider *string
			if pt.method == "cash" {
				t := roundUp(pt.amount, 5000)
				if rng.Intn(3) == 0 {
					t = pt.amount
				}
				c := t - pt.amount
				tendered, change = &t, &c
			}
			if pt.method == "qris" {
				r, pv := fmt.Sprintf("MOCK-QRIS-%06d", int(bo.at.Unix())%1000000), "mock"
				ref, provider = &r, &pv
			}
			x.queue(bt, `insert into payments (id, business_id, outlet_id, device_id, shift_id, order_id, method_code, provider_code, amount,
					tendered, change_due, reference, created_by, created_at)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
				sid(b.key, "payment", bo.id.String(), fmt.Sprint(pi)), biz, outlet, device, shift, bo.id, pt.method, provider, pt.amount,
				tendered, change, ref, bo.staffID, bo.at)
		}
		if k := bo.spec.kasbon; k != nil {
			due := daysAgo(now, 0).AddDate(0, 0, k.dueDays)
			paidAmt := bo.res.Total * int64(k.repaid) / 100
			x.queue(bt, `insert into receivables (id, business_id, customer_id, order_id, amount, paid_amount, due_date, status, created_by, created_at, updated_at)
				values ($1, $2, $3, $4, $5, $6, $7, 'open', $8, $9, $9)`,
				sid(b.key, "receivable", bo.id.String()), biz, k.customer, bo.id, bo.res.Total, paidAmt, due, bo.staffID, bo.at)
			if paidAmt > 0 {
				x.queue(bt, `insert into payments (id, business_id, outlet_id, receivable_id, method_code, amount, tendered, change_due, created_by, created_at)
					values ($1, $2, $3, $4, 'cash', $5, $5, 0, $6, $7)`,
					sid(b.key, "payment", bo.id.String(), "repay"), biz, outlet, sid(b.key, "receivable", bo.id.String()), paidAmt, bo.staffID, bo.at.Add(72*time.Hour))
			}
		}
		if rr := p.refund; rr != nil {
			rid := sid(b.key, "refund", bo.id.String())
			rat := bo.at.Add(90 * time.Minute)
			refCharges := map[string]any{}
			// A refund names each tax and fee like its order does (sales/charges.go refundDetail); the reports group by name.
			var orderCharges struct {
				Taxes []struct {
					Name string `json:"name"`
				} `json:"taxes"`
				Fees []struct {
					Name string `json:"name"`
				} `json:"fees"`
			}
			_ = json.Unmarshal(bo.charges, &orderCharges)
			if len(rr.TaxParts) > 0 {
				var ts []map[string]any
				for i, a := range rr.TaxParts {
					part := map[string]any{"amount": a}
					if i < len(orderCharges.Taxes) {
						part["name"] = orderCharges.Taxes[i].Name
					}
					ts = append(ts, part)
				}
				refCharges["taxes"] = ts
			}
			if len(rr.FeeParts) > 0 {
				var fs []map[string]any
				for i, a := range rr.FeeParts {
					part := map[string]any{"amount": a}
					if i < len(orderCharges.Fees) {
						part["name"] = orderCharges.Fees[i].Name
					}
					fs = append(fs, part)
				}
				refCharges["fees"] = fs
			}
			rc, _ := json.Marshal(refCharges)
			x.queue(bt, `insert into refunds (id, business_id, outlet_id, device_id, shift_id, order_id, reason_code, restock, total, created_by, approved_by,
					created_at, lines_amount, service_charge, tax, rounding, fee_total, charges)
				values ($1, $2, $3, $4, $5, $6, $7, false, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::jsonb)`,
				rid, biz, outlet, device, shift, bo.id, salesapi.RefundReasonReturned, rr.Total, bo.staffID, owner, rat,
				rr.LinesAmount, rr.ServiceCharge, rr.Tax, rr.Rounding, rr.FeeTotal, string(rc))
			x.queue(bt, `insert into refund_lines (id, business_id, refund_id, order_line_id, qty, amount, tax_amount)
				values ($1, $2, $3, $4, $5::numeric, $6, $7)`,
				sid(b.key, "refundline", bo.id.String()), biz, rid, bo.lines[0].id, bo.lines[0].qty, rr.Lines[0].Amount, rr.Lines[0].Tax)
			x.queue(bt, `insert into refund_payments (id, business_id, refund_id, method_code, amount, manual, created_at)
				values ($1, $2, $3, $4, $5, true, $6)`, sid(b.key, "refundpay", bo.id.String()), biz, rid, p.parts[0].method, rr.Total, rat)
		}
		// Commission of the member that closed the order (staff.commission): one row per line, and a
		// negative row for what the refund took back.
		if cfg.rateFor != nil && status != "voided" {
			for li, l := range bo.lines {
				rate := cfg.rateFor(bo.staffID, l.it)
				net := bo.res.Lines[li].Net
				x.queue(bt, `insert into commission_ledger (id, business_id, outlet_id, membership_id, order_id, order_line_id, base_amount, rate_bp, amount, occurred_at, source_key)
					values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
					sid(b.key, "commission", l.id.String()), biz, outlet, bo.staffID, bo.id, l.id, net, rate, money.RHU(net, rate, 10000), bo.at,
					"order-line:"+l.id.String())
				if li == 0 && p.refund != nil {
					amt := p.refund.Lines[0].Amount
					x.queue(bt, `insert into commission_ledger (id, business_id, outlet_id, membership_id, order_id, order_line_id, refund_id, refund_line_id,
							base_amount, rate_bp, amount, occurred_at, source_key)
						values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
						sid(b.key, "commission", "refund", l.id.String()), biz, outlet, bo.staffID, bo.id, l.id, sid(b.key, "refund", bo.id.String()),
						sid(b.key, "refundline", bo.id.String()), -amt, rate, -money.RHU(amt, rate, 10000), bo.at.Add(90*time.Minute),
						"refund-line:"+l.id.String())
				}
			}
		}
	}
	x.flush(bt)
}

func orderType(b business, i int) string {
	if b.kind == "retail" {
		return "takeaway"
	}
	if i%3 == 0 {
		return "takeaway"
	}
	return "dine_in"
}
