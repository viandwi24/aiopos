package sales

// order.void (CORE-23, US-100): void an unpaid order, or some lines of it, with a reason. Nothing is
// deleted: the order or the lines change status to voided and keep who voided, who approved, why
// and when (ADR-0007). A paid order is never voided; it is refunded (refund.go).

import (
	"context"
	"encoding/json"
	"errors"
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
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// OrderVoid is the handler to register for api.MutationOrderVoid.
func OrderVoid() syncapi.Handler { return syncapi.HandlerFunc(voidOrder) }

// voidIn is the order.void payload. Without line_ids the whole order is voided (permission
// order.void); with them only those lines (order.line.void).
type voidIn struct {
	OrderID    uuid.UUID    `json:"order_id"`
	LineIDs    *[]uuid.UUID `json:"line_ids"`
	ReasonCode string       `json:"reason_code"`
	ReasonNote *string      `json:"reason_note"`
	VoidedAt   *time.Time   `json:"voided_at"`
}

// reasonNote checks a reason against its list: "other" needs a note, every note is short.
func reasonNote(code string, list []string, note *string) (pgtype.Text, error) {
	if !slices.Contains(list, code) {
		return pgtype.Text{}, invalid("reason_code harus salah satu dari %v.", list)
	}
	n := ""
	if note != nil {
		n = strings.TrimSpace(*note)
	}
	if utf8.RuneCountInString(n) > maxReasonLen {
		return pgtype.Text{}, invalid("reason_note paling panjang %d karakter.", maxReasonLen)
	}
	if code == "other" && n == "" {
		return pgtype.Text{}, invalid("Alasan lainnya wajib punya keterangan (reason_note).")
	}
	return pgtype.Text{String: n, Valid: n != ""}, nil
}

// changeReview collects needs_review codes in the order they are found, once each.
type changeReview []string

func (r *changeReview) add(code string) {
	if code != "" && !slices.Contains(*r, code) {
		*r = append(*r, code)
	}
}

func (r changeReview) verdict(answer map[string]any) syncapi.Verdict {
	if len(r) == 0 {
		return syncapi.Verdict{Answer: answer}
	}
	return syncapi.Verdict{NeedsReview: true, Code: r[0], Answer: answer}
}

// changeActor checks who acted: a member of the business (else rejected), flagged when disabled or
// not allowed at the outlet of the device. It returns their effective rights.
func changeActor(ctx context.Context, q *store.Queries, d syncapi.Device, actorID uuid.UUID, review *changeReview) (auth.PermissionSet, error) {
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: actorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PermissionSet{}, apperr.New(apperr.KindUnprocessable, api.RejectUnknownActor, "Kasir bukan anggota usaha ini").
			WithDetail("actor_id %s tidak dikenal di usaha ini.", actorID)
	}
	if err != nil {
		return auth.PermissionSet{}, err
	}
	if actor.Status != "active" {
		review.add(api.ReviewActorDisabled)
	}
	if !actor.OutletOk.Valid || !actor.OutletOk.Bool {
		review.add(api.ReviewActorOutlet)
	}
	return auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove), nil
}

