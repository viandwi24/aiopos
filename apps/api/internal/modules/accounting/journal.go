package accounting

// The posting rules: one function per kind of source. Each reads the stored rows of its source (never
// only an event payload), builds the legs of one entry and writes it through post, which writes
// nothing when the source was journaled before. The same functions serve the event subscriber and the
// backfill, so both write the same entry. The mapping table is in docs/specs/modules/finance-accounting.md.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
)

func outletOf(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

// moneyAccount is the account that holds money paid by a payment method kind: cash in the drawer,
// the kasbon receivable, or the bank (QRIS, card, transfer and other non-cash methods).
func (b *books) moneyAccount(kind string) (uuid.UUID, error) {
	switch kind {
	case "cash":
		return b.id(api.KeyCash)
	case "receivable":
		return b.id(api.KeyReceivable)
	default:
		return b.id(api.KeyBank)
	}
}

// tooEarly says a source dated before recording started is not journaled.
func (b *books) tooEarly(at time.Time) bool { return at.Before(b.start) }

// journalOrder writes the sale of a paid order: payments in, sales, discount, service charge and
// tax out, cost of goods against inventory. The rounding and any difference between what was billed
// and what was paid land on the rounding account.
func journalOrder(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, orderID uuid.UUID) (bool, error) {
	o, err := q.OrderForJournal(ctx, store.OrderForJournalParams{BusinessID: businessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // the event names no order of this business
	}
	if err != nil {
		return false, fmt.Errorf("accounting: order %s: %w", orderID, err)
	}
	switch o.Status {
	case "paid", "partially_refunded", "refunded":
	default:
		return false, nil
	}
	if o.ClosedAt == nil || b.tooEarly(*o.ClosedAt) {
		return false, nil
	}
	sums, err := q.OrderSums(ctx, store.OrderSumsParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return false, fmt.Errorf("accounting: lines of order %s: %w", orderID, err)
	}
	pays, err := q.OrderPaymentsToJournal(ctx, store.OrderPaymentsToJournalParams{BusinessID: businessID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}})
	if err != nil {
		return false, fmt.Errorf("accounting: payments of order %s: %w", orderID, err)
	}

	l := newLegs()
	for _, p := range pays {
		acc, err := b.moneyAccount(p.Kind)
		if err != nil {
			return false, err
		}
		l.add(acc, p.Amount, "")
	}
	ids, err := b.need(api.KeyDiscount, api.KeySales, api.KeyServicePayable, api.KeyTaxPayable, api.KeyCOGS, api.KeyInventory, api.KeyRounding)
	if err != nil {
		return false, err
	}
	l.add(ids[api.KeyDiscount], o.DiscountTotal, "")
	// With the tax inside the price, the price includes the tax: sales is what is left of it.
	revenue := sums.Gross
	if o.TaxInclusive {
		revenue -= o.TaxTotal
	}
	// Extra fees (PAR-16, packaging, admin) are income of the sale like its goods.
	revenue += o.FeeTotal
	l.add(ids[api.KeySales], -revenue, "")
	l.add(ids[api.KeyServicePayable], -o.ServiceChargeTotal, "")
	l.add(ids[api.KeyTaxPayable], -o.TaxTotal, "")
	l.add(ids[api.KeyCOGS], sums.Cogs, "")
	l.add(ids[api.KeyInventory], -sums.Cogs, "")
	l.plug(ids[api.KeyRounding], "Pembulatan dan selisih")

	id, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(o.OutletID), date: asDate(o.LocalDate), at: *o.ClosedAt, srcType: api.SourceOrder, srcID: orderID,
		kind: api.KindPost, memo: "Penjualan " + o.Number, legs: l,
	})
	if err != nil || !wrote {
		return wrote, err
	}
	return true, markPayments(ctx, q, businessID, id, pays)
}

// need resolves several system accounts at once.
func (b *books) need(keys ...string) (map[string]uuid.UUID, error) {
	out := make(map[string]uuid.UUID, len(keys))
	for _, k := range keys {
		id, err := b.id(k)
		if err != nil {
			return nil, err
		}
		out[k] = id
	}
	return out, nil
}

