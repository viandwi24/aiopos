package sales

// Shared pieces of the open-bill mutations (CORE-14): who acted, the order header, adding lines,
// recomputing an open bill, and carrying lines over to a new bill when the old one was closed
// meanwhile (offline-sync.md 5.1). The change_log row that tells the outlet's tablets is written by
// the trigger orders_open_change_log on every change of an open order (migration 0015).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// maxOps is the most line operations one order.lines_changed may carry.
const maxOps = 200

// openFlags collects needs_review codes in the order they are found, once each.
type openFlags []string

func (f *openFlags) add(code string) {
	if code != "" && !slices.Contains(*f, code) {
		*f = append(*f, code)
	}
}

func (f openFlags) verdict(answer map[string]any) syncapi.Verdict {
	if len(answer) == 0 {
		answer = nil
	}
	if len(f) == 0 {
		return syncapi.Verdict{Answer: answer}
	}
	return syncapi.Verdict{NeedsReview: true, Code: f[0], Answer: answer}
}

// openActor checks who acted on an open bill: a member of the business (else rejected), flagged
// when disabled, not allowed at the outlet or without order.create. Nothing was paid yet, but the
// goods may have been served: the change is kept and the owner sees the flag.
func openActor(ctx context.Context, q *store.Queries, d syncapi.Device, actorID uuid.UUID, flags *openFlags) (auth.PermissionSet, error) {
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: actorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PermissionSet{}, apperr.New(apperr.KindUnprocessable, api.RejectUnknownActor, "Kasir bukan anggota usaha ini").
			WithDetail("actor_id %s tidak dikenal di usaha ini.", actorID)
	}
	if err != nil {
		return auth.PermissionSet{}, err
	}
	if actor.Status != "active" {
		flags.add(api.ReviewActorDisabled)
	}
	if !actor.OutletOk.Valid || !actor.OutletOk.Bool {
		flags.add(api.ReviewActorOutlet)
	}
	perms := auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove)
	if !perms.Has(auth.OrderCreate) {
		flags.add(api.ReviewActorPermission)
	}
	return perms, nil
}

