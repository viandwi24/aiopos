package sales

// refund.create (CORE-24, US-101): money back for a paid order, part of it or all, including an
// order paid with several methods. A refund is new rows (refunds, refund_lines, refund_payments),
// never a change to the sale (ADR-0007); the order keeps only its running refunded_total and status.
// Amounts are the server's own (money.Refund, data-model.md section 4.3); where the money went is
// the device's fact (refund_payments), checked against them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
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
	"pos/api/internal/platform/auth"
)

// RefundCreate is the handler to register for api.MutationRefundCreate.
func RefundCreate() syncapi.Handler { return syncapi.HandlerFunc(createRefund) }

// refundPayload is the refund.create payload of docs/specs/sales.md.
type refundPayload struct {
	Refund   refundIn          `json:"refund"`
	Lines    []refundLineIn    `json:"lines"`
	Payments []refundPaymentIn `json:"payments"`
}

type refundIn struct {
	ID         uuid.UUID  `json:"id"`
	OrderID    uuid.UUID  `json:"order_id"`
	ShiftID    *uuid.UUID `json:"shift_id"` // the device's open shift; required when cash goes back
	ReasonCode string     `json:"reason_code"`
	ReasonNote *string    `json:"reason_note"`
	Restock    *bool      `json:"restock"` // default true; off for damaged goods (rule 5)
	Total      *int64     `json:"total"`   // the device's claim
	CreatedAt  *time.Time `json:"created_at"`
}

type refundLineIn struct {
	ID          uuid.UUID   `json:"id"`
	OrderLineID uuid.UUID   `json:"order_line_id"`
	Qty         json.Number `json:"qty"`
	Amount      *int64      `json:"amount"` // claim, not used

	qtyMilli int64
}

type refundPaymentIn struct {
	ID         uuid.UUID `json:"id"`
	MethodCode string    `json:"method_code"`
	Amount     int64     `json:"amount"`
	Reference  *string   `json:"reference"`
}

func parseRefund(raw json.RawMessage) (*refundPayload, error) {
	var p refundPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, invalid("Payload bukan JSON refund.create yang benar.")
	}
	r := &p.Refund
	if r.ID == uuid.Nil || r.OrderID == uuid.Nil {
		return nil, invalid("refund.id dan refund.order_id wajib.")
	}
	if len(p.Lines) == 0 || len(p.Lines) > maxLines {
		return nil, invalid("Refund berisi 1 sampai %d baris.", maxLines)
	}
	if len(p.Payments) == 0 || len(p.Payments) > maxPayments {
		return nil, invalid("Refund berisi 1 sampai %d pembayaran keluar.", maxPayments)
	}
	ids := map[uuid.UUID]bool{r.ID: true}
	seen := map[uuid.UUID]bool{}
	for i := range p.Lines {
		l := &p.Lines[i]
		if l.ID == uuid.Nil || l.OrderLineID == uuid.Nil || ids[l.ID] {
			return nil, invalid("Setiap baris refund wajib punya id sendiri dan order_line_id.")
		}
		if seen[l.OrderLineID] {
			return nil, invalid("Baris pesanan %s muncul dua kali di refund ini.", l.OrderLineID)
		}
		ids[l.ID], seen[l.OrderLineID] = true, true
		milli, ok := parseMilli(l.Qty.String())
		if !ok || milli <= 0 || milli > maxQtyMilli {
			return nil, reject(api.RejectQuantityInvalid, "Jumlah tidak valid", "Jumlah refund harus lebih dari 0 dengan paling banyak tiga angka desimal.")
		}
		l.qtyMilli = milli
	}
	for i := range p.Payments {
		pay := &p.Payments[i]
		if pay.ID == uuid.Nil || ids[pay.ID] {
			return nil, invalid("Setiap pembayaran keluar wajib punya id sendiri.")
		}
		ids[pay.ID] = true
		if pay.MethodCode == "" || len(pay.MethodCode) > 32 {
			return nil, invalid("method_code wajib.")
		}
		if pay.Amount <= 0 || pay.Amount > maxMoney {
			return nil, invalid("Nominal pembayaran keluar di luar batas.")
		}
		if pay.Reference != nil {
			ref := strings.TrimSpace(*pay.Reference)
			if utf8.RuneCountInString(ref) > maxReferenceLen {
				return nil, invalid("Nomor referensi paling panjang %d karakter.", maxReferenceLen)
			}
			pay.Reference = &ref
		}
	}
	if r.Total != nil && (*r.Total < 0 || *r.Total > maxMoney) {
		return nil, invalid("refund.total di luar batas.")
	}
	return &p, nil
}