func markPayments(ctx context.Context, q *store.Queries, businessID, entryID uuid.UUID, pays []store.OrderPaymentsToJournalRow) error {
	for _, p := range pays {
		if _, err := q.InsertPaymentMark(ctx, store.InsertPaymentMarkParams{BusinessID: businessID, PaymentID: p.ID, EntryID: entryID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("accounting: mark payment %s: %w", p.ID, err)
		}
	}
	return nil
}

// journalLatePayment books a payment of an order that was taken after the order's sale was journaled
// (a QRIS payment linked later, a payment synced late). It lowers the difference the sale entry left
// on the rounding account. A payment the sale entry already holds, or an order not journaled yet, is left alone.
func journalLatePayment(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, paymentID uuid.UUID) (bool, error) {
	p, err := q.PaymentForJournal(ctx, store.PaymentForJournalParams{BusinessID: businessID, ID: paymentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: payment %s: %w", paymentID, err)
	}
	if p.Status != "captured" || !p.OrderID.Valid || b.tooEarly(p.CreatedAt) {
		return false, nil
	}
	sale, err := q.EntryBySource(ctx, store.EntryBySourceParams{BusinessID: businessID, SourceType: api.SourceOrder, SourceID: p.OrderID.UUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // the sale entry will pick this payment up
	}
	if err != nil {
		return false, fmt.Errorf("accounting: sale entry of %s: %w", p.OrderID.UUID, err)
	}
	pays, err := q.OrderPaymentsToJournal(ctx, store.OrderPaymentsToJournalParams{BusinessID: businessID, OrderID: p.OrderID})
	if err != nil {
		return false, err
	}
	pending := false
	for _, x := range pays {
		pending = pending || x.ID == paymentID
	}
	if !pending {
		return false, nil // already inside an entry
	}
	acc, err := b.moneyAccount(p.Kind)
	if err != nil {
		return false, err
	}
	rounding, err := b.id(api.KeyRounding)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(acc, p.Amount, "")
	l.plug(rounding, "Pembayaran susulan")
	id, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(p.OutletID), date: asDate(p.LocalDate), at: p.CreatedAt, srcType: api.SourcePayment, srcID: paymentID,
		kind: api.KindPost, memo: "Pembayaran susulan " + sale.Memo, legs: l,
	})
	if err != nil || !wrote {
		return wrote, err
	}
	return true, markPayments(ctx, q, businessID, id, []store.OrderPaymentsToJournalRow{{ID: paymentID}})
}

// reverseEntry writes the entry that cancels another: the same lines with debit and credit swapped.
func reverseEntry(ctx context.Context, q *store.Queries, businessID uuid.UUID, orig uuid.UUID, srcType string, srcID uuid.UUID,
	date, at time.Time, memo string, by uuid.NullUUID) (uuid.UUID, bool, error) {
	if err := q.LockEntryForReversal(ctx, businessID.String()+":"+orig.String()); err != nil {
		return uuid.Nil, false, fmt.Errorf("accounting: lock entry %s: %w", orig, err)
	}
	if _, err := q.ReversalOf(ctx, store.ReversalOfParams{BusinessID: businessID, EntryID: uuid.NullUUID{UUID: orig, Valid: true}}); err == nil {
		return uuid.Nil, false, nil // reversed before, by a person or by an event
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("accounting: reversal of %s: %w", orig, err)
	}
	o, err := q.GetEntry(ctx, store.GetEntryParams{BusinessID: businessID, ID: orig})
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("accounting: entry %s: %w", orig, err)
	}
	lines, err := q.EntryLinesRaw(ctx, store.EntryLinesRawParams{BusinessID: businessID, EntryID: orig})
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("accounting: lines of %s: %w", orig, err)
	}
	l := newLegs()
	for _, ln := range lines {
		l.add(ln.AccountID, ln.Credit-ln.Debit, ln.Memo)
	}
	return post(ctx, q, businessID, entry{
		outlet: o.OutletID, date: date, at: at, srcType: srcType, srcID: srcID, kind: api.KindReversal,
		reverses: uuid.NullUUID{UUID: orig, Valid: true}, memo: memo, by: by, legs: l,
	})
}

