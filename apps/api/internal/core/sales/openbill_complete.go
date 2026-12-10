package sales

// order.complete for an order the server already has (CORE-14, offline-sync.md 5.1):
//
//   - an open bill being paid: it becomes paid as the paying tablet saw it. Lines another tablet
//     added meanwhile move to a new open bill with the same label (added_after_paid); a quantity
//     changed or a line voided meanwhile is overruled by what was paid (open_bill_changed).
//     Payments already taken with order.add_payment are not taken again.
//   - a closed order with the same payments: the same sale again; nothing is written (rule 3).
//   - a closed order with new payments: a second payment of the same bill. The money was taken, so
//     it is recorded on the order (paid_total above total) and shown to the owner as
//     double_payment (or paid_after_close for a bill that was split or voided).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// existingSale is an order of order.complete that the server already has, locked.
type existingSale struct {
	order *store.LockOpenOrderRow
	// recorded are the payments already on the order, by id.
	recorded map[uuid.UUID]bool
	// priorPaid is what was taken on the order by payments that the payload does not repeat.
	priorPaid int64
	// resend: the order is closed and every payment of the payload is already on it.
	resend bool
}

// findExisting locks the order of an order.complete if the server has it.
func findExisting(ctx context.Context, q *store.Queries, d syncapi.Device, p *payload) (*existingSale, error) {
	o, err := q.LockOpenOrder(ctx, store.LockOpenOrderParams{BusinessID: d.BusinessID, ID: p.Order.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock order %s: %w", p.Order.ID, err)
	}
	pays, err := q.ListPaymentsOfOrders(ctx, store.ListPaymentsOfOrdersParams{BusinessID: d.BusinessID, OrderIds: []uuid.UUID{o.ID}})
	if err != nil {
		return nil, err
	}
	e := &existingSale{order: &o, recorded: make(map[uuid.UUID]bool, len(pays))}
	for _, pay := range pays {
		e.recorded[pay.ID] = true
	}
	inPayload := map[uuid.UUID]bool{}
	allKnown := true
	for _, pay := range p.Payments {
		inPayload[pay.ID] = true
		if !e.recorded[pay.ID] {
			allKnown = false
		}
	}
	for _, pay := range pays {
		if !inPayload[pay.ID] {
			e.priorPaid += pay.Amount
		}
	}
	e.resend = o.Status != "open" && allKnown
	if !e.resend && o.OutletID != d.OutletID {
		return nil, reject(api.RejectWrongBusiness, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", o.ID)
	}
	return e, nil
}

// sale is what complete() worked out for a sale, handed to finishExisting.
type sale struct {
	res       money.OrderResult
	paid      int64
	mismatch  bool
	review    []string
	costs     map[uuid.UUID]pgtype.Int8
	discounts []store.InsertOrderDiscountParams
	shift     uuid.NullUUID
	closedAt  time.Time
	ext       []byte
	createdBy uuid.UUID
}

func finishExisting(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, p *payload, e *existingSale, s sale) (syncapi.Verdict, error) {
	q := store.New(tx)
	flags := openFlags{}
	if e.order.Status != "open" {
		if isPaid(e.order.Status) {
			flags.add(api.ReviewDoublePayment)
		} else {
			flags.add(api.ReviewPaidAfterClose)
		}
		for _, c := range s.review {
			flags.add(c)
		}
		if err := takePayments(ctx, tx, q, d, m, e, p.Payments, s.shift, s.closedAt, flags); err != nil {
			return syncapi.Verdict{}, err
		}
		return flags.verdict(nil), nil
	}

	// An open bill paid. Lines as paid: update the ones the server has, add the others.
	o := e.order
	lines, err := q.ListOpenOrderLines(ctx, store.ListOpenOrderLinesParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	server := make(map[uuid.UUID]store.ListOpenOrderLinesRow, len(lines))
	for _, l := range lines {
		server[l.ID] = l
	}
	paidIDs := make(map[uuid.UUID]bool, len(p.Lines))
	for i, l := range p.Lines {
		paidIDs[l.ID] = true
		r := s.res.Lines[i]
		if sl, ok := server[l.ID]; ok {
			if sl.Status != "active" || sl.QtyMilli != l.qtyMilli {
				flags.add(api.ReviewOpenBillChanged)
			}
			if err := q.SetPaidLine(ctx, store.SetPaidLineParams{
				Qty: milli(l.qtyMilli), UnitPrice: l.UnitPrice, Modifiers: l.Modifiers, ModifiersTotal: l.ModifiersTotal,
				Gross: r.Gross, LineDiscount: r.LineDiscount, OrderDiscountAlloc: r.OrderDiscountAlloc, Net: r.Net,
				TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag, Note: pgtype.Text{String: l.Note, Valid: l.Note != ""}, CostSnapshot: s.costs[l.VariantID],
				BusinessID: d.BusinessID, ID: l.ID, OrderID: o.ID,
			}); err != nil {
				return syncapi.Verdict{}, err
			}
			continue
		}
		at := l.CreatedAt
		if at.IsZero() {
			at = p.Order.CreatedAt
		}
		n, err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
			ID: l.ID, BusinessID: d.BusinessID, OrderID: o.ID, VariantID: l.VariantID,
			ProductName: l.ProductName, VariantName: l.VariantName, CategoryID: nullUUIDPtr(l.CategoryID),
			Qty: milli(l.qtyMilli), UnitPrice: l.UnitPrice, Modifiers: l.Modifiers, ModifiersTotal: l.ModifiersTotal,
			Gross: r.Gross, LineDiscount: r.LineDiscount, OrderDiscountAlloc: r.OrderDiscountAlloc, Net: r.Net,
			TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag, CostSnapshot: s.costs[l.VariantID],
			Note: pgtype.Text{String: l.Note, Valid: l.Note != ""}, CreatedBy: s.createdBy, CreatedAt: at,
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectLineIDTaken, "ID baris sudah dipakai").
				WithDetail("Baris %s sudah ada di pesanan lain.", l.ID)
		}
	}

	// Lines the payer did not see (added on another tablet meanwhile) are not paid: they move to
	// a new open bill with the same label.
	var later []store.ListOpenOrderLinesRow
	for _, l := range lines {
		if l.Status == "active" && !paidIDs[l.ID] {
			later = append(later, l)
		}
	}
	for _, dr := range s.discounts {
		n, err := q.InsertOrderDiscount(ctx, dr)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectDiscountIDTaken, "ID diskon sudah dipakai").
				WithDetail("Diskon %s sudah ada di pesanan lain.", dr.ID)
		}
	}

	for _, c := range s.review {
		flags.add(c)
	}
	var ext map[string]any
	_ = json.Unmarshal(s.ext, &ext)
	if ext == nil {
		ext = map[string]any{}
	}
	closedAt := s.closedAt
	if len(later) > 0 {
		o.Status = "paid" // the bill that carries the later lines over is made from a paid one
		to, err := carryOver(ctx, q, d, m, o, &flags)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		for i, l := range later {
			if err := q.MoveOpenLine(ctx, store.MoveOpenLineParams{ToOrderID: to.ID, BusinessID: d.BusinessID, ID: l.ID, FromOrderID: o.ID}); err != nil {
				return syncapi.Verdict{}, err
			}
			qty := l.QtyMilli
			if err := recordChange(ctx, q, d, m, i, lineChange{order: to.ID, line: l.ID, kind: "move", outcome: "applied", before: &qty, after: &qty, at: m.CreatedAt}); err != nil {
				return syncapi.Verdict{}, err
			}
		}
		if _, err := recomputeOpen(ctx, q, d, to); err != nil {
			return syncapi.Verdict{}, err
		}
		ext["carried_to"] = to.ID
	}
	if len(flags) > 0 {
		ext["review"] = []string(flags)
	}
	extJSON, _ := json.Marshal(ext)
	n, err := q.CloseOpenOrder(ctx, store.CloseOpenOrderParams{
		ShiftID: s.shift, OrderType: text(p.Order.OrderType), Subtotal: s.res.Subtotal, DiscountTotal: s.res.DiscountTotal,
		ServiceChargeTotal: s.res.ServiceChargeTotal, TaxTotal: s.res.TaxTotal, Rounding: s.res.Rounding, Total: s.res.Total,
		FeeTotal: s.res.FeeTotal, Charges: charges{Taxes: p.Order.Taxes, Fees: p.Order.Fees}.detail(s.res, p.Order.OrderType),
		PaidTotal: s.paid, TotalMismatch: s.mismatch, ClosedBy: nullUUID(m.ActorID), ClosedAt: &closedAt,
		Ext: extJSON, BusinessID: d.BusinessID, ID: o.ID,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		return syncapi.Verdict{}, fmt.Errorf("close open bill %s: not open any more", o.ID)
	}
	if _, err := q.ReleaseOpenOrderClaim(ctx, store.ReleaseOpenOrderClaimParams{BusinessID: d.BusinessID, OrderID: o.ID}); err != nil {
		return syncapi.Verdict{}, err
	}

	paidMethods := make([]string, 0, len(p.Payments))
	for _, pay := range p.Payments {
		paidMethods = append(paidMethods, pay.MethodCode)
	}
	if err := takePayments(ctx, tx, q, d, m, e, p.Payments, s.shift, closedAt, nil); err != nil {
		return syncapi.Verdict{}, err
	}
	if err := publish(ctx, tx, d, m, "order.paid", map[string]any{
		"order_id": o.ID, "number": o.Number, "total": s.res.Total, "paid_total": s.paid,
		"channel": o.Channel, "order_type": p.Order.OrderType, "shift_id": nullIfZero(s.shift), "methods": paidMethods,
		"lines": len(p.Lines), "open_bill": true, "customer_id": payloadCustomer(p.Order.CustomerID),
	}, closedAt); err != nil {
		return syncapi.Verdict{}, err
	}
	return flags.verdict(nil), nil
}

