package sales

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// kindQRIS is payment_methods.kind of QRIS (CORE-17).
const kindQRIS = "qris"

// claimQRISPayments checks every QRIS payment of a sale against its payment intent (claimQRIS).
func claimQRISPayments(ctx context.Context, q *store.Queries, d syncapi.Device, orderID uuid.UUID, pays []paymentIn, methods map[string]store.ListPaymentMethodsByCodeRow) error {
	for i := range pays {
		if methods[pays[i].MethodCode].Kind != kindQRIS {
			continue
		}
		if err := claimQRIS(ctx, q, d, orderID, &pays[i]); err != nil {
			return err
		}
	}
	return nil
}

// claimQRIS accepts a QRIS payment only for money the server saw arrive: intent_id names an
// intent of this business, made for this order and outlet, that the provider captured, for exactly this amount, not used by another
// payment and not settled by the owner as an orphan. The intent is marked used by this payment in
// the same transaction (a resend of the same payment passes). Unlike cash, a QRIS claim the server
// cannot verify is refused: accepting it would count money that may never have arrived.
func claimQRIS(ctx context.Context, q *store.Queries, d syncapi.Device, orderID uuid.UUID, pay *paymentIn) error {
	if pay.IntentID == nil || *pay.IntentID == uuid.Nil {
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntent, "Pembayaran QRIS tanpa tagihan").
			WithDetail("Pembayaran QRIS %s wajib menyebut intent_id.", pay.ID)
	}
	row, err := q.ClaimQRISIntent(ctx, store.ClaimQRISIntentParams{
		PaymentID: uuid.NullUUID{UUID: pay.ID, Valid: true}, BusinessID: d.BusinessID, ID: *pay.IntentID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}, OutletID: d.OutletID,
		Amount: pgtype.Int8{Int64: pay.Amount, Valid: true},
	})
	if err == nil {
		pay.providerCode = row.ProviderCode
		if pay.Reference == nil && row.ProviderRef.Valid && len(row.ProviderRef.String) <= maxReferenceLen {
			ref := row.ProviderRef.String
			pay.Reference = &ref
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	cur, err := q.GetQRISIntent(ctx, store.GetQRISIntentParams{BusinessID: d.BusinessID, ID: *pay.IntentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntent, "Tagihan QRIS tidak dikenal").
			WithDetail("Tagihan %s tidak ada di usaha ini.", *pay.IntentID)
	}
	if err != nil {
		return err
	}
	switch {
	case cur.Status != "captured":
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntent, "Tagihan QRIS belum dibayar").
			WithDetail("Tagihan %s berstatus %s.", *pay.IntentID, cur.Status)
	case cur.CapturedAmount.Int64 != pay.Amount:
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntent, "Nominal QRIS berbeda").
			WithDetail("Penyedia menerima Rp%d, pembayaran menyebut Rp%d.", cur.CapturedAmount.Int64, pay.Amount)
	case !cur.Resolved && !cur.PaymentID.Valid && (cur.OrderID.UUID != orderID || cur.OutletID != d.OutletID):
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntent, "Tagihan QRIS untuk pesanan lain").
			WithDetail("Tagihan %s dibuat untuk pesanan atau outlet lain.", *pay.IntentID)
	default:
		return apperr.New(apperr.KindUnprocessable, api.RejectQRISIntentUsed, "Tagihan QRIS sudah dipakai").
			WithDetail("Tagihan %s sudah dipakai pembayaran lain atau diselesaikan pemilik.", *pay.IntentID)
	}
}

func providerText(code string) pgtype.Text { return pgtype.Text{String: code, Valid: code != ""} }
