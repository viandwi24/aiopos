package http

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	catalog "pos/api/internal/core/catalog/api"
	customers "pos/api/internal/core/customers/api"
	integrations "pos/api/internal/core/integrations/api"
	reports "pos/api/internal/core/reports/api"
	stock "pos/api/internal/core/stock/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// maxDailySalesDays is the longest range of GET /v1/public-api/reports/daily-sales.
const maxDailySalesDays = 93

// publicAPIHandlers serves the read-only API for third parties (docs/specs/public-api.md). The auth middleware
// already checked the key and its scope; the business comes from the principal (the key row), never from the
// request. Every call reads the whole business, never costs or profit.
type publicAPIHandlers struct {
	catalog   catalog.Service
	reports   reports.Service
	customers customers.Service
	stock     stock.Service
}

// apiWithPublicAPI puts the public API handlers over the rest of the API (see apiWithAuth).
type apiWithPublicAPI struct {
	gen.ServerInterface
	*publicAPIHandlers
}

func (a apiWithPublicAPI) GetPublicApiProducts(w http.ResponseWriter, r *http.Request, p gen.GetPublicApiProductsParams) {
	a.products(w, r, p)
}
func (a apiWithPublicAPI) GetPublicApiOrders(w http.ResponseWriter, r *http.Request, p gen.GetPublicApiOrdersParams) {
	a.orders(w, r, p)
}
func (a apiWithPublicAPI) GetPublicApiOrdersOrderId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	a.order(w, r, id)
}
func (a apiWithPublicAPI) GetPublicApiCustomers(w http.ResponseWriter, r *http.Request, p gen.GetPublicApiCustomersParams) {
	a.customerList(w, r, p)
}
func (a apiWithPublicAPI) GetPublicApiStockLevels(w http.ResponseWriter, r *http.Request, p gen.GetPublicApiStockLevelsParams) {
	a.stockLevels(w, r, p)
}
func (a apiWithPublicAPI) GetPublicApiReportsDailySales(w http.ResponseWriter, r *http.Request, p gen.GetPublicApiReportsDailySalesParams) {
	a.dailySales(w, r, p)
}

// key returns the principal of an API key; anything else is refused (the policy table should make that
// impossible, this keeps a wiring mistake from reading a business).
func keyPrincipal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindAPIKey || p.BusinessID == uuid.Nil {
		httpx.WriteProblem(w, r, integrations.ErrKeyInvalid)
		return p, false
	}
	return p, true
}