// takePayments stores the payments of the payload that the order does not have yet, each in the
// shift of the device that took it (a payment belongs to the shift open when it was paid), and
// announces each. With review set (a closed order), the amounts are added to paid_total and the
// codes kept in ext.review; an open bill being closed has its paid_total set by CloseOpenOrder.
func takePayments(ctx context.Context, tx pgx.Tx, q *store.Queries, d syncapi.Device, m syncapi.Mutation, e *existingSale,
	pays []paymentIn, shift uuid.NullUUID, at time.Time, review openFlags) error {
	var added int64
	for _, pay := range pays {
		if e.recorded[pay.ID] {
			continue
		}
		when := pay.CreatedAt
		if when.IsZero() {
			when = at
		}
		n, err := q.InsertPayment(ctx, store.InsertPaymentParams{
			ID: pay.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: nullUUID(d.ID), ShiftID: shift,
			OrderID: nullUUID(e.order.ID), MethodCode: pay.MethodCode, Amount: pay.Amount,
			Tendered: int8Ptr(pay.Tendered), ChangeDue: int8Ptr(pay.ChangeDue), Reference: text(pay.Reference),
			CreatedBy: nullUUID(m.ActorID), CreatedAt: when, IntentID: nullUUIDPtr(pay.IntentID), ProviderCode: providerText(pay.providerCode),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.New(apperr.KindUnprocessable, api.RejectPaymentIDTaken, "ID pembayaran sudah dipakai").
				WithDetail("Pembayaran %s sudah ada.", pay.ID)
		}
		added += pay.Amount
		if err := publish(ctx, tx, d, m, "payment.captured", map[string]any{
			"payment_id": pay.ID, "order_id": e.order.ID, "method_code": pay.MethodCode, "amount": pay.Amount,
		}, when); err != nil {
			return err
		}
	}
	if review == nil {
		return nil
	}
	ext := []byte("{}")
	if len(review) > 0 {
		// Kept apart from ext.review, which holds the codes of the sale itself.
		ext, _ = json.Marshal(map[string]any{"late_review": []string(review), "late_payment_mutation_id": m.ID})
	}
	return q.AddOrderPayment(ctx, store.AddOrderPaymentParams{Amount: added, Ext: ext, BusinessID: d.BusinessID, ID: e.order.ID})
}
