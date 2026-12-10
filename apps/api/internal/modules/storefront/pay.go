package storefront

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	paymentsapi "pos/api/internal/core/payments/api"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/tenant"
)

func devOf(businessID uuid.UUID) paymentsapi.Device {
	return paymentsapi.Device{BusinessID: businessID}
}

// addEvent writes one entry of the history of an order (append-only).
func addEvent(ctx context.Context, q *store.Queries, businessID, orderID uuid.UUID, kind, from, to, note string, actor uuid.UUID) error {
	return q.InsertEvent(ctx, store.InsertEventParams{
		ID: newID(), BusinessID: businessID, OrderID: orderID, Kind: kind,
		FromStatus: text(from), ToStatus: text(to), Note: text(note), ActorID: nullUUID(actor),
	})
}

// visibleToTill says whether the cashier devices should hold the order: confirmed or being prepared and no bill made yet.
func visibleToTill(status string, linked bool) bool {
	return !linked && (status == api.StatusConfirmed || status == api.StatusProcessing)
}

// logOrder tells the tablets to pull (or drop) the order. Last in the transaction: the change_log lock is held until commit.
func logOrder(ctx context.Context, q *store.Queries, businessID, outletID, id uuid.UUID, visible bool) error {
	op := "archive"
	if visible {
		op = "upsert"
	}
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, OutletID: nullUUID(outletID), Entity: api.EntityOrder, EntityID: id, Op: op})
}

// insertOrder stores the order, its lines, the buyer, the shipment row and the first history entry in one transaction,
// then asks for the QRIS charge outside it (the provider call may take seconds).
func (s *Service) insertOrder(ctx context.Context, businessID uuid.UUID, in api.NewOrder, g quoteStage, sel *api.ShippingOption, hash string) (api.Tracking, error) {
	var (
		intentID, billID uuid.UUID
		methodCode       string
		outletID         = g.st.OutletID
	)
	billID = newID()
	status := api.PaymentUnpaid
	if in.PayMethod == api.PayQRIS {
		status = api.PaymentAwaiting
		intentID = newID()
	}
	if in.PayMethod == api.PayQRIS && g.cart.goods <= 0 {
		return api.Tracking{}, api.ErrInvalid.WithDetail("Pesanan senilai nol tidak bisa dibayar QRIS.")
	}
	code, err := newCode()
	if err != nil {
		return api.Tracking{}, err
	}
	var out api.Tracking
	created := false
	err = s.tx(ctx, businessID, true, func(ctx context.Context, tx pgx.Tx, q *store.Queries) error {
		if in.PayMethod == api.PayQRIS {
			m, err := q.QuoteMethod(ctx, businessID)
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrMethodOff.WithDetail("Tidak ada metode QRIS yang aktif.")
			}
			if err != nil {
				return err
			}
			methodCode = m
		}
		n, err := q.InsertOrder(ctx, store.InsertOrderParams{
			ID: in.ID, BusinessID: businessID, OutletID: outletID, Code: code, TokenHash: hash, Fulfillment: sel.Fulfillment,
			PayMethod: in.PayMethod, PaymentStatus: status, GoodsTotal: g.cart.goods, ShippingFee: sel.Fee, Total: g.cart.goods + sel.Fee,
			BillID: billID, IntentID: nullUUID(intentID), Note: text(in.Note), Pricing: pricingCopy(g.rates),
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && strings.Contains(pg.ConstraintName, "storefront_orders_token") {
			return api.ErrTokenTaken
		}
		if err != nil {
			return err
		}
		if n == 0 { // a parallel request of the same id won: it is the same order when the token is the same
			o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: in.ID})
			if err != nil || o.TokenHash != hash {
				return api.ErrInvalid.WithDetail("id sudah dipakai.")
			}
			out, err = s.trackOf(ctx, q, businessID, in.ID)
			return err
		}
		created = true
		for i, l := range g.cart.lines {
			if err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
				ID: newID(), BusinessID: businessID, OrderID: in.ID, LineNo: int32(i), VariantID: l.row.ID, ProductID: l.row.ProductID,
				ProductName: l.row.ProductName, VariantName: l.row.VariantName, CategoryID: l.row.CategoryID, Qty: int32(l.qty),
				UnitPrice: l.row.Price, Gross: l.gross, TaxExempt: l.row.TaxExempt,
			}); err != nil {
				return err
			}
		}
		holds := make([]holdLine, 0, len(g.cart.lines))
		for _, l := range g.cart.lines {
			holds = append(holds, holdLine{variant: l.row.ID, product: l.row.ProductID, qty: l.qty})
		}
		if err := s.reserve(ctx, tx, q, businessID, outletID, in.ID, in.PayMethod, holds); err != nil {
			return err
		}
		if err := q.InsertBuyer(ctx, store.InsertBuyerParams{BusinessID: businessID, OrderID: in.ID, Recipient: in.Buyer.Recipient,
			Phone: text(in.Buyer.Phone), Address: text(in.Buyer.Address), City: text(in.Buyer.City)}); err != nil {
			return err
		}
		if sel.Fulfillment != api.FulfillPickup {
			sh := store.InsertShipmentParams{ID: newID(), BusinessID: businessID, OrderID: in.ID, CourierName: sel.Name, Service: "",
				Fee: sel.Fee, Sample: sel.Sample, WeightG: int32(g.cart.weightG)}
			if sel.Fulfillment == api.FulfillCourier {
				sh.Kind, sh.ProviderCode, sh.Service = "provider", text(s.courier.Code()), sel.Code
			} else {
				sh.Kind = "own_courier"
			}
			if err := q.InsertShipment(ctx, sh); err != nil {
				return err
			}
		}
		if err := addEvent(ctx, q, businessID, in.ID, "created", "", api.StatusAwaitingPayment, "", uuid.Nil); err != nil {
			return err
		}
		out, err = s.trackOf(ctx, q, businessID, in.ID)
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Tracking{}, api.ErrShopNotFound
	}
	if err != nil || in.PayMethod != api.PayQRIS || out.Payment.Status != api.PaymentAwaiting || !created {
		if err == nil {
			s.fillCharge(ctx, businessID, &out)
		}
		return out, err
	}
	// The charge is made for exactly the order total (goods; no fee is shipped for QRIS) and for the bill id the server fixed (as fnb.qr_order pay-now).
	if _, err := s.charges.CreateGuest(ctx, paymentsapi.CreateGuestIntent{
		ID: intentID, OrderID: billID, BusinessID: businessID, OutletID: outletID, MethodCode: methodCode, Amount: g.cart.goods + sel.Fee,
	}); err != nil {
		s.failPayment(ctx, businessID, in.ID, "QRIS tidak bisa dibuat.")
		return api.Tracking{}, api.ErrPayUnavail
	}
	return s.readTrack(ctx, businessID, in.ID)
}

