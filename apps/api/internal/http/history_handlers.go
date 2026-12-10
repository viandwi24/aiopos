package http

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// Owner views of shifts and transactions (US-093, US-102). The route lets in report.view and
// report.view_own_shift; the second sees only the shifts it opened or closed, and the orders of
// those shifts. The expected cash, the variance and the breakdown go only to shift.view_expected
// (CORE-27 rule 2). Outlets follow the caller's scope (#143).

func (a apiWithReports) GetShifts(w http.ResponseWriter, r *http.Request, p gen.GetShiftsParams) {
	a.listShifts(w, r, p)
}

func (a apiWithReports) GetShiftsShiftId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetShiftsShiftIdParams) {
	a.getShift(w, r, id)
}

func (a apiWithReports) GetOrders(w http.ResponseWriter, r *http.Request, p gen.GetOrdersParams) {
	a.listOrders(w, r, p)
}

func (a apiWithReports) GetOrdersOrderId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetOrdersOrderIdParams) {
	a.getOrder(w, r, id)
}

// historyCaller is who reads and how far: member is set when the caller may see only its own shifts.
func historyCaller(r *http.Request) (auth.Principal, *uuid.UUID, error) {
	pr, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		return pr, nil, apperr.ErrUnauthenticated
	}
	switch {
	case pr.Perms.Has(auth.ReportView):
		return pr, nil, nil
	case pr.Perms.Has(auth.ReportViewOwnShift) && pr.MembershipID != uuid.Nil:
		id := pr.MembershipID
		return pr, &id, nil
	}
	return pr, nil, apperr.ErrForbidden.WithDetail("Butuh izin report.view atau report.view_own_shift.")
}

func dateArg(d *openapi_types.Date) string {
	if d == nil {
		return ""
	}
	return d.Format("2006-01-02")
}

func uuidArg(id *openapi_types.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := uuid.UUID(*id)
	return &v
}

