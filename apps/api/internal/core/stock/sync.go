package stock

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	staffapi "pos/api/internal/core/staff/api"
	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Adjust is the handler to register for api.MutationStockAdjust: a manual adjustment made on a
// device, in the device's outlet (CORE-29 rule 1, offline-sync.md). It needs stock.adjust from the
// actor or a supervisor's approval in the envelope; without either it is refused, since nothing
// has left the shelf because of the tablet.
func Adjust() syncapi.Handler { return syncapi.HandlerFunc(adjustFromDevice) }

type adjustIn struct {
	ID        uuid.UUID `json:"id"`
	VariantID uuid.UUID `json:"variant_id"`
	QtyDelta  string    `json:"qty_delta"`
	Reason    string    `json:"reason"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func adjustFromDevice(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in adjustIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi stok tidak valid", "Payload bukan JSON stock.adjust yang benar.")
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.ID == uuid.Nil || in.VariantID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi stok tidak valid", "id dan variant_id wajib.")
	}
	qty, err := checkAdjust(in.QtyDelta, in.Reason, in.Note)
	if err != nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi stok tidak valid", "%s.", err.Error())
	}
	q := store.New(tx)

	// Exactly once: a movement already stored is done, whatever mutation brought it.
	if prev, err := q.GetMovement(ctx, store.GetMovementParams{BusinessID: d.BusinessID, ID: in.ID}); err == nil {
		if prev.VariantID != in.VariantID || prev.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(api.RejectMovementIDTaken, "ID gerakan stok sudah dipakai", "Gerakan %s sudah ada untuk barang lain.", in.ID)
		}
		return syncapi.Verdict{}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	var review []string
	mem, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Pelaku bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if mem.Status != "active" {
		review = append(review, api.ReviewActorDisabled)
	}
	if !mem.OutletOk.Valid || !mem.OutletOk.Bool {
		review = append(review, api.ReviewActorOutlet)
	}
	perms := auth.Effective(auth.Role(mem.Role), mem.PermissionsAdd, mem.PermissionsRemove)
	dec, err := staffapi.Authorize(ctx, tx, d, m, perms, staffapi.Action{Permission: auth.StockAdjust, TargetType: "stock_movement", TargetID: in.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if dec.Review != "" {
		review = append(review, dec.Review)
	}

	v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: d.BusinessID, ID: in.VariantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownVariant, "Barang tidak dikenal", "Varian %s tidak ada di usaha ini.", in.VariantID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !v.TrackStock {
		return syncapi.Verdict{}, reject(api.RejectNotTracked, "Stok barang ini tidak dilacak", "Produk %s tidak melacak stok.", v.ProductName)
	}

	at := in.CreatedAt
	if at.IsZero() {
		at = m.CreatedAt
	}
	wrote, err := record(ctx, tx, movement{
		ID: in.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, VariantID: in.VariantID, Qty: qty,
		Reason: ledgerReasonOf(qty), AdjustReason: in.Reason, RefType: refTypeAdjust, Note: in.Note,
		CreatedBy: nullID(m.ActorID), DeviceID: nullID(d.ID), CreatedAt: at,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !wrote {
		return syncapi.Verdict{}, reject(api.RejectMovementIDTaken, "ID gerakan stok sudah dipakai", "Gerakan %s sudah ada.", in.ID)
	}
	raw, _ := json.Marshal(map[string]any{
		"variant_id": in.VariantID, "qty_delta": formatQty(qty), "reason": in.Reason, "note": in.Note,
		"occurred_at": at.UTC(), "mutation_id": m.ID,
	})
	if err := q.InsertStockAudit(ctx, store.InsertStockAuditParams{
		BusinessID: d.BusinessID, ActorMembershipID: nullID(m.ActorID), ApprovedBy: dec.ApprovedBy, DeviceID: nullID(d.ID),
		Action: AuditAdjusted, TargetType: text("stock_movement"), TargetID: nullID(in.ID), Data: raw,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	if len(review) > 0 {
		return syncapi.Verdict{NeedsReview: true, Code: review[0]}, nil
	}
	return syncapi.Verdict{}, nil
}