// lockOrderForChange finds the order of a void or refund and locks it. An order of another outlet is
// refused: a device acts on the orders of its own outlet only.
func lockOrderForChange(ctx context.Context, q *store.Queries, d syncapi.Device, id uuid.UUID) (store.LockOrderForChangeRow, error) {
	o, err := q.LockOrderForChange(ctx, store.LockOrderForChangeParams{BusinessID: d.BusinessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return o, reject(api.RejectUnknownOrder, "Pesanan tidak dikenal", "Pesanan %s tidak ada di usaha ini (belum tersinkron?).", id)
	}
	if err != nil {
		return o, err
	}
	if o.OutletID != d.OutletID {
		return o, reject(api.RejectWrongBusiness, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", id)
	}
	return o, nil
}

// happenedAt is the moment a device says something happened: the payload's time if any (never in the
// future of the mutation), else the mutation's.
func happenedAt(at *time.Time, m syncapi.Mutation) time.Time {
	if at == nil || at.IsZero() || (!m.CreatedAt.IsZero() && at.After(m.CreatedAt)) {
		return m.CreatedAt
	}
	return *at
}

func voidOrder(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in voidIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON order.void yang benar.")
	}
	if in.OrderID == uuid.Nil {
		return syncapi.Verdict{}, invalid("order_id wajib.")
	}
	note, err := reasonNote(in.ReasonCode, api.VoidReasons, in.ReasonNote)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	whole := in.LineIDs == nil
	var lineIDs []uuid.UUID
	if !whole {
		if len(*in.LineIDs) == 0 || len(*in.LineIDs) > maxLines {
			return syncapi.Verdict{}, invalid("line_ids berisi 1 sampai %d baris, atau tidak dikirim untuk membatalkan seluruh pesanan.", maxLines)
		}
		for _, id := range *in.LineIDs {
			if id == uuid.Nil {
				return syncapi.Verdict{}, invalid("line_ids berisi id kosong.")
			}
			if !slices.Contains(lineIDs, id) {
				lineIDs = append(lineIDs, id)
			}
		}
	}

	q := store.New(tx)
	var review changeReview
	perms, err := changeActor(ctx, q, d, m.ActorID, &review)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	o, err := lockOrderForChange(ctx, q, d, in.OrderID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	lines, err := q.ListOrderLinesForChange(ctx, store.ListOrderLinesForChangeParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// State. Voiding what is already voided is done (a resend, or a second tablet that did the same).
	switch o.Status {
	case "paid", "partially_refunded", "refunded":
		return syncapi.Verdict{}, reject(api.RejectOrderPaid, "Pesanan sudah dibayar", "Pesanan %s sudah dibayar; gunakan refund.", o.ID)
	case "voided":
		if whole {
			return syncapi.Verdict{}, nil
		}
	}
	pending := 0
	if !whole {
		for _, id := range lineIDs {
			i := slices.IndexFunc(lines, func(l store.ListOrderLinesForChangeRow) bool { return l.ID == id })
			if i < 0 {
				return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris tidak dikenal", "Baris %s bukan baris pesanan %s.", id, o.ID)
			}
			if lines[i].Status == "active" {
				pending++
			}
		}
		if pending == 0 {
			return syncapi.Verdict{}, nil
		}
		if o.Status != "open" {
			return syncapi.Verdict{}, reject(api.RejectOrderNotOpen, "Pesanan tidak terbuka", "Pesanan %s berstatus %s.", o.ID, o.Status)
		}
	}
	// Only an open order is voided whole; any other status (a split parent) would get its lines
	// voided while the order itself stays as it was.
	if whole && o.Status != "open" {
		return syncapi.Verdict{}, reject(api.RejectOrderNotOpen, "Pesanan tidak terbuka", "Pesanan %s berstatus %s.", o.ID, o.Status)
	}
	if whole && o.PaidTotal > 0 {
		return syncapi.Verdict{}, reject(api.RejectOrderHasPayments, "Pesanan sudah menerima pembayaran",
			"Pesanan %s sudah menerima Rp%d; batalkan atau kembalikan pembayarannya dulu.", o.ID, o.PaidTotal)
	}

	// Who may (CORE-23 rules 2 and 3): the actor's own right, or a supervisor's approval whose
	// target is the order. Without either the void is refused: nothing happened to money or goods.
	need, event := auth.OrderVoid, "order.voided"
	if !whole {
		need, event = auth.OrderLineVoid, "order.line_voided"
	}
	dec, err := staffapi.Authorize(ctx, tx, d, m, perms, staffapi.Action{Permission: need, TargetType: "order", TargetID: o.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	review.add(dec.Review)

	at := happenedAt(in.VoidedAt, m)
	reason := pgtype.Text{String: in.ReasonCode, Valid: true}
	var ids []uuid.UUID
	if !whole {
		ids = lineIDs
	}
	n, err := q.VoidOrderLines(ctx, store.VoidOrderLinesParams{
		VoidedBy: nullUUID(m.ActorID), VoidApprovedBy: dec.ApprovedBy, VoidReason: reason, VoidReasonNote: note,
		VoidedAt: &at, BusinessID: d.BusinessID, OrderID: o.ID, Ids: ids,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if whole {
		if _, err := q.VoidOrder(ctx, store.VoidOrderParams{
			VoidedBy: nullUUID(m.ActorID), VoidApprovedBy: dec.ApprovedBy, VoidReason: reason, VoidReasonNote: note,
			VoidedAt: &at, BusinessID: d.BusinessID, ID: o.ID,
		}); err != nil {
			return syncapi.Verdict{}, err
		}
	} else {
		total, err := recomputeAfterVoid(ctx, q, d, o)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		// A bill that took part payments (order.add_payment) may not drop below what was paid: the
		// money already in a drawer is given back by a refund of the paid bill, not by a void
		// (docs/specs/sales.md CORE-15). The rejection rolls the void back.
		if total < o.PaidTotal {
			return syncapi.Verdict{}, reject(api.RejectVoidBelowPaid, "Total di bawah yang sudah dibayar",
				"Setelah batal baris, total pesanan %s menjadi Rp%d, di bawah yang sudah dibayar Rp%d.", o.ID, total, o.PaidTotal)
		}
	}

	data, _ := json.Marshal(map[string]any{
		"order_id": o.ID, "line_ids": ids, "lines_voided": n, "reason_code": in.ReasonCode, "reason_note": note.String,
		"occurred_at": at.UTC(), "mutation_id": m.ID,
	})
	if err := q.InsertSalesAudit(ctx, store.InsertSalesAuditParams{
		BusinessID: d.BusinessID, ActorMembershipID: nullUUID(m.ActorID), ApprovedBy: dec.ApprovedBy, DeviceID: nullUUID(d.ID),
		Action: event, TargetType: pgtype.Text{String: "order", Valid: true}, TargetID: nullUUID(o.ID), Data: data,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	payload := map[string]any{"order_id": o.ID, "reason_code": in.ReasonCode, "approved_by": nullIfZero(dec.ApprovedBy)}
	if !whole {
		payload["line_ids"] = ids
	}
	// Stock is not taken by a sale yet (docs/specs/stock.md), so a void has none to give back.
	if err := publish(ctx, tx, d, m, event, payload, at); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(nil), nil
}

// recomputeAfterVoid computes an open bill again from its active lines after some were voided: the
// order discount is shared over what is left, and the totals follow (core/sales/money, the order's
// copied rates).
func recomputeAfterVoid(ctx context.Context, q *store.Queries, d syncapi.Device, o store.LockOrderForChangeRow) (int64, error) {
	lines, err := q.ListOrderLinesForChange(ctx, store.ListOrderLinesForChangeParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return 0, err
	}
	discounts, err := q.ListOrderDiscountsForChange(ctx, store.ListOrderDiscountsForChangeParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return 0, err
	}
	// The bill's own copy of the service order types and its split rounding share (CORE-14, CORE-15).
	open, err := lockOpen(ctx, q, d, o.ID)
	if err != nil || open == nil {
		return 0, err
	}
	serviceTypes, err := serviceTypesOf(ctx, q, d, open.Ext)
	if err != nil {
		return 0, err
	}
	in := money.OrderInput{
		ServiceChargeBP: int64(o.ServiceChargeBp), TaxIncludesService: o.TaxIncludesService, TaxRateBP: int64(o.TaxRateBp),
		TaxInclusive: o.TaxInclusive, RoundingMode: o.RoundingMode, RoundingUnit: int64(o.RoundingUnit),
		RoundingAdjust: open.RoundingAdjust,
		ServiceApplies: o.OrderType.Valid && money.ServiceApplies(o.OrderType.String, serviceTypes),
	}
	var ot *string
	if o.OrderType.Valid {
		ot = &o.OrderType.String
	}
	cs := chargesOfExt(open.Ext)
	cs.apply(&in, ot)
	var active []uuid.UUID
	for _, l := range lines {
		if l.Status != "active" {
			continue
		}
		li := money.LineInput{UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, QtyMilli: l.QtyMilli, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag}
		for _, dr := range discounts {
			if dr.OrderLineID.Valid && dr.OrderLineID.UUID == l.ID {
				li.Discount = &money.Discount{Kind: dr.Kind, Value: dr.Value}
			}
		}
		in.Lines = append(in.Lines, li)
		active = append(active, l.ID)
	}
	for _, dr := range discounts {
		if !dr.OrderLineID.Valid {
			in.OrderDiscount = &money.Discount{Kind: dr.Kind, Value: dr.Value}
		}
	}
	res := money.Compute(in)
	for i, id := range active {
		r := res.Lines[i]
		if err := q.SetOpenLineAmounts(ctx, store.SetOpenLineAmountsParams{
			Gross: r.Gross, LineDiscount: r.LineDiscount, OrderDiscountAlloc: r.OrderDiscountAlloc, Net: r.Net,
			BusinessID: d.BusinessID, ID: id,
		}); err != nil {
			return 0, err
		}
	}
	return res.Total, q.SetOpenOrderTotals(ctx, store.SetOpenOrderTotalsParams{
		Subtotal: res.Subtotal, DiscountTotal: res.DiscountTotal, ServiceChargeTotal: res.ServiceChargeTotal,
		TaxTotal: res.TaxTotal, FeeTotal: res.FeeTotal, Charges: cs.detail(res, ot),
		Rounding: res.Rounding, Total: res.Total, BusinessID: d.BusinessID, ID: o.ID,
	})
}