// voidOrder reverses the sale of an order that was voided after it was journaled. A void of an order
// that never was paid (the usual one) has no sale entry and writes nothing.
func voidOrder(ctx context.Context, q *store.Queries, businessID uuid.UUID, orderID uuid.UUID, at time.Time) (bool, error) {
	sale, err := q.EntryBySource(ctx, store.EntryBySourceParams{BusinessID: businessID, SourceType: api.SourceOrder, SourceID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: sale entry of %s: %w", orderID, err)
	}
	tz, err := q.BusinessTimezone(ctx, businessID)
	if err != nil {
		return false, fmt.Errorf("accounting: time zone: %w", err)
	}
	_, wrote, err := reverseEntry(ctx, q, businessID, sale.ID, api.SourceOrder, orderID, localDay(at, tz), at, "Pembatalan: "+sale.Memo, uuid.NullUUID{})
	return wrote, err
}

// localDay is the calendar day of an instant in a time zone name; an unknown zone falls back to UTC.
func localDay(t time.Time, zone string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return dateOf(t.In(loc))
}

// journalRefund books a refund on the day it was made: sales returns, the tax and service charge that
// go back, the money paid out per method, and the cost of the returned goods (back into inventory
// when restocked, else as a loss; the cost of goods sold falls either way, like the core profit report).
func journalRefund(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, refundID uuid.UUID) (bool, error) {
	r, err := q.RefundForJournal(ctx, store.RefundForJournalParams{BusinessID: businessID, ID: refundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: refund %s: %w", refundID, err)
	}
	if b.tooEarly(r.CreatedAt) {
		return false, nil
	}
	// A refund of a sale that is not on the books (sold before the module started) would book returns
	// and a negative cost with no sale to match: it is left out, like the sale (spec, "Susulkan").
	if _, err := q.EntryBySource(ctx, store.EntryBySourceParams{BusinessID: businessID, SourceType: api.SourceOrder, SourceID: r.OrderID}); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("accounting: sale entry of refund %s: %w", refundID, err)
	}
	pays, err := q.RefundPaymentsToJournal(ctx, store.RefundPaymentsToJournalParams{BusinessID: businessID, RefundID: refundID})
	if err != nil {
		return false, fmt.Errorf("accounting: payments of refund %s: %w", refundID, err)
	}
	cost, err := q.RefundCost(ctx, store.RefundCostParams{BusinessID: businessID, RefundID: refundID})
	if err != nil {
		return false, fmt.Errorf("accounting: cost of refund %s: %w", refundID, err)
	}
	ids, err := b.need(api.KeyReturns, api.KeyTaxPayable, api.KeyServicePayable, api.KeyCOGS, api.KeyInventory, api.KeyReturnLoss, api.KeyRounding)
	if err != nil {
		return false, err
	}
	l := newLegs()
	returns := r.LinesAmount
	if r.TaxInclusive {
		returns -= r.Tax // the tax inside the price goes back on its own line
	}
	returns += r.FeeTotal // the extra fees go back with the goods (PAR-16)
	l.add(ids[api.KeyReturns], returns, "")
	l.add(ids[api.KeyTaxPayable], r.Tax, "")
	l.add(ids[api.KeyServicePayable], r.ServiceCharge, "")
	for _, p := range pays {
		acc, err := b.moneyAccount(p.Kind)
		if err != nil {
			return false, err
		}
		l.add(acc, -p.Amount, "")
	}
	l.add(ids[api.KeyCOGS], -cost, "")
	if r.Restock {
		l.add(ids[api.KeyInventory], cost, "")
	} else {
		l.add(ids[api.KeyReturnLoss], cost, "")
	}
	l.plug(ids[api.KeyRounding], "Pembulatan dan selisih")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(r.OutletID), date: asDate(r.LocalDate), at: r.CreatedAt, srcType: api.SourceRefund, srcID: refundID,
		kind: api.KindPost, memo: "Refund " + r.OrderNumber, legs: l,
	})
	return wrote, err
}

