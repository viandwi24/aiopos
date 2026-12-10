package fnbqrorder

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// kioskIn is the payload of kiosk.order.submit (openapi KioskOrderSubmitPayload).
type kioskIn struct {
	ID           uuid.UUID `json:"id"`
	Label        string    `json:"label"`
	CustomerName string    `json:"customer_name"`
	Note         string    `json:"note"`
	Lines        []struct {
		VariantID   uuid.UUID   `json:"variant_id"`
		Qty         int         `json:"qty"`
		ModifierIDs []uuid.UUID `json:"modifier_ids"`
		Note        string      `json:"note"`
	} `json:"lines"`
}

// KioskSubmitHandler is the handler to register for syncapi.MutationKioskOrderSubmit. Sync lets only a kiosk device
// push it (core/sync/api roles.go). The order is priced from the catalog by the server exactly like a QR order
// (priceLines) and waits as a pending request with no table; the cashier accepts it with order.save_open and
// fnb.qr_order.resolve. There is no payment on the kiosk in this version.
func KioskSubmitHandler(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return submitKiosk(ctx, tx, modules, d, m)
	})
}

func kioskReject(err error) error {
	// A conflict is "try later" to sync (the device would retry for ever); here every refusal is final.
	if ae, ok := err.(*apperr.Error); ok && ae.Kind() == apperr.KindConflict {
		return apperr.New(apperr.KindUnprocessable, ae.Code(), ae.Title()).WithDetail("%s", ae.Detail())
	}
	return err
}

func submitKiosk(ctx context.Context, tx pgx.Tx, modules platform.Modules, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var raw kioskIn
	if err := json.Unmarshal(m.Payload, &raw); err != nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON kiosk.order.submit yang benar.")
	}
	in := api.NewOrder{ID: raw.ID, CustomerName: raw.CustomerName, Note: raw.Note}
	for _, l := range raw.Lines {
		in.Lines = append(in.Lines, api.NewLine{VariantID: l.VariantID, Qty: l.Qty, ModifierIDs: l.ModifierIDs, Note: l.Note})
	}
	if err := validate(&in); err != nil {
		return syncapi.Verdict{}, kioskReject(err)
	}
	label := clean(raw.Label)
	if label != "" && !kioskLabelShape.MatchString(label) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "label kios berbentuk K3-005 (huruf besar atau angka, tanda hubung, angka).")
	}
	keys, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !keys[api.Key] {
		return syncapi.Verdict{}, reject(api.RejectModuleOff, "Modul belum aktif", "Kios memakai kotak masuk modul Pesan lewat QR, yang belum menyala di usaha ini.")
	}
	q := store.New(tx)
	accepting, err := q.GetAccepting(ctx, d.BusinessID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !accepting {
		return syncapi.Verdict{}, kioskReject(api.ErrClosed)
	}
	lines, subtotal, err := priceLines(ctx, q, d.BusinessID, d.OutletID, in.Lines, false)
	if err != nil {
		return syncapi.Verdict{}, kioskReject(err)
	}
	// Same id again (a resend): one order, and it never meets the limits below. An id that another kiosk (or a QR
	// order) already holds is a clash, never a success.
	if done, err := kioskResend(ctx, q, d, in.ID); done || err != nil {
		return syncapi.Verdict{}, err
	}
	recent, err := q.CountRecentOfKiosk(ctx, store.CountRecentOfKioskParams{
		BusinessID: d.BusinessID, KioskDeviceID: uuid.NullUUID{UUID: d.ID, Valid: true}, Since: time.Now().UTC().Add(-time.Minute)})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if recent >= api.MaxKioskPerMinute {
		return syncapi.Verdict{}, reject(api.RejectKioskRateLimited, "Terlalu banyak pesanan", "Kios ini mengirim lebih dari %d pesanan dalam semenit.", api.MaxKioskPerMinute)
	}
	waiting, err := q.CountPendingOfKiosk(ctx, store.CountPendingOfKioskParams{
		BusinessID: d.BusinessID, KioskDeviceID: uuid.NullUUID{UUID: d.ID, Valid: true}, Since: time.Now().UTC().Add(-api.PendingWindow)})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if waiting >= api.MaxPendingPerKiosk {
		return syncapi.Verdict{}, reject(api.RejectKioskPendingLimit, "Pesanan sebelumnya belum dikonfirmasi", "Kios ini masih punya %d pesanan yang menunggu kasir.", waiting)
	}
	n, err := q.InsertKioskOrder(ctx, store.InsertKioskOrderParams{
		ID: in.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, KioskDeviceID: uuid.NullUUID{UUID: d.ID, Valid: true},
		KioskLabel: text(label), CustomerName: text(in.CustomerName), Note: text(in.Note), Subtotal: subtotal})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		// Lost a race with the same id: a success only when that order is this kiosk's own.
		if done, err := kioskResend(ctx, q, d, in.ID); err != nil || !done {
			return syncapi.Verdict{}, err
		}
		return syncapi.Verdict{}, nil
	}
	for i, l := range lines {
		lineID, err := uuid.NewV7()
		if err != nil {
			return syncapi.Verdict{}, err
		}
		mods, err := marshalMods(l.modifiers)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if err := q.InsertQrLine(ctx, store.InsertQrLineParams{
			ID: lineID, BusinessID: d.BusinessID, QrOrderID: in.ID, LineNo: int32(i),
			VariantID: l.variant.ID, ProductID: l.variant.ProductID, ProductName: l.variant.ProductName,
			VariantName: l.variant.VariantName, CategoryID: l.variant.CategoryID, Qty: int32(l.in.Qty),
			UnitPrice: l.variant.Price, Modifiers: mods, ModifiersTotal: l.modTotal, Gross: l.gross,
			TaxExempt: l.variant.TaxExempt, Note: text(l.in.Note)}); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	// Last in the transaction: the change_log lock is held until commit (db/AGENTS.md).
	return syncapi.Verdict{}, q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: d.BusinessID, OutletID: nullUUID(d.OutletID), Entity: api.EntityOrder, EntityID: in.ID, Op: "upsert"})
}

// kioskLabelShape is what a kiosk's own order number looks like (K3-005): a device code, a hyphen, a counter.
var kioskLabelShape = regexp.MustCompile(`^[A-Z0-9]{1,8}-[0-9]{1,6}$`)

// kioskResend: done is true when this kiosk already sent the order id (the resend is a success and changes nothing).
// An id held by anything else is a final refusal.
func kioskResend(ctx context.Context, q *store.Queries, d syncapi.Device, id uuid.UUID) (done bool, err error) {
	owner, err := q.KioskOrderOwner(ctx, store.KioskOrderOwnerParams{BusinessID: d.BusinessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if owner.Valid && owner.UUID == d.ID {
		return true, nil
	}
	return false, reject(api.RejectInvalidPayload, "Isi tidak valid", "id pesanan sudah dipakai.")
}
