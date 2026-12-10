// Package sales applies what the cashier sells. Today that is one thing: the order.complete
// mutation of a push (docs/specs/sales.md, docs/architecture/offline-sync.md section 3).
//
// A sale is a fact: the goods left and the money changed hands before the device could ask. So
// the handler stores whatever it can store and flags what is odd (needs_review), and rejects only
// what cannot be stored at all (no such variant, a payload that is not a sale). Every total is
// recomputed with core/sales/money; the device's numbers are kept only as a claim, and a
// difference sets orders.total_mismatch.
package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
)

// OrderComplete is the handler to register for api.MutationOrderComplete.
func OrderComplete() syncapi.Handler { return syncapi.HandlerFunc(complete) }

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func complete(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	p, err := parse(m.Payload, d.BusinessID, d.OutletID, d.ID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	o := &p.Order

	// Exactly once. core/sync already answers a resend of the same mutation; this answers the
	// same sale arriving in another mutation (an outbox rebuilt after a reinstall). Nothing is
	// written twice and nothing is published twice.
	// An order the server already has is an open bill being paid (CORE-14) or, when closed, either
	// that same sale again or a second payment for it (openbill_complete.go).
	existing, err := findExisting(ctx, q, d, p)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if existing != nil && existing.resend {
		return syncapi.Verdict{}, nil
	}

	var review []string
	flag := func(code string) {
		for _, c := range review {
			if c == code {
				return
			}
		}
		review = append(review, code)
	}

	// Who. The device token proves the tablet, not the person (core/sync/api: Handler).
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectUnknownActor, "Kasir bukan anggota usaha ini").
			WithDetail("actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if actor.Status != "active" {
		flag(api.ReviewActorDisabled) // the sale happened; the cashier was disabled before it arrived
	}
	if !actor.OutletOk.Valid || !actor.OutletOk.Bool {
		flag(api.ReviewActorOutlet)
	}
	if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.OrderCreate) {
		flag(api.ReviewActorPermission)
	}
	createdBy := o.CreatedBy
	if createdBy != uuid.Nil && createdBy != m.ActorID {
		if _, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: createdBy, OutletID: d.OutletID}); errors.Is(err, pgx.ErrNoRows) {
			createdBy = uuid.Nil
		} else if err != nil {
			return syncapi.Verdict{}, err
		}
	}
	if createdBy == uuid.Nil {
		if o.CreatedBy != uuid.Nil {
			flag(api.ReviewCreatorUnknown)
		}
		createdBy = m.ActorID
	}

	// What. The variants must exist; the cost is the one of this moment (a snapshot for margins).
	ids := make([]uuid.UUID, len(p.Lines))
	for i, l := range p.Lines {
		ids[i] = l.VariantID
	}
	costRows, err := q.ListVariantCosts(ctx, store.ListVariantCostsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	costs := make(map[uuid.UUID]pgtype.Int8, len(costRows))
	for _, r := range costRows {
		costs[r.ID] = r.Cost
	}
	for _, l := range p.Lines {
		if _, ok := costs[l.VariantID]; !ok {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectUnknownVariant, "Produk tidak dikenal").
				WithDetail("variant_id %s tidak ada di katalog usaha ini.", l.VariantID)
		}
	}

	// The fee flag of a line is the till's copy of the product flag. The money follows what the cashier charged
	// (the till may have been offline when the flag changed, and the sale cannot be recomputed after the fact); a
	// flag that differs from the catalog is flagged for review when it can change a fee (docs/specs/sales.md 11b).
	if hasFlagFee(o.Fees) {
		flagRows, err := q.ListVariantFeeFlags(ctx, store.ListVariantFeeFlagsParams{BusinessID: d.BusinessID, Ids: ids})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		catalog := make(map[uuid.UUID]bool, len(flagRows))
		for _, r := range flagRows {
			catalog[r.ID] = r.FeeFlag
		}
		for _, l := range p.Lines {
			if catalog[l.VariantID] != l.FeeFlag {
				flag(api.ReviewFeeFlagMismatch)
				break
			}
		}
	}

	// How it was paid: every method must be one the business has (CORE-18). Cash and manual methods
	// (card, transfer, the owner's own) are applied from a push; QRIS comes through payment intents
	// and receivables through their own flow, so those are refused here until they exist.
	methodCodes := make([]string, 0, len(p.Payments))
	for _, pay := range p.Payments {
		methodCodes = append(methodCodes, pay.MethodCode)
	}
	methodRows, err := q.ListPaymentMethodsByCode(ctx, store.ListPaymentMethodsByCodeParams{BusinessID: d.BusinessID, Codes: methodCodes})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	methods := make(map[string]store.ListPaymentMethodsByCodeRow, len(methodRows))
	for _, r := range methodRows {
		methods[r.Code] = r
	}
	for _, pay := range p.Payments {
		mt, ok := methods[pay.MethodCode]
		if !ok || (mt.Kind != "cash" && mt.Kind != "manual" && mt.Kind != kindReceivable && mt.Kind != kindQRIS) || (mt.Kind == "cash") != (pay.MethodCode == methodCash) {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectUnsupportedPay, "Metode bayar tidak didukung").
				WithDetail("Metode %q tidak ada di usaha ini atau belum bisa diterapkan dari push.", pay.MethodCode)
		}
		if !mt.Enabled {
			flag(api.ReviewMethodDisabled) // switched off after the device last pulled; the money was taken
		}
	}
	for i := range p.Payments {
		pay := &p.Payments[i]
		if pay.MethodCode == methodCash {
			continue
		}
		// A non-cash payment is exactly its amount: change exists only for cash (CORE-19 rule 2).
		if pay.ChangeDue != nil && *pay.ChangeDue != 0 {
			return syncapi.Verdict{}, invalid("Kembalian hanya untuk tunai; pembayaran %s punya change_due.", pay.MethodCode)
		}
		pay.Tendered, pay.ChangeDue = nil, nil
	}
	if err := claimQRISPayments(ctx, q, d, p.Order.ID, p.Payments, methods); err != nil {
		return syncapi.Verdict{}, err
	}

	// How much: recomputed from the order's own copied rates (CORE-13 rule 6).
	serviceTypes := o.ServiceOrderTypes
	if serviceTypes == nil {
		if serviceTypes, err = q.GetServiceOrderTypes(ctx, d.BusinessID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
	}
	if existing != nil && existing.order.Status == "open" {
		o.roundingAdjust = existing.order.RoundingAdjust // a split child carries its share (CORE-15)
	}
	res, discounted := recompute(p, serviceTypes)
	if discounted {
		flag(api.ReviewDiscountUnverified)
	}
	mismatch := o.Subtotal != res.Subtotal || o.DiscountTotal != res.DiscountTotal ||
		o.ServiceChargeTotal != res.ServiceChargeTotal || o.TaxTotal != res.TaxTotal || o.FeeTotal != res.FeeTotal ||
		o.Rounding != res.Rounding || o.Total != res.Total
	for i, l := range p.Lines {
		if l.Gross != res.Lines[i].Gross || l.Net != res.Lines[i].Net {
			mismatch = true
		}
	}
	var paid int64
	if existing != nil {
		paid = existing.priorPaid // taken earlier by order.add_payment, not repeated in this payload
	}
	for _, pay := range p.Payments {
		if existing != nil && existing.recorded[pay.ID] {
			paid += pay.Amount // recorded by order.add_payment; counted once
			continue
		}
		paid += pay.Amount
		if pay.MethodCode == methodCash && *pay.Tendered-*pay.ChangeDue != pay.Amount {
			flag(api.ReviewCashInconsistent)
		}
	}
	switch {
	case paid < res.Total:
		flag(api.ReviewPaymentShort)
	case paid > res.Total:
		flag(api.ReviewPaymentOver)
	}

	// Discount limits (CORE-12 rule 3). Who gave a discount may give up to their own limit; above
	// it, a supervisor approval in the mutation (CORE-07, core/staff/api) must cover the size, and a
	// reason is required (rule 4). The discount already happened, so a missing or invalid approval
	// flags the sale instead of refusing it.
	discounts, err := checkDiscounts(ctx, tx, d, m, p, res, actor.DiscountLimitBp, createdBy, flag)
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// The customer of the sale and its kasbon, if any (CORE-30, CORE-20; receivable.go).
	customer, kas, err := prepareKasbon(ctx, tx, d, m, p, res.Total, methods,
		auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove), flag)
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// The receipt number comes from the device and is unique per business. A clash means two
	// devices were given the same code, or a bug; the sale is kept under a suffixed number.
	number := o.Number
	if existing != nil {
		number = existing.order.Number // an open bill keeps the number it was saved with
	} else {
		codes, err := q.GetDeviceCodes(ctx, store.GetDeviceCodesParams{BusinessID: d.BusinessID, DeviceID: d.ID})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !strings.HasPrefix(number, codes.OutletCode+"-"+codes.DeviceCode+"-") {
			flag(api.ReviewNumberForeign)
		}
		if _, err := q.GetOrderIDByNumber(ctx, store.GetOrderIDByNumberParams{BusinessID: d.BusinessID, Number: number}); err == nil {
			flag(api.ReviewNumberConflict)
			number = fmt.Sprintf("%s~%s", number, strings.ReplaceAll(o.ID.String(), "-", "")[:8])
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
	}

	// The shift is Yoga's #27: until shift.open is applied the server may not know it. The sale
	// keeps the claim in ext and links nothing, rather than refusing money that was taken.
	shift := uuid.NullUUID{}
	if o.ShiftID != nil {
		if _, err := q.GetOpenShiftOfDevice(ctx, store.GetOpenShiftOfDeviceParams{BusinessID: d.BusinessID, ID: *o.ShiftID, DeviceID: d.ID}); err == nil {
			shift = nullUUID(*o.ShiftID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
	}

	if mismatch {
		flag(api.ReviewTotalMismatch)
	}
	review = sortReview(review)
	closedAt := m.CreatedAt
	if o.ClosedAt != nil && !o.ClosedAt.IsZero() {
		closedAt = *o.ClosedAt
	}
	ext := map[string]any{"mutation_id": m.ID, "claimed_total": o.Total}
	if number != o.Number {
		ext["claimed_number"] = o.Number
	}
	if o.ShiftID != nil && !shift.Valid {
		ext["claimed_shift_id"] = *o.ShiftID
	}
	if len(review) > 0 {
		ext["review"] = review
	}
	extJSON, _ := json.Marshal(ext)

	if existing != nil {
		if err := linkCustomer(ctx, tx, d, existing.order.ID, customer); err != nil {
			return syncapi.Verdict{}, err
		}
		v, err := finishExisting(ctx, tx, d, m, p, existing, sale{
			res: res, paid: paid, mismatch: mismatch, review: review, costs: costs, discounts: discounts,
			shift: shift, closedAt: closedAt, ext: extJSON, createdBy: createdBy,
		})
		if err == nil {
			err = openKasbon(ctx, tx, d, m, kas, existing.order.ID, closedAt)
		}
		return v, err
	}

	n, err := q.InsertOrder(ctx, store.InsertOrderParams{
		ID: o.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: d.ID, ShiftID: shift,
		Number: number, Channel: o.Channel, OrderType: text(o.OrderType), Label: text(o.Label),
		TaxRateBp: int32(o.TaxRateBP), TaxInclusive: o.TaxInclusive, TaxIncludesService: o.TaxIncludesService,
		ServiceChargeBp: int32(o.ServiceChargeBP), RoundingMode: o.RoundingMode, RoundingUnit: int32(o.RoundingUnit),
		Subtotal: res.Subtotal, DiscountTotal: res.DiscountTotal, ServiceChargeTotal: res.ServiceChargeTotal,
		TaxTotal: res.TaxTotal, FeeTotal: res.FeeTotal, Charges: charges{Taxes: o.Taxes, Fees: o.Fees}.detail(res, o.OrderType),
		Rounding: res.Rounding, Total: res.Total, PaidTotal: paid,
		TotalMismatch: mismatch, CreatedBy: createdBy, CreatedAt: o.CreatedAt,
		ClosedBy: nullUUID(m.ActorID), ClosedAt: &closedAt, Ext: extJSON, CustomerID: customer,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		// Either the same sale committed a moment ago in a concurrent mutation (then it is
		// visible now and there is nothing left to do), or the id belongs to another business.
		if _, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: d.BusinessID, ID: o.ID}); err == nil {
			return syncapi.Verdict{}, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
		if _, err := q.GetOrderIDByNumber(ctx, store.GetOrderIDByNumberParams{BusinessID: d.BusinessID, Number: number}); err == nil {
			// Another order took this receipt number since the check above. Temporary: the next
			// attempt sees the clash and stores the sale under a suffixed number.
			return syncapi.Verdict{}, errors.New("receipt number taken concurrently")
		}
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectOrderIDForeign, "ID pesanan sudah dipakai")
	}

	for i, l := range p.Lines {
		at := l.CreatedAt
		if at.IsZero() {
			at = o.CreatedAt
		}
		n, err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
			ID: l.ID, BusinessID: d.BusinessID, OrderID: o.ID, VariantID: l.VariantID,
			ProductName: l.ProductName, VariantName: l.VariantName, CategoryID: nullUUIDPtr(l.CategoryID),
			Qty:       pgtype.Numeric{Int: big.NewInt(l.qtyMilli), Exp: -3, Valid: true},
			UnitPrice: l.UnitPrice, Modifiers: l.Modifiers, ModifiersTotal: l.ModifiersTotal,
			Gross: res.Lines[i].Gross, LineDiscount: res.Lines[i].LineDiscount,
			OrderDiscountAlloc: res.Lines[i].OrderDiscountAlloc, Net: res.Lines[i].Net,
			TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag, CostSnapshot: costs[l.VariantID],
			Note: pgtype.Text{String: l.Note, Valid: l.Note != ""}, CreatedBy: createdBy, CreatedAt: at,
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectLineIDTaken, "ID baris sudah dipakai").
				WithDetail("Baris %s sudah ada di pesanan lain.", l.ID)
		}
	}

	for _, dr := range discounts {
		n, err := q.InsertOrderDiscount(ctx, dr)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectDiscountIDTaken, "ID diskon sudah dipakai").
				WithDetail("Diskon %s sudah ada di pesanan lain.", dr.ID)
		}
	}

	paidMethods := make([]string, 0, len(p.Payments))
	for _, pay := range p.Payments {
		at := pay.CreatedAt
		if at.IsZero() {
			at = closedAt
		}
		n, err := q.InsertPayment(ctx, store.InsertPaymentParams{
			ID: pay.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: nullUUID(d.ID), ShiftID: shift,
			OrderID: nullUUID(o.ID), MethodCode: pay.MethodCode, Amount: pay.Amount,
			Tendered: int8Ptr(pay.Tendered), ChangeDue: int8Ptr(pay.ChangeDue), Reference: text(pay.Reference),
			CreatedBy: nullUUID(m.ActorID), CreatedAt: at, IntentID: nullUUIDPtr(pay.IntentID), ProviderCode: providerText(pay.providerCode),
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectPaymentIDTaken, "ID pembayaran sudah dipakai").
				WithDetail("Pembayaran %s sudah ada.", pay.ID)
		}
		paidMethods = append(paidMethods, pay.MethodCode)
		if err := publish(ctx, tx, d, m, "payment.captured", map[string]any{
			"payment_id": pay.ID, "order_id": o.ID, "method_code": pay.MethodCode, "amount": pay.Amount,
		}, at); err != nil {
			return syncapi.Verdict{}, err
		}
	}

	if err := openKasbon(ctx, tx, d, m, kas, o.ID, closedAt); err != nil {
		return syncapi.Verdict{}, err
	}

	if err := publish(ctx, tx, d, m, "order.paid", map[string]any{
		"order_id": o.ID, "number": number, "total": res.Total, "paid_total": paid,
		"channel": o.Channel, "order_type": o.OrderType, "shift_id": nullIfZero(shift), "methods": paidMethods, "lines": len(p.Lines),
		"customer_id": nullIfZero(customer),
	}, closedAt); err != nil {
		return syncapi.Verdict{}, err
	}

	if len(review) > 0 {
		return syncapi.Verdict{NeedsReview: true, Code: review[0]}, nil
	}
	return syncapi.Verdict{}, nil
}

func publish(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, typ string, payload map[string]any, at time.Time) error {
	ev, err := events.New(typ, d.BusinessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID, ev.DeviceID, ev.ActorID = nullUUID(d.OutletID), nullUUID(d.ID), nullUUID(m.ActorID)
	if !at.IsZero() && !at.After(time.Now()) {
		ev.OccurredAt = at.UTC()
	}
	return events.Publish(ctx, tx, ev)
}