// journalCash books cash put in or taken out of the drawer by the category the cashier chose. The
// counterpart is an assumption (spec "Asumsi"): the owner can correct it with a manual entry.
func journalCash(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, movementID uuid.UUID) (bool, error) {
	c, err := q.CashMovementForJournal(ctx, store.CashMovementForJournalParams{BusinessID: businessID, ID: movementID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: cash movement %s: %w", movementID, err)
	}
	if b.tooEarly(c.CreatedAt) || c.Amount <= 0 || (c.Kind != "pay_in" && c.Kind != "pay_out") {
		return false, nil
	}
	cash, err := b.id(api.KeyCash)
	if err != nil {
		return false, err
	}
	var other uuid.UUID
	var memo string
	switch {
	case c.Kind == "pay_in" && (c.Category.String == "receh"):
		other, err = b.id(api.KeyBank)
		memo = "Kas masuk: uang receh"
	case c.Kind == "pay_in":
		other, err = b.id(api.KeyEquity)
		memo = "Kas masuk: setoran"
	case c.Category.String == "setoran" || c.Category.String == "receh":
		other, err = b.id(api.KeyBank)
		memo = "Kas keluar: setor ke bank"
	default:
		other, err = b.id(api.KeyOpex)
		memo = "Kas keluar: belanja dan biaya"
	}
	if err != nil {
		return false, err
	}
	l := newLegs()
	if c.Kind == "pay_in" {
		l.add(cash, c.Amount, "")
		l.add(other, -c.Amount, "")
	} else {
		l.add(other, c.Amount, "")
		l.add(cash, -c.Amount, "")
	}
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(c.OutletID), date: asDate(c.LocalDate), at: c.CreatedAt, srcType: api.SourceCashMovement, srcID: movementID,
		kind: api.KindPost, memo: memo, legs: l,
	})
	return wrote, err
}

// journalShift books the difference found when a shift was closed: cash counted minus cash expected.
// A shortage lowers cash and is an expense; a surplus raises cash and is a credit to the same account.
func journalShift(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, shiftID uuid.UUID) (bool, error) {
	s, err := q.ShiftForJournal(ctx, store.ShiftForJournalParams{BusinessID: businessID, ID: shiftID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: shift %s: %w", shiftID, err)
	}
	if s.ClosedAt == nil || b.tooEarly(*s.ClosedAt) || !s.Variance.Valid || s.Variance.Int64 == 0 {
		return false, nil
	}
	cash, err := b.id(api.KeyCash)
	if err != nil {
		return false, err
	}
	diff, err := b.id(api.KeyCashVariance)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(cash, s.Variance.Int64, "")
	l.add(diff, -s.Variance.Int64, "")
	memo := "Selisih kas lebih saat tutup shift"
	if s.Variance.Int64 < 0 {
		memo = "Selisih kas kurang saat tutup shift"
	}
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(s.OutletID), date: asDate(s.LocalDate), at: *s.ClosedAt, srcType: api.SourceShiftClose, srcID: shiftID,
		kind: api.KindPost, memo: memo, legs: l,
	})
	return wrote, err
}

// journalReceivablePayment books a kasbon paid off: money in, receivable down.
func journalReceivablePayment(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, paymentID uuid.UUID) (bool, error) {
	p, err := q.ReceivablePaymentForJournal(ctx, store.ReceivablePaymentForJournalParams{BusinessID: businessID, ID: paymentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: kasbon payment %s: %w", paymentID, err)
	}
	if p.Status != "captured" || b.tooEarly(p.CreatedAt) {
		return false, nil
	}
	money, err := b.moneyAccount(p.Kind)
	if err != nil {
		return false, err
	}
	rec, err := b.id(api.KeyReceivable)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(money, p.Amount, "")
	l.add(rec, -p.Amount, "")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(p.OutletID), date: asDate(p.LocalDate), at: p.CreatedAt, srcType: api.SourceReceivablePayment, srcID: paymentID,
		kind: api.KindPost, memo: "Pelunasan kasbon", legs: l,
	})
	return wrote, err
}