func createRefund(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	p, err := parseRefund(m.Payload)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	r := &p.Refund
	note, err := reasonNote(r.ReasonCode, api.RefundReasons, r.ReasonNote)
	if err != nil {
		return syncapi.Verdict{}, err
	}

	q := store.New(tx)
	var review changeReview
	perms, err := changeActor(ctx, q, d, m.ActorID, &review)
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// Exactly once: a refund that is stored is done, whatever mutation brought it.
	if prev, err := q.GetRefund(ctx, store.GetRefundParams{BusinessID: d.BusinessID, ID: r.ID}); err == nil {
		if prev.OrderID != r.OrderID {
			return syncapi.Verdict{}, reject(api.RejectRefundIDTaken, "ID refund sudah dipakai", "Refund %s milik pesanan lain.", r.ID)
		}
		return syncapi.Verdict{}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	o, err := lockOrderForChange(ctx, q, d, r.OrderID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	switch o.Status {
	case "paid", "partially_refunded":
	case "refunded":
		return syncapi.Verdict{}, reject(api.RejectOrderRefunded, "Pesanan sudah direfund penuh", "Pesanan %s sudah direfund penuh.", o.ID)
	default:
		return syncapi.Verdict{}, reject(api.RejectOrderNotPaid, "Pesanan belum dibayar", "Pesanan %s berstatus %s; hanya pesanan lunas yang bisa direfund.", o.ID, o.Status)
	}

	// Who may (rule 2): order.refund of the actor, or a supervisor's approval whose target is the
	// refund id. The approver (or the actor who holds the right) is stored as refunds.approved_by.
	dec, err := staffapi.Authorize(ctx, tx, d, m, perms, staffapi.Action{Permission: auth.OrderRefund, TargetType: "refund", TargetID: r.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	review.add(dec.Review)
	approvedBy := m.ActorID
	if dec.ApprovedBy.Valid {
		approvedBy = dec.ApprovedBy.UUID
	}

	// How much (data-model.md section 4.3), from the lines as paid and what earlier refunds took.
	rows, err := q.ListOrderLinesForChange(ctx, store.ListOrderLinesForChangeParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	before, err := q.RefundTotalsOfOrder(ctx, store.RefundTotalsOfOrderParams{BusinessID: d.BusinessID, OrderID: o.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	in := money.RefundInput{ServiceCharge: o.ServiceChargeTotal, Tax: o.TaxTotal, Rounding: o.Rounding,
		TaxInclusive: o.TaxInclusive, RefundedService: before.ServiceCharge, RefundedTax: before.Tax}
	// Per tax and per fee (PAR-16): the order's amounts and what earlier refunds gave back of each.
	orderDetail := readDetail(o.Charges)
	in.TaxAmounts, in.FeeAmounts = amountsOf(orderDetail.Taxes), amountsOf(orderDetail.Fees)
	in.RefundedTaxAmounts = make([]int64, len(in.TaxAmounts))
	in.RefundedFeeAmounts = make([]int64, len(in.FeeAmounts))
	for _, f := range orderDetail.Fees {
		in.FeeFlagOnly = append(in.FeeFlagOnly, f.AppliesTo == appliesProductFlag)
	}
	if len(in.TaxAmounts) > 0 || len(in.FeeAmounts) > 0 {
		prior, err := q.RefundChargesOfOrder(ctx, store.RefundChargesOfOrderParams{BusinessID: d.BusinessID, OrderID: o.ID})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		for _, raw := range prior {
			pd := readDetail(raw)
			for i, t := range pd.Taxes {
				if i < len(in.RefundedTaxAmounts) {
					in.RefundedTaxAmounts[i] += t.Amount
				}
			}
			for i, f := range pd.Fees {
				if i < len(in.RefundedFeeAmounts) {
					in.RefundedFeeAmounts[i] += f.Amount
				}
			}
		}
	}
	index := map[uuid.UUID]int{}
	for _, l := range rows {
		if l.Status != "active" {
			continue
		}
		index[l.ID] = len(in.Lines)
		in.Lines = append(in.Lines, money.RefundLine{Net: l.Net, QtyMilli: l.QtyMilli, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag,
			RefundedQtyMilli: l.RefundedQtyMilli, RefundedAmount: l.RefundedAmount})
	}
	for _, l := range p.Lines {
		i, ok := index[l.OrderLineID]
		if !ok {
			return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris tidak dikenal", "Baris %s bukan baris aktif pesanan %s.", l.OrderLineID, o.ID)
		}
		ln := &in.Lines[i]
		if ln.RefundedQtyMilli+l.qtyMilli > ln.QtyMilli {
			return syncapi.Verdict{}, reject(api.RejectRefundQty, "Jumlah refund melebihi sisa",
				"Baris %s tinggal %s yang bisa direfund.", l.OrderLineID, milliText(ln.QtyMilli-ln.RefundedQtyMilli))
		}
		ln.QtyMilliNow = l.qtyMilli
	}
	res := money.Refund(in)
	if res.Total <= 0 {
		return syncapi.Verdict{}, reject(api.RejectNothingToRefund, "Tidak ada yang dikembalikan", "Refund ini bernilai Rp%d.", res.Total)
	}

	// Where the money went (rule 3): the device's fact. Every method must be the business's; QRIS goes
	// back by hand in the MVP (rule 4), so every refund payment is manual. Kasbon is not money handed
	// back and is refused.
	var handed, cash int64
	codes := make([]string, 0, len(p.Payments))
	for _, pay := range p.Payments {
		handed += pay.Amount
		if pay.MethodCode == methodCash {
			cash += pay.Amount
		}
		codes = append(codes, pay.MethodCode)
	}
	methodRows, err := q.ListPaymentMethodsByCode(ctx, store.ListPaymentMethodsByCodeParams{BusinessID: d.BusinessID, Codes: codes})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	for _, code := range codes {
		i := slices.IndexFunc(methodRows, func(r store.ListPaymentMethodsByCodeRow) bool { return r.Code == code })
		if i < 0 || methodRows[i].Kind == "receivable" || (methodRows[i].Kind == "cash") != (code == methodCash) {
			return syncapi.Verdict{}, reject(api.RejectUnsupportedPay, "Metode tidak didukung", "Metode %q tidak ada di usaha ini atau tidak bisa dipakai untuk refund.", code)
		}
		if !methodRows[i].Enabled {
			review.add(api.ReviewMethodDisabled)
		}
	}

	// Never more back than was paid less earlier refunds (rule 7), in the server's figure and in
	// the money the device says it handed back.
	left := o.PaidTotal - o.RefundedTotal
	if res.Total > left || handed > left {
		return syncapi.Verdict{}, reject(api.RejectRefundOverPaid, "Refund melebihi yang dibayar",
			"Sisa yang bisa direfund Rp%d; refund ini Rp%d (dikembalikan Rp%d).", left, res.Total, handed)
	}

	// Cash leaves the drawer of the shift that is open on this device now, not the sale's (rule 6).
	shift := uuid.NullUUID{}
	if r.ShiftID != nil && *r.ShiftID != uuid.Nil {
		s, err := q.GetShiftOfDevice(ctx, store.GetShiftOfDeviceParams{BusinessID: d.BusinessID, ID: *r.ShiftID, DeviceID: d.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownShift, "Shift tidak dikenal", "Shift %s bukan shift perangkat ini.", *r.ShiftID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if s.Status == "closed" && cash > 0 {
			return syncapi.Verdict{}, reject(api.RejectShiftClosed, "Shift sudah ditutup", "Uang tunai tidak bisa keluar dari laci shift %s yang sudah ditutup.", s.ID)
		}
		shift = nullUUID(s.ID)
	} else if cash > 0 {
		return syncapi.Verdict{}, reject(api.RejectNoShift, "Refund tunai perlu shift", "Refund tunai harus membawa shift_id shift yang sedang terbuka.")
	}

	if r.Total != nil && *r.Total != res.Total {
		review.add(api.ReviewRefundTotalMismatch)
	}
	if handed != res.Total {
		review.add(api.ReviewRefundPaymentMismatch)
	}

	at := happenedAt(r.CreatedAt, m)
	restock := r.Restock == nil || *r.Restock
	ext := map[string]any{"mutation_id": m.ID}
	if r.Total != nil {
		ext["claimed_total"] = *r.Total
	}
	if len(review) > 0 {
		ext["review"] = []string(review)
	}
	extJSON, _ := json.Marshal(ext)
	n, err := q.InsertRefund(ctx, store.InsertRefundParams{
		ID: r.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: d.ID, ShiftID: shift, OrderID: o.ID,
		ReasonCode: r.ReasonCode, ReasonNote: note, Restock: restock, Total: res.Total, LinesAmount: res.LinesAmount,
		ServiceCharge: res.ServiceCharge, Tax: res.Tax, FeeTotal: res.FeeTotal, Charges: refundDetail(orderDetail, res),
		Rounding: res.Rounding, CreatedBy: m.ActorID, ApprovedBy: approvedBy,
		ApprovalID: nullUUID(dec.ApprovalID), CreatedAt: at, Ext: extJSON,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		return syncapi.Verdict{}, reject(api.RejectRefundIDTaken, "ID refund sudah dipakai", "Refund %s sudah ada.", r.ID)
	}
	for _, l := range p.Lines {
		lr := res.Lines[index[l.OrderLineID]]
		n, err := q.InsertRefundLine(ctx, store.InsertRefundLineParams{
			ID: l.ID, BusinessID: d.BusinessID, RefundID: r.ID, OrderLineID: l.OrderLineID,
			Qty:    pgtype.Numeric{Int: big.NewInt(l.qtyMilli), Exp: -3, Valid: true},
			Amount: lr.Amount, TaxAmount: lr.Tax,
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, reject(api.RejectLineIDTaken, "ID baris refund sudah dipakai", "Baris refund %s sudah ada.", l.ID)
		}
	}
	for _, pay := range p.Payments {
		n, err := q.InsertRefundPayment(ctx, store.InsertRefundPaymentParams{
			ID: pay.ID, BusinessID: d.BusinessID, RefundID: r.ID, MethodCode: pay.MethodCode, Amount: pay.Amount,
			Reference: text(pay.Reference), CreatedAt: &at,
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, reject(api.RejectPaymentIDTaken, "ID pembayaran keluar sudah dipakai", "Pembayaran keluar %s sudah ada.", pay.ID)
		}
	}

	status := "partially_refunded"
	if res.Full {
		status = "refunded"
	}
	if n, err := q.AddRefundToOrder(ctx, store.AddRefundToOrderParams{Amount: res.Total, Status: status, BusinessID: d.BusinessID, ID: o.ID}); err != nil {
		return syncapi.Verdict{}, err
	} else if n == 0 {
		return syncapi.Verdict{}, fmt.Errorf("refund %s: order %s changed under its lock", r.ID, o.ID)
	}

	methods := make([]map[string]any, 0, len(p.Payments))
	for _, pay := range p.Payments {
		methods = append(methods, map[string]any{"method_code": pay.MethodCode, "amount": pay.Amount})
	}
	data, _ := json.Marshal(map[string]any{
		"refund_id": r.ID, "total": res.Total, "reason_code": r.ReasonCode, "reason_note": note.String, "restock": restock,
		"payments": methods, "occurred_at": at.UTC(), "mutation_id": m.ID, "review": []string(review),
	})
	if err := q.InsertSalesAudit(ctx, store.InsertSalesAuditParams{
		BusinessID: d.BusinessID, ActorMembershipID: nullUUID(m.ActorID), ApprovedBy: nullUUID(approvedBy), DeviceID: nullUUID(d.ID),
		Action: "refund.created", TargetType: pgtype.Text{String: "order", Valid: true}, TargetID: nullUUID(o.ID), Data: data,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	// Stock is not taken by a sale yet (docs/specs/stock.md): restock is recorded, nothing moves.
	if err := publish(ctx, tx, d, m, "refund.created", map[string]any{
		"refund_id": r.ID, "order_id": o.ID, "total": res.Total, "payments": methods, "reason_code": r.ReasonCode,
		"approved_by": approvedBy, "shift_id": nullIfZero(shift), "restock": restock, "order_status": status,
	}, at); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(map[string]any{"refund_total": res.Total, "order_status": status}), nil
}

// milliText writes thousandths as a decimal quantity: 1500 -> "1.5".
func milliText(v int64) string {
	s := fmt.Sprintf("%d.%03d", v/1000, v%1000)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
