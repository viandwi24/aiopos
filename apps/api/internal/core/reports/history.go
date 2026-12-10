package reports

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Shift and transaction history for the owner (US-093, US-102, docs/specs/cash.md and
// docs/specs/sales.md CORE-34). Read only. The caller (HTTP) narrows outlets and people with its
// scope and hides the expected cash from whoever lacks shift.view_expected.

var shiftStatuses = []string{"open", "closed", "conflict"}
var orderStatuses = []string{"open", "paid", "partially_refunded", "refunded", "voided"}

// read runs fn in a read transaction of the business with its time zone.
func (s *Service) read(ctx context.Context, biz uuid.UUID, fn func(ctx context.Context, q *store.Queries, loc *time.Location) error) error {
	ctx = tenant.WithBusiness(ctx, biz)
	return s.run.ReadTx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		tz, err := s.business.Timezone(ctx, tx)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return fmt.Errorf("business time zone %q: %w", tz, err)
		}
		return fn(ctx, store.New(tx), loc)
	})
}

// bounds turns an optional range of local days into optional UTC bounds [from, to).
func bounds(r api.Range, loc *time.Location) (from, to *time.Time, err error) {
	if r.From != "" {
		f, perr := time.ParseInLocation("2006-01-02", r.From, loc)
		if perr != nil {
			return nil, nil, apperr.ErrBadRequest.WithDetail("from %q bukan tanggal YYYY-MM-DD", r.From)
		}
		u := f.UTC()
		from = &u
	}
	if r.To != "" {
		l, perr := time.ParseInLocation("2006-01-02", r.To, loc)
		if perr != nil {
			return nil, nil, apperr.ErrBadRequest.WithDetail("to %q bukan tanggal YYYY-MM-DD", r.To)
		}
		u := l.AddDate(0, 0, 1).UTC()
		to = &u
	}
	if from != nil && to != nil && !to.After(*from) {
		return nil, nil, apperr.ErrBadRequest.WithDetail("from tidak boleh setelah to")
	}
	return from, to, nil
}

func pageSize(n int) int32 {
	switch {
	case n <= 0:
		return api.DefaultPage
	case n > api.MaxPage:
		return api.MaxPage
	}
	return int32(n)
}

func oneOf(v string, allowed []string, name string) error {
	if v == "" {
		return nil
	}
	for _, a := range allowed {
		if v == a {
			return nil
		}
	}
	return apperr.ErrBadRequest.WithDetail("%s harus salah satu dari %v", name, allowed)
}

func nullID(p *uuid.UUID) uuid.NullUUID {
	if p == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *p, Valid: true}
}

func idPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	id := n.UUID
	return &id
}