func intArg(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

func strArg(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type personOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func personPtr(p *reports.Person) *personOut {
	if p == nil {
		return nil
	}
	return &personOut{ID: p.ID, Name: p.Name}
}

type shiftOut struct {
	ID           uuid.UUID  `json:"id"`
	OutletID     uuid.UUID  `json:"outlet_id"`
	OutletName   string     `json:"outlet_name"`
	DeviceID     uuid.UUID  `json:"device_id"`
	DeviceCode   string     `json:"device_code"`
	DeviceName   string     `json:"device_name"`
	Status       string     `json:"status"`
	ReviewCode   *string    `json:"review_code"`
	OpenedBy     personOut  `json:"opened_by"`
	OpenedAt     time.Time  `json:"opened_at"`
	OpeningCash  int64      `json:"opening_cash"`
	ClosedBy     *personOut `json:"closed_by"`
	ClosedAt     *time.Time `json:"closed_at"`
	CountedCash  *int64     `json:"counted_cash"`
	ExpectedCash *int64     `json:"expected_cash"`
	Variance     *int64     `json:"variance"`
	NoteRequired bool       `json:"note_required"`
	CloseNote    *string    `json:"close_note"`
}

func toShiftOut(s reports.Shift, seeExpected bool) shiftOut {
	out := shiftOut{
		ID: s.ID, OutletID: s.OutletID, OutletName: s.OutletName, DeviceID: s.DeviceID, DeviceCode: s.DeviceCode,
		DeviceName: s.DeviceName, Status: s.Status, ReviewCode: nonEmpty(s.ReviewCode),
		OpenedBy: personOut{ID: s.OpenedBy.ID, Name: s.OpenedBy.Name}, OpenedAt: s.OpenedAt, OpeningCash: s.OpeningCash,
		ClosedBy: personPtr(s.ClosedBy), ClosedAt: s.ClosedAt, CountedCash: s.CountedCash,
		NoteRequired: s.NoteRequired, CloseNote: nonEmpty(s.CloseNote),
	}
	if seeExpected {
		out.ExpectedCash, out.Variance = s.ExpectedCash, s.Variance
	}
	return out
}

func (h *reportsHandlers) listShifts(w http.ResponseWriter, r *http.Request, p gen.GetShiftsParams) {
	pr, member, err := historyCaller(r)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlets, err := pr.Scope.Filter(uuidArg(p.OutletId))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	q := reports.ShiftQuery{
		Range:   reports.Range{From: dateArg(p.From), To: dateArg(p.To)},
		Outlets: outlets, DeviceID: uuidArg(p.DeviceId), MemberID: member, After: uuidArg(p.Cursor), Limit: intArg(p.Limit),
	}
	if p.Status != nil {
		q.Status = string(*p.Status)
	}
	page, err := h.svc.ListShifts(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	see := pr.Perms.Has(auth.ShiftViewExpected)
	items := make([]shiftOut, 0, len(page.Items))
	for _, s := range page.Items {
		items = append(items, toShiftOut(s, see))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": page.NextCursor})
}

type breakdownOut struct {
	OpeningCash    int64 `json:"opening_cash"`
	CashSales      int64 `json:"cash_sales"`
	ReceivableCash int64 `json:"receivable_cash"`
	PayIn          int64 `json:"pay_in"`
	PayOut         int64 `json:"pay_out"`
	RefundsCash    int64 `json:"refunds_cash"`
}

type movementOut struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	Amount     int64      `json:"amount"`
	Category   *string    `json:"category"`
	Note       *string    `json:"note"`
	CreatedBy  personOut  `json:"created_by"`
	ApprovedBy *personOut `json:"approved_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

type methodOut struct {
	Method string `json:"method_code"`
	Count  int64  `json:"count"`
	Amount int64  `json:"amount"`
}

type shiftDetailOut struct {
	shiftOut
	Breakdown            *breakdownOut `json:"breakdown"`
	Movements            []movementOut `json:"movements"`
	Payments             []methodOut   `json:"payments"`
	ReceivableRepayments []methodOut   `json:"receivable_repayments"`
	OrderCount           int64         `json:"order_count"`
	SalesTotal           int64         `json:"sales_total"`
	VoidCount            int64         `json:"void_count"`
}

func (h *reportsHandlers) getShift(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	pr, member, err := historyCaller(r)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	d, err := h.svc.GetShift(r.Context(), pr.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := pr.Scope.Check(d.OutletID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if member != nil && d.OpenedBy.ID != *member && (d.ClosedBy == nil || d.ClosedBy.ID != *member) {
		httpx.WriteProblem(w, r, apperr.ErrNotFound.WithDetail("Shift tidak ditemukan."))
		return
	}
	see := pr.Perms.Has(auth.ShiftViewExpected)
	out := shiftDetailOut{
		shiftOut: toShiftOut(d.Shift, see), Movements: make([]movementOut, 0, len(d.Movements)),
		Payments: make([]methodOut, 0, len(d.Payments)), OrderCount: d.OrderCount, SalesTotal: d.SalesTotal, VoidCount: d.VoidCount,
	}
	if see {
		b := d.Breakdown
		out.Breakdown = &breakdownOut{OpeningCash: b.OpeningCash, CashSales: b.CashSales, ReceivableCash: b.ReceivableCash,
			PayIn: b.PayIn, PayOut: b.PayOut, RefundsCash: b.RefundsCash}
	}
	for _, m := range d.Movements {
		out.Movements = append(out.Movements, movementOut{
			ID: m.ID, Kind: m.Kind, Amount: m.Amount, Category: nonEmpty(m.Category), Note: nonEmpty(m.Note),
			CreatedBy: personOut{ID: m.CreatedBy.ID, Name: m.CreatedBy.Name}, ApprovedBy: personPtr(m.ApprovedBy), CreatedAt: m.CreatedAt,
		})
	}
	for _, p := range d.Payments {
		out.Payments = append(out.Payments, methodOut{Method: p.Method, Count: p.Count, Amount: p.Amount})
	}
	out.ReceivableRepayments = make([]methodOut, 0, len(d.ReceivableRepayments))
	for _, p := range d.ReceivableRepayments {
		out.ReceivableRepayments = append(out.ReceivableRepayments, methodOut{Method: p.Method, Count: p.Count, Amount: p.Amount})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

type orderOut struct {
	ID            uuid.UUID  `json:"id"`
	Number        string     `json:"number"`
	OutletID      uuid.UUID  `json:"outlet_id"`
	OutletName    string     `json:"outlet_name"`
	DeviceID      uuid.UUID  `json:"device_id"`
	DeviceCode    string     `json:"device_code"`
	ShiftID       *uuid.UUID `json:"shift_id"`
	Status        string     `json:"status"`
	OrderType     *string    `json:"order_type"`
	Label         *string    `json:"label"`
	CustomerID    *uuid.UUID `json:"customer_id"`
	CustomerName  *string    `json:"customer_name"`
	Total         int64      `json:"total"`
	PaidTotal     int64      `json:"paid_total"`
	RefundedTotal int64      `json:"refunded_total"`
	TotalMismatch bool       `json:"total_mismatch"`
	CreatedBy     personOut  `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	ClosedAt      *time.Time `json:"closed_at"`
	LineCount     int64      `json:"line_count"`
}

func toOrderOut(o reports.Order) orderOut {
	return orderOut{
		ID: o.ID, Number: o.Number, OutletID: o.OutletID, OutletName: o.OutletName, DeviceID: o.DeviceID, DeviceCode: o.DeviceCode,
		ShiftID: o.ShiftID, Status: o.Status, OrderType: nonEmpty(o.OrderType), Label: nonEmpty(o.Label),
		CustomerID: o.CustomerID, CustomerName: nonEmpty(o.CustomerName), Total: o.Total, PaidTotal: o.PaidTotal,
		RefundedTotal: o.RefundedTotal, TotalMismatch: o.TotalMismatch,
		CreatedBy: personOut{ID: o.CreatedBy.ID, Name: o.CreatedBy.Name}, CreatedAt: o.CreatedAt, ClosedAt: o.ClosedAt,
		LineCount: o.LineCount,
	}
}

func (h *reportsHandlers) listOrders(w http.ResponseWriter, r *http.Request, p gen.GetOrdersParams) {
	pr, member, err := historyCaller(r)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlets, err := pr.Scope.Filter(uuidArg(p.OutletId))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	q := reports.OrderQuery{
		Range:   reports.Range{From: dateArg(p.From), To: dateArg(p.To)},
		Outlets: outlets, ShiftID: uuidArg(p.ShiftId), DeviceID: uuidArg(p.DeviceId), CreatedBy: uuidArg(p.CreatedBy),
		MemberID: member, Number: strArg(p.Number), Customer: strArg(p.Customer), CustomerID: uuidArg(p.CustomerId), After: uuidArg(p.Cursor), Limit: intArg(p.Limit),
	}
	if p.Status != nil {
		q.Status = string(*p.Status)
	}
	if p.Total != nil {
		t := int64(*p.Total)
		q.Total = &t
	}
	page, err := h.svc.ListOrders(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]orderOut, 0, len(page.Items))
	for _, o := range page.Items {
		items = append(items, toOrderOut(o))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": page.NextCursor})
}

type lineOut struct {
	ID                 uuid.UUID       `json:"id"`
	ProductName        string          `json:"product_name"`
	VariantName        string          `json:"variant_name"`
	Qty                string          `json:"qty"`
	UnitPrice          int64           `json:"unit_price"`
	Modifiers          json.RawMessage `json:"modifiers"`
	ModifiersTotal     int64           `json:"modifiers_total"`
	Gross              int64           `json:"gross"`
	LineDiscount       int64           `json:"line_discount"`
	OrderDiscountAlloc int64           `json:"order_discount_alloc"`
	Net                int64           `json:"net"`
	TaxAlloc           int64           `json:"tax_alloc"`
	Note               *string         `json:"note"`
	Status             string          `json:"status"`
	VoidedBy           *personOut      `json:"voided_by"`
	VoidApprovedBy     *personOut      `json:"void_approved_by"`
	VoidReason         *string         `json:"void_reason"`
	VoidReasonNote     *string         `json:"void_reason_note"`
	VoidedAt           *time.Time      `json:"voided_at"`
	CreatedAt          time.Time       `json:"created_at"`
}

type discountOut struct {
	ID         uuid.UUID  `json:"id"`
	LineID     *uuid.UUID `json:"order_line_id"`
	Kind       string     `json:"kind"`
	Value      int64      `json:"value"`
	Amount     int64      `json:"amount"`
	Reason     *string    `json:"reason"`
	CreatedBy  personOut  `json:"created_by"`
	ApprovedBy *personOut `json:"approved_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

type paymentOut struct {
	ID        uuid.UUID  `json:"id"`
	Method    string     `json:"method_code"`
	Status    string     `json:"status"`
	Amount    int64      `json:"amount"`
	Tendered  *int64     `json:"tendered"`
	ChangeDue *int64     `json:"change_due"`
	Reference *string    `json:"reference"`
	ShiftID   *uuid.UUID `json:"shift_id"`
	CreatedBy *personOut `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
}

type refundOut struct {
	ID            uuid.UUID       `json:"id"`
	Reason        string          `json:"reason_code"`
	ReasonNote    *string         `json:"reason_note"`
	Restock       bool            `json:"restock"`
	Total         int64           `json:"total"`
	LinesAmount   int64           `json:"lines_amount"`
	ServiceCharge int64           `json:"service_charge"`
	Tax           int64           `json:"tax"`
	Rounding      int64           `json:"rounding"`
	ShiftID       *uuid.UUID      `json:"shift_id"`
	CreatedBy     personOut       `json:"created_by"`
	ApprovedBy    personOut       `json:"approved_by"`
	CreatedAt     time.Time       `json:"created_at"`
	Payments      json.RawMessage `json:"payments"`
	Lines         json.RawMessage `json:"lines"`
}

type orderDetailOut struct {
	orderOut
	DeviceName         string        `json:"device_name"`
	Channel            string        `json:"channel"`
	TaxRateBP          int32         `json:"tax_rate_bp"`
	TaxInclusive       bool          `json:"tax_inclusive"`
	ServiceChargeBP    int32         `json:"service_charge_bp"`
	Subtotal           int64         `json:"subtotal"`
	DiscountTotal      int64         `json:"discount_total"`
	ServiceChargeTotal int64         `json:"service_charge_total"`
	TaxTotal           int64         `json:"tax_total"`
	Rounding           int64         `json:"rounding"`
	ClosedBy           *personOut    `json:"closed_by"`
	VoidedBy           *personOut    `json:"voided_by"`
	VoidApprovedBy     *personOut    `json:"void_approved_by"`
	VoidReason         *string       `json:"void_reason"`
	VoidReasonNote     *string       `json:"void_reason_note"`
	VoidedAt           *time.Time    `json:"voided_at"`
	Lines              []lineOut     `json:"lines"`
	Discounts          []discountOut `json:"discounts"`
	Payments           []paymentOut  `json:"payments"`
	Refunds            []refundOut   `json:"refunds"`
}

func rawOr(b []byte, def string) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage(def)
	}
	return json.RawMessage(b)
}

func (h *reportsHandlers) getOrder(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	pr, member, err := historyCaller(r)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	d, err := h.svc.GetOrder(r.Context(), pr.BusinessID, id, member)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := pr.Scope.Check(d.OutletID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if member != nil && !d.OwnShift {
		httpx.WriteProblem(w, r, apperr.ErrNotFound.WithDetail("Transaksi tidak ditemukan."))
		return
	}
	out := orderDetailOut{
		orderOut: toOrderOut(d.Order), DeviceName: d.DeviceName, Channel: d.Channel, TaxRateBP: d.TaxRateBP,
		TaxInclusive: d.TaxInclusive, ServiceChargeBP: d.ServiceChargeBP, Subtotal: d.Subtotal, DiscountTotal: d.DiscountTotal,
		ServiceChargeTotal: d.ServiceChargeTotal, TaxTotal: d.TaxTotal, Rounding: d.Rounding,
		ClosedBy: personPtr(d.ClosedBy), VoidedBy: personPtr(d.VoidedBy), VoidApprovedBy: personPtr(d.VoidApprovedBy),
		VoidReason: nonEmpty(d.VoidReason), VoidReasonNote: nonEmpty(d.VoidReasonNote), VoidedAt: d.VoidedAt,
		Lines: make([]lineOut, 0, len(d.Lines)), Discounts: make([]discountOut, 0, len(d.Discounts)),
		Payments: make([]paymentOut, 0, len(d.Payments)), Refunds: make([]refundOut, 0, len(d.Refunds)),
	}
	for _, l := range d.Lines {
		out.Lines = append(out.Lines, lineOut{
			ID: l.ID, ProductName: l.ProductName, VariantName: l.VariantName, Qty: l.Qty, UnitPrice: l.UnitPrice,
			Modifiers: rawOr(l.Modifiers, "[]"), ModifiersTotal: l.ModifiersTotal, Gross: l.Gross, LineDiscount: l.LineDiscount,
			OrderDiscountAlloc: l.OrderDiscountAlloc, Net: l.Net, TaxAlloc: l.TaxAlloc, Note: nonEmpty(l.Note), Status: l.Status,
			VoidedBy: personPtr(l.VoidedBy), VoidApprovedBy: personPtr(l.VoidApprovedBy), VoidReason: nonEmpty(l.VoidReason),
			VoidReasonNote: nonEmpty(l.VoidReasonNote), VoidedAt: l.VoidedAt, CreatedAt: l.CreatedAt,
		})
	}
	for _, x := range d.Discounts {
		out.Discounts = append(out.Discounts, discountOut{
			ID: x.ID, LineID: x.LineID, Kind: x.Kind, Value: x.Value, Amount: x.Amount, Reason: nonEmpty(x.Reason),
			CreatedBy: personOut{ID: x.CreatedBy.ID, Name: x.CreatedBy.Name}, ApprovedBy: personPtr(x.ApprovedBy), CreatedAt: x.CreatedAt,
		})
	}
	for _, p := range d.Payments {
		out.Payments = append(out.Payments, paymentOut{
			ID: p.ID, Method: p.Method, Status: p.Status, Amount: p.Amount, Tendered: p.Tendered, ChangeDue: p.ChangeDue,
			Reference: nonEmpty(p.Reference), ShiftID: p.ShiftID, CreatedBy: personPtr(p.CreatedBy), CreatedAt: p.CreatedAt,
		})
	}
	for _, rf := range d.Refunds {
		out.Refunds = append(out.Refunds, refundOut{
			ID: rf.ID, Reason: rf.Reason, ReasonNote: nonEmpty(rf.ReasonNote), Restock: rf.Restock, Total: rf.Total,
			ShiftID: rf.ShiftID, CreatedBy: personOut{ID: rf.CreatedBy.ID, Name: rf.CreatedBy.Name},
			ApprovedBy: personOut{ID: rf.ApprovedBy.ID, Name: rf.ApprovedBy.Name}, CreatedAt: rf.CreatedAt,
			Payments: rawOr(rf.Payments, "[]"), Lines: rawOr(rf.Lines, "[]"), LinesAmount: rf.LinesAmount,
			ServiceCharge: rf.ServiceCharge, Tax: rf.Tax, Rounding: rf.Rounding,
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}