// pricingCopy is the copy of the business rates the order was quoted with, in the shape of the cashier's Pricing block: the
// till prices the bill opened from the order with it (the shipping fee is added there as a fee after rounding), so the bill
// total is the order total whatever the owner changes in the settings afterwards.
func pricingCopy(r salesapi.Rates) []byte {
	if r.RoundingMode == "" {
		r.RoundingMode = "none"
	}
	if r.RoundingUnit < 1 {
		r.RoundingUnit = 1
	}
	return r.PricingJSON()
}

func (s *Service) readTrack(ctx context.Context, businessID, id uuid.UUID) (api.Tracking, error) {
	var out api.Tracking
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = s.trackOf(ctx, q, businessID, id)
		return err
	})
	if err == nil {
		s.fillCharge(ctx, businessID, &out)
	}
	return out, err
}

// failPayment ends an order whose QRIS charge failed, expired or was cancelled: nothing was paid, so it is cancelled.
func (s *Service) failPayment(ctx context.Context, businessID, id uuid.UUID, reason string) {
	_ = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		return markFailed(ctx, q, businessID, id, reason)
	})
}

// syncPayment reads the intent of a QRIS order that waits for its money and moves the order on: paid and confirmed when the
// provider captured exactly the order total, ended when the intent expired, failed or was cancelled. A captured amount that
// differs leaves the order waiting; the money is an orphan payment for the owner (US-064). Errors are not the caller's.
func (s *Service) syncPayment(ctx context.Context, businessID, id uuid.UUID) {
	if !s.qrisReady() {
		return
	}
	var o store.GetOrderRow
	if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		o, err = q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: id})
		return err
	}); err != nil {
		return
	}
	if o.PayMethod != api.PayQRIS || o.PaymentStatus != api.PaymentAwaiting || !o.IntentID.Valid {
		return
	}
	it, err := s.intents.Get(ctx, devOf(businessID), o.IntentID.UUID)
	if err != nil {
		return // the charge was not made (a crash after the order was stored): still waiting
	}
	switch it.Status {
	case paymentsapi.IntentCaptured:
		if it.CapturedAmount == nil || *it.CapturedAmount != o.Total {
			return
		}
		_ = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
			return markPaid(ctx, q, businessID, id)
		})
	case paymentsapi.IntentExpired, paymentsapi.IntentCancelled, paymentsapi.IntentFailed:
		s.failPayment(ctx, businessID, id, "Pembayaran QRIS tidak selesai.")
	}
}