func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func i8(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func person(id uuid.NullUUID, name pgtype.Text) *api.Person {
	if !id.Valid {
		return nil
	}
	return &api.Person{ID: id.UUID, Name: name.String}
}

// likeArg makes a search text safe for ILIKE: % and _ match themselves.
func likeArg(s string) pgtype.Text {
	s = strings.TrimSpace(s)
	if s == "" {
		return pgtype.Text{}
	}
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return pgtype.Text{String: r.Replace(s), Valid: true}
}

func toShift(r store.ListShiftsRow) api.Shift {
	out := api.Shift{
		ID: r.ID, OutletID: r.OutletID, OutletName: r.OutletName, DeviceID: r.DeviceID, DeviceCode: r.DeviceCode,
		DeviceName: r.DeviceName, Status: r.Status, ReviewCode: r.ReviewCode.String,
		OpenedBy: api.Person{ID: r.OpenedBy, Name: r.OpenedByName}, OpenedAt: r.OpenedAt, OpeningCash: r.OpeningCash,
		ClosedBy: person(r.ClosedBy, r.ClosedByName), ClosedAt: r.ClosedAt,
		CountedCash: i8(r.CountedCash), ExpectedCash: i8(r.ExpectedCash), Variance: i8(r.Variance),
		NoteRequired: r.NoteRequired, CloseNote: r.CloseNote.String,
	}
	return out
}

// ListShifts implements api.History.
func (s *Service) ListShifts(ctx context.Context, biz uuid.UUID, q api.ShiftQuery) (api.ShiftPage, error) {
	if err := oneOf(q.Status, shiftStatuses, "status"); err != nil {
		return api.ShiftPage{}, err
	}
	out := api.ShiftPage{Items: []api.Shift{}}
	err := s.read(ctx, biz, func(ctx context.Context, st *store.Queries, loc *time.Location) error {
		from, to, err := bounds(q.Range, loc)
		if err != nil {
			return err
		}
		lim := pageSize(q.Limit)
		rows, err := st.ListShifts(ctx, store.ListShiftsParams{
			BusinessID: biz, OutletIds: q.Outlets, Status: optText(q.Status), DeviceID: nullID(q.DeviceID),
			MemberID: nullID(q.MemberID), FromTs: from, ToTs: to, AfterID: nullID(q.After), Lim: lim + 1,
		})
		if err != nil {
			return fmt.Errorf("list shifts: %w", err)
		}
		for i, r := range rows {
			if i == int(lim) {
				last := out.Items[len(out.Items)-1].ID
				out.NextCursor = &last
				break
			}
			out.Items = append(out.Items, toShift(r))
		}
		return nil
	})
	return out, err
}

// GetShift implements api.History.
func (s *Service) GetShift(ctx context.Context, biz, id uuid.UUID) (api.ShiftDetail, error) {
	var out api.ShiftDetail
	err := s.read(ctx, biz, func(ctx context.Context, st *store.Queries, _ *time.Location) error {
		rows, err := st.ListShifts(ctx, store.ListShiftsParams{BusinessID: biz, ID: uuid.NullUUID{UUID: id, Valid: true}, Lim: 1})
		if err != nil {
			return fmt.Errorf("get shift %s: %w", id, err)
		}
		if len(rows) == 0 {
			return apperr.ErrNotFound.WithDetail("Shift tidak ditemukan.")
		}
		out.Shift = toShift(rows[0])
		parts, err := st.ShiftCashParts(ctx, store.ShiftCashPartsParams{BusinessID: biz, ID: id})
		if err != nil {
			return fmt.Errorf("shift %s cash: %w", id, err)
		}
		out.Breakdown = api.CashBreakdown{
			OpeningCash: parts.OpeningCash, CashSales: parts.CashSales, ReceivableCash: parts.ReceivableCash,
			PayIn: parts.PayIn, PayOut: parts.PayOut, RefundsCash: parts.RefundsCash,
		}
		if out.Status != "closed" {
			// Not closed yet: the expected cash is what the drawer should hold now.
			e := out.Breakdown.Expected()
			out.ExpectedCash, out.Variance = &e, nil
		}
		moves, err := st.ListShiftMovements(ctx, store.ListShiftMovementsParams{BusinessID: biz, ShiftID: id})
		if err != nil {
			return err
		}
		out.Movements = make([]api.CashMovement, 0, len(moves))
		for _, m := range moves {
			out.Movements = append(out.Movements, api.CashMovement{
				ID: m.ID, Kind: m.Kind, Amount: m.Amount, Category: m.Category.String, Note: m.Note.String,
				CreatedBy: api.Person{ID: m.CreatedBy, Name: m.CreatedByName}, ApprovedBy: person(m.ApprovedBy, m.ApprovedByName),
				CreatedAt: m.CreatedAt,
			})
		}
		pays, err := st.ShiftPaymentsByMethod(ctx, store.ShiftPaymentsByMethodParams{BusinessID: biz, ShiftID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		out.Payments = make([]api.MethodTotal, 0, len(pays))
		for _, p := range pays {
			out.Payments = append(out.Payments, api.MethodTotal{Method: p.MethodCode, Count: p.PaymentCount, Amount: p.Amount})
		}
		reps, err := st.ShiftRepaymentsByMethod(ctx, store.ShiftRepaymentsByMethodParams{BusinessID: biz, ShiftID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		out.ReceivableRepayments = make([]api.MethodTotal, 0, len(reps))
		for _, p := range reps {
			out.ReceivableRepayments = append(out.ReceivableRepayments, api.MethodTotal{Method: p.MethodCode, Count: p.PaymentCount, Amount: p.Amount})
		}
		stats, err := st.ShiftOrderStats(ctx, store.ShiftOrderStatsParams{BusinessID: biz, ShiftID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		out.OrderCount, out.SalesTotal, out.VoidCount = stats.OrderCount, stats.SalesTotal, stats.VoidCount
		return nil
	})
	return out, err
}

func toOrder(r store.ListOrdersRow) api.Order {
	return api.Order{
		ID: r.ID, Number: r.Number, OutletID: r.OutletID, OutletName: r.OutletName, DeviceID: r.DeviceID, DeviceCode: r.DeviceCode,
		ShiftID: idPtr(r.ShiftID), Status: r.Status, OrderType: r.OrderType.String, Label: r.Label.String,
		CustomerID: idPtr(r.CustomerID), CustomerName: r.CustomerName.String,
		Total: r.Total, PaidTotal: r.PaidTotal, RefundedTotal: r.RefundedTotal, TotalMismatch: r.TotalMismatch,
		CreatedBy: api.Person{ID: r.CreatedBy, Name: r.CreatedByName}, CreatedAt: r.CreatedAt, ClosedAt: r.ClosedAt,
		LineCount: r.LineCount,
	}
}

// ListOrders implements api.History.
func (s *Service) ListOrders(ctx context.Context, biz uuid.UUID, q api.OrderQuery) (api.OrderPage, error) {
	if err := oneOf(q.Status, orderStatuses, "status"); err != nil {
		return api.OrderPage{}, err
	}
	out := api.OrderPage{Items: []api.Order{}}
	err := s.read(ctx, biz, func(ctx context.Context, st *store.Queries, loc *time.Location) error {
		from, to, err := bounds(q.Range, loc)
		if err != nil {
			return err
		}
		var total pgtype.Int8
		if q.Total != nil {
			total = pgtype.Int8{Int64: *q.Total, Valid: true}
		}
		lim := pageSize(q.Limit)
		rows, err := st.ListOrders(ctx, store.ListOrdersParams{
			BusinessID: biz, OutletIds: q.Outlets, Status: optText(q.Status), ShiftID: nullID(q.ShiftID),
			DeviceID: nullID(q.DeviceID), CreatedBy: nullID(q.CreatedBy), MemberID: nullID(q.MemberID),
			Number: likeArg(q.Number), Customer: likeArg(q.Customer), CustomerID: nullID(q.CustomerID), Total: total,
			FromTs: from, ToTs: to, AfterID: nullID(q.After), Lim: lim + 1,
		})
		if err != nil {
			return fmt.Errorf("list orders: %w", err)
		}
		for i, r := range rows {
			if i == int(lim) {
				last := out.Items[len(out.Items)-1].ID
				out.NextCursor = &last
				break
			}
			out.Items = append(out.Items, toOrder(r))
		}
		return nil
	})
	return out, err
}

// GetOrder implements api.History.
func (s *Service) GetOrder(ctx context.Context, biz, id uuid.UUID, member *uuid.UUID) (api.OrderDetail, error) {
	var out api.OrderDetail
	err := s.read(ctx, biz, func(ctx context.Context, st *store.Queries, _ *time.Location) error {
		o, err := st.GetOrder(ctx, store.GetOrderParams{BusinessID: biz, ID: id, MemberID: nullID(member)})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound.WithDetail("Transaksi tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("get order %s: %w", id, err)
		}
		out = api.OrderDetail{
			Order: api.Order{
				ID: o.ID, Number: o.Number, OutletID: o.OutletID, OutletName: o.OutletName, DeviceID: o.DeviceID,
				DeviceCode: o.DeviceCode, ShiftID: idPtr(o.ShiftID), Status: o.Status, OrderType: o.OrderType.String,
				Label: o.Label.String, CustomerID: idPtr(o.CustomerID), CustomerName: o.CustomerName.String,
				Total: o.Total, PaidTotal: o.PaidTotal, RefundedTotal: o.RefundedTotal, TotalMismatch: o.TotalMismatch,
				CreatedBy: api.Person{ID: o.CreatedBy, Name: o.CreatedByName}, CreatedAt: o.CreatedAt, ClosedAt: o.ClosedAt,
			},
			DeviceName: o.DeviceName, Channel: o.Channel, TaxRateBP: o.TaxRateBp, ServiceChargeBP: o.ServiceChargeBp,
			TaxInclusive: o.TaxInclusive, Subtotal: o.Subtotal, DiscountTotal: o.DiscountTotal,
			ServiceChargeTotal: o.ServiceChargeTotal, TaxTotal: o.TaxTotal, Rounding: o.Rounding,
			ClosedBy: person(o.ClosedBy, o.ClosedByName), VoidedBy: person(o.VoidedBy, o.VoidedByName),
			VoidApprovedBy: person(o.VoidApprovedBy, o.VoidApprovedByName), VoidReason: o.VoidReason.String,
			VoidReasonNote: o.VoidReasonNote.String, VoidedAt: o.VoidedAt, OwnShift: member != nil && o.ShiftID.Valid && o.OwnShift,
		}
		lines, err := st.ListOrderLines(ctx, store.ListOrderLinesParams{BusinessID: biz, OrderID: id})
		if err != nil {
			return err
		}
		out.Lines = make([]api.OrderLine, 0, len(lines))
		for _, l := range lines {
			if l.Status == "active" {
				out.LineCount++
			}
			out.Lines = append(out.Lines, api.OrderLine{
				ID: l.ID, ProductName: l.ProductName, VariantName: l.VariantName, Qty: l.Qty, UnitPrice: l.UnitPrice,
				ModifiersTotal: l.ModifiersTotal, Modifiers: l.Modifiers, Gross: l.Gross, LineDiscount: l.LineDiscount,
				OrderDiscountAlloc: l.OrderDiscountAlloc, Net: l.Net, TaxAlloc: l.TaxAlloc, Note: l.Note.String,
				Status: l.Status, VoidedBy: person(l.VoidedBy, l.VoidedByName),
				VoidApprovedBy: person(l.VoidApprovedBy, l.VoidApprovedByName), VoidReason: l.VoidReason.String,
				VoidReasonNote: l.VoidReasonNote.String, VoidedAt: l.VoidedAt, CreatedAt: l.CreatedAt,
			})
		}
		discounts, err := st.ListOrderDiscounts(ctx, store.ListOrderDiscountsParams{BusinessID: biz, OrderID: id})
		if err != nil {
			return err
		}
		out.Discounts = make([]api.OrderDiscount, 0, len(discounts))
		for _, d := range discounts {
			out.Discounts = append(out.Discounts, api.OrderDiscount{
				ID: d.ID, LineID: idPtr(d.OrderLineID), Kind: d.Kind, Value: d.Value, Amount: d.Amount, Reason: d.Reason.String,
				CreatedBy: api.Person{ID: d.CreatedBy, Name: d.CreatedByName}, ApprovedBy: person(d.ApprovedBy, d.ApprovedByName),
				CreatedAt: d.CreatedAt,
			})
		}
		pays, err := st.ListOrderPayments(ctx, store.ListOrderPaymentsParams{BusinessID: biz, OrderID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		out.Payments = make([]api.OrderPayment, 0, len(pays))
		for _, p := range pays {
			out.Payments = append(out.Payments, api.OrderPayment{
				ID: p.ID, Method: p.MethodCode, Status: p.Status, Amount: p.Amount, Tendered: i8(p.Tendered),
				ChangeDue: i8(p.ChangeDue), Reference: p.Reference.String, ShiftID: idPtr(p.ShiftID),
				CreatedBy: person(p.CreatedBy, p.CreatedByName), CreatedAt: p.CreatedAt,
			})
		}
		refunds, err := st.ListOrderRefunds(ctx, store.ListOrderRefundsParams{BusinessID: biz, OrderID: id})
		if err != nil {
			return err
		}
		out.Refunds = make([]api.OrderRefund, 0, len(refunds))
		for _, r := range refunds {
			out.Refunds = append(out.Refunds, api.OrderRefund{
				ID: r.ID, Reason: r.ReasonCode, ReasonNote: r.ReasonNote.String, Restock: r.Restock, Total: r.Total,
				ShiftID: idPtr(r.ShiftID), CreatedBy: api.Person{ID: r.CreatedBy, Name: r.CreatedByName},
				ApprovedBy: api.Person{ID: r.ApprovedBy, Name: r.ApprovedByName}, CreatedAt: r.CreatedAt, Payments: r.Payments,
				Lines: r.Lines, LinesAmount: r.LinesAmount, ServiceCharge: r.ServiceCharge, Tax: r.Tax, Rounding: r.Rounding,
			})
		}
		return nil
	})
	return out, err
}
