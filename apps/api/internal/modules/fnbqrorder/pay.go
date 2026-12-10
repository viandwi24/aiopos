package fnbqrorder

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	paymentsapi "pos/api/internal/core/payments/api"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/tenant"
)

// Pay now (PAR-11): the guest pays the order by QRIS on the phone before the cashier sees it. The module makes no
// money row: it asks core/payments for an intent (made for the bill the till will create, bill_id, fixed by the
// server), waits until the provider captured exactly the total, and only then shows the request to the till, which
// writes the ordinary QRIS payment with that intent (core/sales/qris.go). Money nobody uses is an orphan payment.

// pendingCharge is the intent to make after the transaction that stored the request.
type pendingCharge struct {
	intentID, billID, outletID uuid.UUID
	method                     string
	amount                     int64
}

// rates reads the business settings the total needs. A dine-in order pays the service charge when the business says so.
func (s *Service) rates(ctx context.Context, businessID uuid.UUID) (salesapi.Rates, error) {
	st, err := s.settings.Get(ctx, businessID)
	if err != nil {
		return salesapi.Rates{}, err
	}
	taxes, fees := salesapi.ChargesOf(st, "dine_in")
	return salesapi.Rates{
		TaxRateBP: int64(st.TaxRateBP), TaxInclusive: st.TaxInclusive, TaxIncludesService: st.TaxIncludesService,
		ServiceChargeBP: int64(st.ServiceChargeBP), ServiceApplies: st.OrderTypesEnabled && slices.Contains(st.ServiceOrderTypes, "dine_in"),
		RoundingMode: st.RoundingMode, RoundingUnit: int64(st.RoundingUnit), Taxes: taxes, Fees: fees,
	}, nil
}

// quote totals the priced lines with the business rates and fills the pay-now columns of the insert.
func (s *Service) quote(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, lines []priced, rates salesapi.Rates, ins *store.InsertQrOrderParams) (*pendingCharge, error) {
	method, err := q.QrQuoteMethod(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, api.ErrPayUnavailable.WithDetail("Tidak ada metode QRIS yang aktif.")
	}
	if err != nil {
		return nil, err
	}
	in := make([]salesapi.PricedLine, len(lines))
	for i, l := range lines {
		in[i] = salesapi.PricedLine{UnitPrice: l.variant.Price, ModifiersTotal: l.modTotal, Qty: int64(l.in.Qty), TaxExempt: l.variant.TaxExempt, FeeFlag: l.variant.FeeFlag}
	}
	quote := salesapi.QuoteOrder(in, rates)
	if quote.Total <= 0 {
		return nil, api.ErrInvalid.WithDetail("Pesanan senilai nol tidak bisa dibayar QRIS.")
	}
	billID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	intentID, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	ins.PayMode, ins.PaymentStatus = api.PayNow, api.PaymentAwaiting
	ins.Total = pgtype.Int8{Int64: quote.Total, Valid: true}
	ins.ServiceCharge, ins.Tax, ins.Rounding = quote.ServiceCharge, quote.Tax, quote.Rounding
	ins.BillID, ins.IntentID = nullUUID(billID), nullUUID(intentID)
	ins.PayPricing = rates.PricingJSON() // the till prices the bill with exactly these rates (PAR-16)
	return &pendingCharge{intentID: intentID, billID: billID, outletID: outletID, method: method, amount: quote.Total}, nil
}

// startCharge makes the intent (outside any transaction: the provider call may take seconds). When it fails the
// request ends with a reason, so a guest is never left waiting for a QR that does not exist.
func (s *Service) startCharge(ctx context.Context, p place, id uuid.UUID, c pendingCharge, out api.Placed) (api.Placed, error) {
	it, err := s.charges.CreateGuest(ctx, paymentsapi.CreateGuestIntent{
		ID: c.intentID, OrderID: c.billID, BusinessID: p.businessID, OutletID: c.outletID, MethodCode: c.method, Amount: c.amount,
	})
	if err != nil {
		s.failPayment(ctx, p.businessID, id, "QRIS tidak bisa dibuat. Bayar di kasir.")
		return api.Placed{}, err
	}
	if out.Payment != nil {
		s.fillCharge(out.Payment, &it)
	}
	return out, nil
}

// fillCharge puts what the guest scans on the payment: the QRIS content and when it expires, and whether the
// mock provider's "simulasi bayar" button is offered. Nothing is shown once the order is paid.
func (s *Service) fillCharge(pay *api.Payment, it *paymentsapi.Intent) {
	if pay.Status != api.PaymentAwaiting {
		return
	}
	if it != nil && it.Status == paymentsapi.IntentPending {
		pay.QRPayload = it.QRPayload
		exp := it.ExpiresAt
		pay.ExpiresAt = &exp
	}
	pay.Simulator = s.charges != nil && s.charges.Simulator()
}