// lockOpen finds an order by id and locks it until the transaction ends, so two devices changing
// one bill are applied one after the other. nil when the server does not have it. An order of
// another outlet is refused: a device works on the bills of its own outlet.
func lockOpen(ctx context.Context, q *store.Queries, d syncapi.Device, id uuid.UUID) (*store.LockOpenOrderRow, error) {
	o, err := q.LockOpenOrder(ctx, store.LockOpenOrderParams{BusinessID: d.BusinessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock order %s: %w", id, err)
	}
	if o.OutletID != d.OutletID {
		return nil, reject(api.RejectWrongBusiness, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", id)
	}
	return &o, nil
}

// checkHeader checks the order part of order.save_open (the same columns as order.complete) and
// normalises it. A bill needs a label (CORE-14 rule 1).
func checkHeader(o *orderIn, d syncapi.Device) error {
	if o.ID == uuid.Nil {
		return invalid("order.id wajib.")
	}
	if (o.BusinessID != uuid.Nil && o.BusinessID != d.BusinessID) ||
		(o.OutletID != uuid.Nil && o.OutletID != d.OutletID) ||
		(o.DeviceID != uuid.Nil && o.DeviceID != d.ID) {
		return reject(api.RejectWrongBusiness, "Pesanan bukan milik perangkat ini",
			"Usaha, outlet, atau perangkat di payload berbeda dari perangkat yang mengirim.")
	}
	o.Number = strings.TrimSpace(o.Number)
	if o.Number == "" || utf8.RuneCountInString(o.Number) > 40 {
		return invalid("order.number wajib dan paling panjang 40 karakter.")
	}
	label, err := checkLabel(o.Label)
	if err != nil {
		return err
	}
	o.Label = &label
	if o.Channel == "" {
		o.Channel = "pos"
	}
	if !slices.Contains([]string{"pos", "kiosk", "qr", "online"}, o.Channel) {
		return invalid("order.channel tidak dikenal.")
	}
	if o.OrderType != nil && !slices.Contains([]string{"dine_in", "takeaway", "delivery"}, *o.OrderType) {
		return invalid("order.order_type tidak dikenal.")
	}
	for _, t := range o.ServiceOrderTypes {
		if !slices.Contains([]string{"dine_in", "takeaway", "delivery"}, t) {
			return invalid("order.service_order_types berisi tipe yang tidak dikenal.")
		}
	}
	if o.TaxRateBP < 0 || o.TaxRateBP > 10000 || o.ServiceChargeBP < 0 || o.ServiceChargeBP > 10000 {
		return invalid("Tarif pajak dan biaya layanan harus 0 sampai 10000 poin dasar.")
	}
	if msg := (charges{Taxes: o.Taxes, Fees: o.Fees}).validate(); msg != "" {
		return invalid("%s", msg)
	}
	if o.RoundingMode == "" {
		o.RoundingMode = "none"
	}
	if !slices.Contains([]string{"none", "down", "up", "nearest"}, o.RoundingMode) {
		return invalid("order.rounding_mode tidak dikenal.")
	}
	if o.RoundingUnit < 0 || o.RoundingUnit > 1_000_000 {
		return invalid("order.rounding_unit di luar batas.")
	}
	if o.CreatedAt.IsZero() {
		return invalid("order.created_at wajib.")
	}
	return nil
}

func checkLabel(l *string) (string, error) {
	if l == nil || strings.TrimSpace(*l) == "" {
		return "", invalid("Tagihan terbuka wajib punya label (misalnya \"Meja 7\").")
	}
	s := strings.TrimSpace(*l)
	if utf8.RuneCountInString(s) > maxTextLen {
		return "", invalid("Label paling panjang %d karakter.", maxTextLen)
	}
	return s, nil
}

// checkLines validates new lines of a bill and that their variants exist. It returns the cost of
// each variant (unused for open bills; the snapshot is taken when the bill is paid).
func checkLines(ctx context.Context, q *store.Queries, d syncapi.Device, orderID uuid.UUID, lines []lineIn) error {
	if len(lines) > maxLines {
		return invalid("Paling banyak %d baris.", maxLines)
	}
	var gross int64
	ids := make([]uuid.UUID, 0, len(lines))
	for i := range lines {
		l := &lines[i]
		l.OrderID = uuid.Nil // the bill a line lands in is the server's decision (carry-over)
		if err := l.validate(orderID); err != nil {
			return fmt.Errorf("line %d: %w", i, err)
		}
		gross += (l.UnitPrice + l.ModifiersTotal) * l.qtyMilli / 1000
		if gross > maxMoney {
			return reject(api.RejectAmountTooLarge, "Nilai tagihan terlalu besar", "Subtotal melewati Rp%d.", maxMoney)
		}
		ids = append(ids, l.VariantID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.ListVariantCosts(ctx, store.ListVariantCostsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return err
	}
	known := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		known[r.ID] = true
	}
	for _, l := range lines {
		if !known[l.VariantID] {
			return apperr.New(apperr.KindUnprocessable, api.RejectUnknownVariant, "Produk tidak dikenal").
				WithDetail("variant_id %s tidak ada di katalog usaha ini.", l.VariantID)
		}
	}
	return nil
}

func milli(n int64) pgtype.Numeric { return pgtype.Numeric{Int: big.NewInt(n), Exp: -3, Valid: true} }

// changeID is the id of one row of order_line_changes: derived from the mutation and the position
// of the operation in it, so a mutation applied again (owner accepting a held one) writes nothing new.
func changeID(m syncapi.Mutation, i int, kind string) uuid.UUID {
	return uuid.NewSHA1(m.ID, []byte(fmt.Sprintf("line-change/%d/%s", i, kind)))
}

type lineChange struct {
	order, line   uuid.UUID
	kind, outcome string
	before, after *int64
	note, reason  string
	at            time.Time
}

func recordChange(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, i int, c lineChange) error {
	p := store.InsertLineChangeParams{
		ID: changeID(m, i, c.kind+"/"+c.line.String()), BusinessID: d.BusinessID, OrderID: c.order, OrderLineID: c.line,
		Kind: c.kind, Note: pgtype.Text{String: c.note, Valid: c.note != ""}, Reason: pgtype.Text{String: c.reason, Valid: c.reason != ""},
		Outcome: c.outcome, ActorID: m.ActorID, DeviceID: d.ID, MutationID: m.ID, CreatedAt: c.at,
	}
	if c.before != nil {
		p.QtyBefore = milli(*c.before)
	}
	if c.after != nil {
		p.QtyAfter = milli(*c.after)
	}
	return q.InsertLineChange(ctx, p)
}

// addLines inserts new lines into an open bill. A line id the business already has is skipped: the
// same addition arrived before (a resend in another mutation, or a line already carried over).
func addLines(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, orderID uuid.UUID, lines []lineIn, at func(lineIn) time.Time) (int, error) {
	added := 0
	for i, l := range lines {
		when := at(l)
		n, err := q.InsertOpenLine(ctx, store.InsertOpenLineParams{
			ID: l.ID, BusinessID: d.BusinessID, OrderID: orderID, VariantID: l.VariantID,
			ProductName: l.ProductName, VariantName: l.VariantName, CategoryID: nullUUIDPtr(l.CategoryID),
			Qty: milli(l.qtyMilli), UnitPrice: l.UnitPrice, Modifiers: l.Modifiers, ModifiersTotal: l.ModifiersTotal,
			TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag, Note: pgtype.Text{String: l.Note, Valid: l.Note != ""},
			CreatedBy: m.ActorID, CreatedAt: when, Ext: []byte(fmt.Sprintf(`{"device_id":%q}`, d.ID)),
		})
		if err != nil {
			return added, fmt.Errorf("add line %s: %w", l.ID, err)
		}
		if n == 0 {
			continue
		}
		added++
		qty := l.qtyMilli
		if err := recordChange(ctx, q, d, m, i, lineChange{
			order: orderID, line: l.ID, kind: "add", outcome: "applied", after: &qty, note: l.Note, at: when,
		}); err != nil {
			return added, err
		}
	}
	return added, nil
}

// openExt is what an open bill keeps in orders.ext.
type openExt struct {
	ServiceOrderTypes *[]string  `json:"service_order_types,omitempty"`
	CarriedFrom       *uuid.UUID `json:"carried_from,omitempty"`
	// Taxes and Fees: the copy of several taxes and extra fees the bill was priced with (PAR-16).
	Taxes []taxSnap `json:"taxes,omitempty"`
	Fees  []feeSnap `json:"fees,omitempty"`
}

// putCharges writes the copy of taxes and fees into an ext map (absent when there are none).
func putCharges(ext map[string]any, c charges) {
	if len(c.Taxes) > 0 {
		ext["taxes"] = c.Taxes
	}
	if len(c.Fees) > 0 {
		ext["fees"] = c.Fees
	}
}

// chargesOfExt is the copy kept in an open bill's ext.
func chargesOfExt(raw []byte) charges {
	e := readOpenExt(raw)
	return charges{Taxes: e.Taxes, Fees: e.Fees}
}

func readOpenExt(raw []byte) openExt {
	var e openExt
	_ = json.Unmarshal(raw, &e) // ext is a JSON object (checked by the database); unknown keys are ignored
	return e
}

// serviceTypesOf is the list of order types charged service for this bill: the one the device's cart
// used when the bill was saved (copied like the rates, CORE-13 rule 6), else the business's setting.
func serviceTypesOf(ctx context.Context, q *store.Queries, d syncapi.Device, ext []byte) ([]string, error) {
	if e := readOpenExt(ext); e.ServiceOrderTypes != nil {
		return *e.ServiceOrderTypes, nil
	}
	types, err := q.GetServiceOrderTypes(ctx, d.BusinessID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return types, nil
}

// openInput is the money input of an open bill from its active lines (no discounts: they are given
// when the bill is paid). ids are the line ids in the same order as the input lines.
func openInput(o *store.LockOpenOrderRow, lines []store.ListOpenOrderLinesRow, serviceTypes []string) (money.OrderInput, []uuid.UUID) {
	return openInputCharges(o, lines, serviceTypes)
}

func openInputCharges(o *store.LockOpenOrderRow, lines []store.ListOpenOrderLinesRow, serviceTypes []string) (money.OrderInput, []uuid.UUID) {
	in := money.OrderInput{
		ServiceChargeBP: int64(o.ServiceChargeBp), TaxIncludesService: o.TaxIncludesService, TaxRateBP: int64(o.TaxRateBp),
		TaxInclusive: o.TaxInclusive, RoundingMode: o.RoundingMode, RoundingUnit: int64(o.RoundingUnit),
		RoundingAdjust: o.RoundingAdjust,
		ServiceApplies: o.OrderType.Valid && money.ServiceApplies(o.OrderType.String, serviceTypes),
	}
	var ot *string
	if o.OrderType.Valid {
		ot = &o.OrderType.String
	}
	chargesOfExt(o.Ext).apply(&in, ot)
	var ids []uuid.UUID
	for _, l := range lines {
		if l.Status != "active" {
			continue
		}
		in.Lines = append(in.Lines, money.LineInput{UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, QtyMilli: l.QtyMilli, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag})
		ids = append(ids, l.ID)
	}
	return in, ids
}

// recomputeOpen computes an open bill again from its active lines with core/sales/money and the
// bill's copied rates, and stores the amounts of every line and the totals (which also bumps the
// version and, by trigger, tells the outlet's tablets).
func recomputeOpen(ctx context.Context, q *store.Queries, d syncapi.Device, o *store.LockOpenOrderRow) (money.OrderResult, error) {
	lines, err := q.ListOpenOrderLines(ctx, store.ListOpenOrderLinesParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return money.OrderResult{}, err
	}
	types, err := serviceTypesOf(ctx, q, d, o.Ext)
	if err != nil {
		return money.OrderResult{}, err
	}
	in, ids := openInput(o, lines, types)
	res := money.Compute(in)
	for i, id := range ids {
		if err := q.SetOpenLineMoney(ctx, store.SetOpenLineMoneyParams{Gross: res.Lines[i].Gross, Net: res.Lines[i].Net, BusinessID: d.BusinessID, ID: id}); err != nil {
			return res, err
		}
	}
	var ot *string
	if o.OrderType.Valid {
		ot = &o.OrderType.String
	}
	return res, q.SetOpenTotals(ctx, store.SetOpenTotalsParams{
		Subtotal: res.Subtotal, ServiceChargeTotal: res.ServiceChargeTotal, TaxTotal: res.TaxTotal,
		FeeTotal: res.FeeTotal, Charges: chargesOfExt(o.Ext).detail(res, ot),
		Rounding: res.Rounding, Total: res.Total, BusinessID: d.BusinessID, ID: o.ID,
	})
}

// isPaid says whether an order status means money closed it (not split or voided).
func isPaid(status string) bool {
	return status == "paid" || status == "partially_refunded" || status == "refunded"
}

// carryOver returns the open bill that takes lines arriving for src after src was paid, split or
// voided (offline-sync.md 5.1): a new bill with the same label, flagged for the owner. Its id is
// derived from src, so every late line of src lands in the same bill, on any server, however often
// it is sent. If that bill was closed too, the chain goes on from it.
func carryOver(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, src *store.LockOpenOrderRow, flags *openFlags) (*store.LockOpenOrderRow, error) {
	for depth := 0; depth < 8; depth++ {
		code := api.ReviewAddedAfterClose
		if isPaid(src.Status) {
			code = api.ReviewAddedAfterPaid
		}
		flags.add(code)
		id := uuid.NewSHA1(src.ID, []byte("carry-over"))
		t, err := lockOpen(ctx, q, d, id)
		if err != nil {
			return nil, err
		}
		if t == nil {
			number := src.Number + "~T"
			if _, err := q.GetOrderIDByNumber(ctx, store.GetOrderIDByNumberParams{BusinessID: d.BusinessID, Number: number}); err == nil {
				number = fmt.Sprintf("%s~%s", number, strings.ReplaceAll(id.String(), "-", "")[:8])
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
			ext := map[string]any{"carried_from": src.ID, "mutation_id": m.ID, "review": []string{code}}
			if e := readOpenExt(src.Ext); e.ServiceOrderTypes != nil {
				ext["service_order_types"] = *e.ServiceOrderTypes
			}
			putCharges(ext, chargesOfExt(src.Ext))
			extJSON, _ := json.Marshal(ext)
			now := m.CreatedAt
			n, err := q.InsertOpenOrder(ctx, store.InsertOpenOrderParams{
				ID: id, BusinessID: d.BusinessID, OutletID: src.OutletID, DeviceID: d.ID, Number: number,
				Channel: src.Channel, OrderType: src.OrderType, Label: src.Label, LabelAt: &now,
				TaxRateBp: src.TaxRateBp, TaxInclusive: src.TaxInclusive, TaxIncludesService: src.TaxIncludesService,
				ServiceChargeBp: src.ServiceChargeBp, RoundingMode: src.RoundingMode, RoundingUnit: src.RoundingUnit,
				CreatedBy: m.ActorID, CreatedAt: m.CreatedAt, Ext: extJSON,
			})
			if err != nil {
				return nil, fmt.Errorf("carry over %s: %w", src.ID, err)
			}
			if n == 0 {
				return nil, fmt.Errorf("carry over %s: bill %s could not be created", src.ID, id)
			}
			return lockOpen(ctx, q, d, id)
		}
		if t.Status == "open" {
			return t, nil
		}
		src = t
	}
	return nil, fmt.Errorf("carry over: chain of closed bills too long")
}