func hasScope(p auth.Principal, scope string) bool {
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

func nextCursor(c string) *string {
	if c == "" {
		return nil
	}
	return &c
}

func (h *publicAPIHandlers) products(w http.ResponseWriter, r *http.Request, params gen.GetPublicApiProductsParams) {
	if _, ok := keyPrincipal(w, r); !ok {
		return
	}
	page, err := h.catalog.ListProducts(r.Context(), catalog.ListFilter{Query: deref(params.Q), CategoryID: params.CategoryId,
		IncludeArchived: deref(params.IncludeArchived), Limit: deref(params.Limit), Cursor: deref(params.Cursor)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PublicProduct, 0, len(page.Items))
	for _, p := range page.Items {
		variants := make([]gen.PublicVariant, 0, len(p.Variants))
		for _, v := range p.Variants { // v.Cost is never copied: costs stay out of the public API
			variants = append(variants, gen.PublicVariant{Id: v.ID, Name: v.Name, IsDefault: v.IsDefault, Sku: v.SKU, Barcode: v.Barcode,
				Price: int64(v.Price), Archived: v.Archived})
		}
		items = append(items, gen.PublicProduct{Id: p.ID, Name: p.Name, CategoryId: p.CategoryID, Kind: gen.PublicProductKind(p.Kind),
			TrackStock: p.TrackStock, Variants: variants, Archived: p.Archived, UpdatedAt: p.UpdatedAt})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PublicProductPage{Items: items, NextCursor: nextCursor(page.NextCursor)})
}

func toPublicOrder(o reports.Order, withCustomer bool) gen.PublicOrder {
	out := gen.PublicOrder{Id: o.ID, Number: o.Number, OutletId: o.OutletID, Status: gen.PublicOrderStatus(o.Status), OrderType: o.OrderType,
		Total: o.Total, PaidTotal: o.PaidTotal, RefundedTotal: o.RefundedTotal, CreatedAt: o.CreatedAt, ClosedAt: o.ClosedAt}
	if withCustomer && o.CustomerID != nil {
		id, name := *o.CustomerID, o.CustomerName
		out.CustomerId, out.CustomerName = &id, &name
	}
	return out
}

func (h *publicAPIHandlers) orders(w http.ResponseWriter, r *http.Request, params gen.GetPublicApiOrdersParams) {
	p, ok := keyPrincipal(w, r)
	if !ok {
		return
	}
	q := reports.OrderQuery{Limit: deref(params.Limit)}
	if params.Status != nil {
		q.Status = string(*params.Status)
	}
	if params.From != nil {
		q.Range.From = params.From.Format(time.DateOnly)
	}
	if params.To != nil {
		q.Range.To = params.To.Format(time.DateOnly)
	}
	if params.OutletId != nil {
		q.Outlets = []uuid.UUID{*params.OutletId}
	}
	if c := deref(params.Cursor); c != "" {
		u, err := uuid.Parse(c)
		if err != nil {
			httpx.WriteProblem(w, r, integrations.ErrCursorBroken)
			return
		}
		q.After = &u
	}
	page, err := h.reports.ListOrders(r.Context(), p.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	withCustomer := hasScope(p, integrations.ScopeCustomersRead)
	items := make([]gen.PublicOrder, 0, len(page.Items))
	for _, o := range page.Items {
		items = append(items, toPublicOrder(o, withCustomer))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PublicOrderPage{Items: items, NextCursor: page.NextCursor})
}

func (h *publicAPIHandlers) order(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, ok := keyPrincipal(w, r)
	if !ok {
		return
	}
	d, err := h.reports.GetOrder(r.Context(), p.BusinessID, id, nil)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.PublicOrderDetail{Order: toPublicOrder(d.Order, hasScope(p, integrations.ScopeCustomersRead)),
		Subtotal: d.Subtotal, DiscountTotal: d.DiscountTotal, ServiceChargeTotal: d.ServiceChargeTotal, TaxTotal: d.TaxTotal, Rounding: d.Rounding,
		Lines: make([]gen.PublicOrderLine, 0, len(d.Lines)), Payments: make([]gen.PublicOrderPayment, 0, len(d.Payments)),
		Refunds: make([]gen.PublicOrderRefund, 0, len(d.Refunds))}
	for _, l := range d.Lines { // names of who voided or approved stay out
		out.Lines = append(out.Lines, gen.PublicOrderLine{Id: l.ID, ProductName: l.ProductName, VariantName: l.VariantName, Qty: l.Qty,
			UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, Gross: l.Gross, LineDiscount: l.LineDiscount, Net: l.Net, Status: l.Status})
	}
	for _, pay := range d.Payments {
		out.Payments = append(out.Payments, gen.PublicOrderPayment{Id: pay.ID, Method: pay.Method, Status: pay.Status, Amount: pay.Amount, CreatedAt: pay.CreatedAt})
	}
	for _, rf := range d.Refunds {
		out.Refunds = append(out.Refunds, gen.PublicOrderRefund{Id: rf.ID, Reason: rf.Reason, Total: rf.Total, CreatedAt: rf.CreatedAt})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (h *publicAPIHandlers) customerList(w http.ResponseWriter, r *http.Request, params gen.GetPublicApiCustomersParams) {
	p, ok := keyPrincipal(w, r)
	if !ok {
		return
	}
	page, err := h.customers.ListCustomers(r.Context(), p.BusinessID, customers.CustomerFilter{Query: deref(params.Q), Cursor: deref(params.Cursor), Limit: deref(params.Limit)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PublicCustomer, 0, len(page.Items))
	for _, c := range page.Items {
		items = append(items, gen.PublicCustomer{Id: c.ID, Name: c.Name, Phone: c.Phone, Note: c.Note, Outstanding: c.Outstanding,
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Archived: c.ArchivedAt != nil})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PublicCustomerPage{Items: items, NextCursor: nextCursor(page.NextCursor)})
}

func (h *publicAPIHandlers) stockLevels(w http.ResponseWriter, r *http.Request, params gen.GetPublicApiStockLevelsParams) {
	p, ok := keyPrincipal(w, r)
	if !ok {
		return
	}
	q := stock.LevelQuery{VariantID: params.VariantId, AlertsOnly: deref(params.LowOnly), Cursor: deref(params.Cursor), Limit: deref(params.Limit)}
	if params.OutletId != nil {
		q.Outlets = []uuid.UUID{*params.OutletId}
	}
	levels, cursor, err := h.stock.Levels(r.Context(), p.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PublicStockLevel, 0, len(levels))
	for _, l := range levels {
		items = append(items, gen.PublicStockLevel{VariantId: l.VariantID, ProductId: l.ProductID, ProductName: l.ProductName, VariantName: l.VariantName,
			Sku: l.SKU, OutletId: l.OutletID, OnHand: l.OnHand, MinStock: l.MinStock, Low: l.Low, Negative: l.Negative, UpdatedAt: l.UpdatedAt})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PublicStockPage{Items: items, NextCursor: nextCursor(cursor)})
}

func (h *publicAPIHandlers) dailySales(w http.ResponseWriter, r *http.Request, params gen.GetPublicApiReportsDailySalesParams) {
	p, ok := keyPrincipal(w, r)
	if !ok {
		return
	}
	from, to := params.From.Time, params.To.Time
	if to.Before(from) {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Tanggal akhir tidak boleh sebelum tanggal awal."))
		return
	}
	if days := int(to.Sub(from).Hours()/24) + 1; days > maxDailySalesDays {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Rentang paling banyak %d hari.", maxDailySalesDays))
		return
	}
	// ShowProfit stays false: gross profit never leaves through the public API.
	s, err := h.reports.SalesSummary(r.Context(), p.BusinessID, reports.SalesQuery{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	days := make([]gen.PublicDaySales, 0, len(s.Series))
	for _, d := range s.Series {
		t, perr := time.Parse(time.DateOnly, d.Date)
		if perr != nil {
			httpx.WriteProblem(w, r, apperr.ErrInternal.Wrap(perr))
			return
		}
		days = append(days, gen.PublicDaySales{Date: openapi_types.Date{Time: t}, NetSales: d.NetSales, OrderCount: int(d.OrderCount)})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PublicDailySales{From: params.From, To: params.To, Timezone: s.Timezone,
		GrossSales: s.GrossSales, Discounts: s.Discounts, Refunds: s.Refunds, NetSales: s.NetSales, Tax: s.Tax, ServiceCharge: s.ServiceCharge,
		TotalSales: s.TotalSales, OrderCount: int(s.OrderCount), Days: days})
}