// syncPayment reads the intent of a request and moves the request on: paid (shown to the till, change_log) when the
// provider captured exactly the total, ended when the intent expired, failed or was cancelled. A captured amount that
// differs leaves the request waiting; the money is an orphan payment for the owner (US-064).
func (s *Service) syncPayment(ctx context.Context, p place, a awaitingRow) (*paymentsapi.Intent, error) {
	it, err := s.intents.Get(ctx, paymentsapi.Device{BusinessID: p.businessID}, a.IntentID.UUID)
	if errors.Is(err, paymentsapi.ErrIntentNotFound) {
		return nil, nil // the charge was not made (a crash after the request was stored): still waiting
	}
	if err != nil {
		return nil, err
	}
	switch it.Status {
	case paymentsapi.IntentCaptured:
		if it.CapturedAmount != nil && *it.CapturedAmount == a.Total.Int64 {
			err = s.run.Tx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
				q := store.New(tx)
				n, err := q.MarkQrPaid(ctx, store.MarkQrPaidParams{BusinessID: p.businessID, ID: a.ID})
				if err != nil || n == 0 {
					return err
				}
				return q.InsertChangeLog(ctx, store.InsertChangeLogParams{
					BusinessID: p.businessID, OutletID: nullUUID(a.OutletID), Entity: api.EntityOrder, EntityID: a.ID, Op: "upsert",
				})
			})
		}
	case paymentsapi.IntentExpired, paymentsapi.IntentCancelled, paymentsapi.IntentFailed:
		s.failPayment(ctx, p.businessID, a.ID, "Pembayaran QRIS tidak selesai. Pesan lagi atau bayar di kasir.")
	}
	return &it, err
}

// awaitingRow is the shape both GetQrOrder and ListAwaitingPay can fill.
type awaitingRow struct {
	ID, OutletID uuid.UUID
	Total        pgtype.Int8
	IntentID     uuid.NullUUID
}

func (s *Service) failPayment(ctx context.Context, businessID, id uuid.UUID, reason string) {
	_ = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := store.New(tx).FailQrPayment(ctx, store.FailQrPaymentParams{BusinessID: businessID, ID: id, Reason: text(reason)})
		return err
	})
}

// reconcile moves the other pay-now requests of the business that are still waiting, so a guest who paid and closed
// the page does not leave the cashier without the order: any guest of the venue polling (or the owner opening the
// page) is enough. Errors are not the caller's: the next pass tries again.
func (s *Service) reconcile(ctx context.Context, p place, except uuid.UUID) {
	if !s.payNowReady() {
		return
	}
	var rows []store.ListAwaitingPayRow
	if err := s.run.ReadTx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		rows, err = store.New(tx).ListAwaitingPay(ctx, store.ListAwaitingPayParams{BusinessID: p.businessID, Since: s.now().Add(-api.PendingWindow)})
		return err
	}); err != nil {
		return
	}
	for _, r := range rows {
		if r.ID == except {
			continue
		}
		_, _ = s.syncPayment(ctx, p, awaitingRow{ID: r.ID, OutletID: r.OutletID, Total: r.Total, IntentID: r.IntentID})
	}
}

// SimulatePay implements api.Public: the mock provider's "bayar" button. It sends the signed notification through
// the same webhook path as a real provider (Intents.Simulate); off unless the simulator is on.
func (s *Service) SimulatePay(ctx context.Context, token string, id uuid.UUID) (api.Placed, error) {
	p, err := s.find(ctx, token)
	if err != nil {
		return api.Placed{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	if !s.payNowReady() || !s.charges.Simulator() {
		return api.Placed{}, paymentsapi.ErrSimulatorOff
	}
	var intent uuid.NullUUID
	err = s.run.ReadTx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.on(ctx, tx); err != nil {
			return api.ErrNotFound
		}
		o, err := store.New(tx).GetQrOrder(ctx, store.GetQrOrderParams{BusinessID: p.businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.TableID != nullUUID(p.tableID)) {
			return api.ErrOrderNotFound
		}
		intent = o.IntentID
		return err
	})
	if err != nil {
		return api.Placed{}, err
	}
	if !intent.Valid {
		return api.Placed{}, paymentsapi.ErrSimulatorOff
	}
	if _, err := s.intents.Simulate(ctx, p.businessID, intent.UUID, "paid", nil); err != nil {
		return api.Placed{}, err
	}
	return s.status(ctx, p, id)
}
