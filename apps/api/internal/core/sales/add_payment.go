package sales

// order.add_payment (CORE-15 rule 3, CORE-19): money taken for part of an open bill before it is
// paid in full, for "bagi rata" or "nominal bebas" paid at different moments or on different
// tablets. The payment belongs to the shift open on the paying device when it was taken (not the
// shift of the bill, nor the one open when the bill is closed). The bill stays open; the device
// closes it with order.complete, listing these payments again (they are not taken twice).
//
// A bill with a payment cannot be split per item any more (CORE-15 rule 5) nor voided whole
// (CORE-23). A payment for a bill that was paid, split or voided meanwhile is still recorded,
// because the money was taken, and shown to the owner (double_payment, paid_after_close). So is a
// payment that takes an open bill above its total (payment_over).

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// OrderAddPayment is the handler to register for api.MutationOrderAddPayment.
func OrderAddPayment() syncapi.Handler { return syncapi.HandlerFunc(addPayment) }

type addPaymentIn struct {
	OrderID uuid.UUID  `json:"order_id"`
	ShiftID *uuid.UUID `json:"shift_id"` // the shift open on the paying device
	Payment paymentIn  `json:"payment"`
}

func addPayment(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in addPaymentIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON order.add_payment yang benar.")
	}
	if in.OrderID == uuid.Nil {
		return syncapi.Verdict{}, invalid("order_id wajib.")
	}
	pay := &in.Payment
	if err := pay.validate(in.OrderID); err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	var flags openFlags
	if _, err := openActor(ctx, q, d, m.ActorID, &flags); err != nil {
		return syncapi.Verdict{}, err
	}
	if err := checkMethod(ctx, q, d, in.OrderID, pay, &flags); err != nil {
		return syncapi.Verdict{}, err
	}
	if pay.MethodCode == methodCash && *pay.Tendered-*pay.ChangeDue != pay.Amount {
		flags.add(api.ReviewCashInconsistent)
	}

	o, err := lockOpen(ctx, q, d, in.OrderID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if o == nil {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Tagihan tidak dikenal", "Tagihan %s tidak ada di usaha ini (belum tersinkron?).", in.OrderID)
	}
	if owner, err := q.GetPaymentOwner(ctx, store.GetPaymentOwnerParams{BusinessID: d.BusinessID, ID: pay.ID}); err == nil {
		if owner.Valid && owner.UUID == o.ID {
			return flags.verdict(nil), nil // already taken: the same payment again
		}
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectPaymentIDTaken, "ID pembayaran sudah dipakai").
			WithDetail("Pembayaran %s sudah ada.", pay.ID)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	shift := uuid.NullUUID{}
	if in.ShiftID != nil {
		if _, err := q.GetOpenShiftOfDevice(ctx, store.GetOpenShiftOfDeviceParams{BusinessID: d.BusinessID, ID: *in.ShiftID, DeviceID: d.ID}); err == nil {
			shift = nullUUID(*in.ShiftID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
	}
	var review openFlags
	if o.Status != "open" {
		if isPaid(o.Status) {
			flags.add(api.ReviewDoublePayment)
		} else {
			flags.add(api.ReviewPaidAfterClose)
		}
		review = flags
	}
	if o.Status == "open" && o.PaidTotal+pay.Amount > o.Total {
		// More than the bill: the money was taken (offline, or another tablet paid a share at the
		// same time), so it is recorded, and the owner sees it (docs/specs/sales.md, open bills
		// rule 6). Same code as a sale paid over its total.
		flags.add(api.ReviewPaymentOver)
		review = openFlags{api.ReviewPaymentOver}
	}
	e := &existingSale{order: o, recorded: map[uuid.UUID]bool{}}
	if review == nil {
		review = openFlags{} // still add the amount to paid_total
	}
	if err := takePayments(ctx, tx, q, d, m, e, []paymentIn{*pay}, shift, m.CreatedAt, review); err != nil {
		return syncapi.Verdict{}, err
	}
	answer := map[string]any{}
	if in.ShiftID != nil && !shift.Valid {
		answer["shift_linked"] = false // shift.open of that shift is not applied yet
	}
	return flags.verdict(answer), nil
}

// checkMethod checks a payment's method as order.complete does (CORE-18): a method of the business,
// cash or manual from a push (QRIS and receivables have their own flows), no change except cash.
func checkMethod(ctx context.Context, q *store.Queries, d syncapi.Device, orderID uuid.UUID, pay *paymentIn, flags *openFlags) error {
	rows, err := q.ListPaymentMethodsByCode(ctx, store.ListPaymentMethodsByCodeParams{BusinessID: d.BusinessID, Codes: []string{pay.MethodCode}})
	if err != nil {
		return err
	}
	if len(rows) == 0 || (rows[0].Kind != "cash" && rows[0].Kind != "manual" && rows[0].Kind != kindQRIS) || (rows[0].Kind == "cash") != (pay.MethodCode == methodCash) {
		return apperr.New(apperr.KindUnprocessable, api.RejectUnsupportedPay, "Metode bayar tidak didukung").
			WithDetail("Metode %q tidak ada di usaha ini atau belum bisa diterapkan dari push.", pay.MethodCode)
	}
	if !rows[0].Enabled {
		flags.add(api.ReviewMethodDisabled)
	}
	if pay.MethodCode != methodCash {
		if pay.ChangeDue != nil && *pay.ChangeDue != 0 {
			return invalid("Kembalian hanya untuk tunai; pembayaran %s punya change_due.", pay.MethodCode)
		}
		pay.Tendered, pay.ChangeDue = nil, nil
	}
	if rows[0].Kind == kindQRIS {
		return claimQRIS(ctx, q, d, orderID, pay)
	}
	return nil
}