// journalWriteOff books the rest of a kasbon the owner wrote off: a bad debt expense against the receivable.
func journalWriteOff(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, receivableID uuid.UUID) (bool, error) {
	w, err := q.WrittenOffForJournal(ctx, store.WrittenOffForJournalParams{BusinessID: businessID, ID: receivableID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: write-off %s: %w", receivableID, err)
	}
	if w.WrittenOffAt == nil || b.tooEarly(*w.WrittenOffAt) || !w.WrittenOffAmount.Valid {
		return false, nil
	}
	bad, err := b.id(api.KeyBadDebt)
	if err != nil {
		return false, err
	}
	rec, err := b.id(api.KeyReceivable)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(bad, w.WrittenOffAmount.Int64, "")
	l.add(rec, -w.WrittenOffAmount.Int64, "")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(w.OutletID), date: asDate(w.LocalDate), at: *w.WrittenOffAt, srcType: api.SourceReceivableWriteOf, srcID: receivableID,
		kind: api.KindPost, memo: "Kasbon dihapusbukukan", legs: l,
	})
	return wrote, err
}

// journalReceipt books goods received from a supplier on credit: inventory up, supplier debt up
// (module inventory.purchasing, MOD-07).
func journalReceipt(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, receiptID uuid.UUID) (bool, error) {
	r, err := q.ReceiptForJournal(ctx, store.ReceiptForJournalParams{BusinessID: businessID, ID: receiptID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: receipt %s: %w", receiptID, err)
	}
	if b.tooEarly(r.ReceivedAt) || r.Total <= 0 {
		return false, nil
	}
	inv, err := b.id(api.KeyInventory)
	if err != nil {
		return false, err
	}
	pay, err := b.id(api.KeyPayable)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(inv, r.Total, "")
	l.add(pay, -r.Total, "")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(r.OutletID), date: asDate(r.LocalDate), at: r.ReceivedAt, srcType: api.SourcePurchaseReceipt, srcID: receiptID,
		kind: api.KindPost, memo: "Barang masuk " + r.Number, legs: l,
	})
	return wrote, err
}

// journalSupplierPayment books a payment on a supplier bill: debt down, cash or bank down.
func journalSupplierPayment(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, paymentID uuid.UUID) (bool, error) {
	p, err := q.SupplierPaymentForJournal(ctx, store.SupplierPaymentForJournalParams{BusinessID: businessID, ID: paymentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: supplier payment %s: %w", paymentID, err)
	}
	if b.tooEarly(p.PaidAt) || p.Amount <= 0 {
		return false, nil
	}
	kind := "bank"
	if p.Method == "cash" {
		kind = "cash"
	}
	money, err := b.moneyAccount(kind)
	if err != nil {
		return false, err
	}
	pay, err := b.id(api.KeyPayable)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(pay, p.Amount, "")
	l.add(money, -p.Amount, "")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(p.OutletID), date: asDate(p.LocalDate), at: p.PaidAt, srcType: api.SourceSupplierPayment, srcID: paymentID,
		kind: api.KindPost, memo: "Bayar hutang supplier " + p.ReceiptNumber, legs: l,
	})
	return wrote, err
}

// journalPurchaseReturn books goods sent back to a supplier (PAR-13): the supplier debt goes down and the
// inventory goes down by the same value (qty x unit cost of the lines). Whether the return took the amount off open
// bills or became a credit note, the debt side is the same; a credit note spent later is a payment of method
// 'credit', which is not journaled again.
func journalPurchaseReturn(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, returnID uuid.UUID) (bool, error) {
	r, err := q.ReturnForJournal(ctx, store.ReturnForJournalParams{BusinessID: businessID, ID: returnID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("accounting: purchase return %s: %w", returnID, err)
	}
	if r.SentAt == nil || b.tooEarly(*r.SentAt) || r.Total <= 0 {
		return false, nil
	}
	inv, err := b.id(api.KeyInventory)
	if err != nil {
		return false, err
	}
	pay, err := b.id(api.KeyPayable)
	if err != nil {
		return false, err
	}
	l := newLegs()
	l.add(pay, r.Total, "")
	l.add(inv, -r.Total, "")
	_, wrote, err := post(ctx, q, businessID, entry{
		outlet: outletOf(r.OutletID), date: asDate(r.LocalDate), at: *r.SentAt, srcType: api.SourcePurchaseReturn, srcID: returnID,
		kind: api.KindPost, memo: "Retur ke supplier " + r.Number, legs: l,
	})
	return wrote, err
}