// markPaid moves a QRIS order that waits for its money to paid and confirmed and shows it to the till. Idempotent: an order
// that is no longer waiting is left as it is. The caller checked that the captured amount equals the order total.
func markPaid(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) error {
	cur, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: businessID, ID: id})
	if err != nil || cur.PaymentStatus == api.PaymentPaid || cur.Status != api.StatusAwaitingPayment {
		return err
	}
	if _, err := q.SetOrderPayment(ctx, store.SetOrderPaymentParams{BusinessID: businessID, ID: id, PaymentStatus: api.PaymentPaid}); err != nil {
		return err
	}
	if _, err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: id, Status: api.StatusConfirmed, FromStatus: cur.Status}); err != nil {
		return err
	}
	// Paid money confirms the order whatever the clock says: the hold no longer lapses.
	if err := q.SetHoldExpiry(ctx, store.SetHoldExpiryParams{BusinessID: businessID, OrderID: id}); err != nil {
		return err
	}
	if err := addEvent(ctx, q, businessID, id, "payment", "", "", "QRIS diterima", uuid.Nil); err != nil {
		return err
	}
	if err := addEvent(ctx, q, businessID, id, "status", cur.Status, api.StatusConfirmed, "", uuid.Nil); err != nil {
		return err
	}
	return logOrder(ctx, q, businessID, cur.OutletID, id, true)
}

// markFailed ends a QRIS order whose intent expired, failed or was cancelled (nothing was paid), inside the caller's transaction.
func markFailed(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, reason string) error {
	o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: businessID, ID: id})
	if err != nil || o.Status != api.StatusAwaitingPayment || o.PaymentStatus == api.PaymentPaid {
		return err
	}
	if _, err := q.SetOrderPayment(ctx, store.SetOrderPaymentParams{BusinessID: businessID, ID: id, PaymentStatus: api.PaymentFailed}); err != nil {
		return err
	}
	if _, err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: id, Status: api.StatusCancelled, FromStatus: o.Status}); err != nil {
		return err
	}
	if err := q.ReleaseHolds(ctx, store.ReleaseHoldsParams{BusinessID: businessID, OrderID: id}); err != nil {
		return err
	}
	return addEvent(ctx, q, businessID, id, "status", o.Status, api.StatusCancelled, reason, uuid.Nil)
}

// reconcile moves the QRIS orders of the business that still wait, so a buyer who paid and closed the page does not leave
// the owner without the order: the owner opening the list is enough.
func (s *Service) reconcile(ctx context.Context, businessID uuid.UUID) {
	if !s.qrisReady() {
		return
	}
	var rows []store.ListAwaitingPayRow
	if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		rows, err = q.ListAwaitingPay(ctx, store.ListAwaitingPayParams{BusinessID: businessID, Since: s.now().Add(-api.PaymentWindow)})
		return err
	}); err != nil {
		return
	}
	for _, r := range rows {
		s.syncPayment(ctx, businessID, r.ID)
	}
}

// SimulatePay implements api.Public: the mock provider's "bayar" button. It sends the signed notification through the same
// webhook path as a real provider (Intents.Simulate); off unless the simulator is on.
func (s *Service) SimulatePay(ctx context.Context, token string) (api.Tracking, error) {
	businessID, id, err := s.findOrder(ctx, token)
	if err != nil {
		return api.Tracking{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	if !s.simulatorOn() {
		return api.Tracking{}, paymentsapi.ErrSimulatorOff
	}
	var intent uuid.NullUUID
	err = s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: id})
		intent = o.IntentID
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Tracking{}, api.ErrOrderNotFound
	}
	if err != nil {
		return api.Tracking{}, err
	}
	if !intent.Valid {
		return api.Tracking{}, paymentsapi.ErrSimulatorOff
	}
	if _, err := s.intents.Simulate(ctx, businessID, intent.UUID, "paid", nil); err != nil {
		return api.Tracking{}, err
	}
	return s.Track(ctx, token)
}
