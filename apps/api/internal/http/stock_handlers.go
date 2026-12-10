package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	stock "pos/api/internal/core/stock/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// stockHandlers serves the stock admin (CORE-28, CORE-29). Who may call is the route policy's;
// outlet scope is applied here, everything else is the service's.
type stockHandlers struct {
	svc stock.Service
}

// apiWithStock puts the stock handlers over the rest of the API (see apiWithAuth).
type apiWithStock struct {
	gen.ServerInterface
	*stockHandlers
}

// stockCaller returns the signed-in member and the outlets of the request: the one asked for (403
// outlet_out_of_scope when out of scope), else every outlet in scope (nil: all).
func stockCaller(w http.ResponseWriter, r *http.Request, outlet *openapi_types.UUID) (auth.Principal, []uuid.UUID, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, nil, false
	}
	var asked *uuid.UUID
	if outlet != nil {
		id := uuid.UUID(*outlet)
		asked = &id
	}
	outlets, err := p.Scope.Filter(asked)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return p, nil, false
	}
	return p, outlets, true
}

func stockActor(p auth.Principal) stock.Actor {
	return stock.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}

func stockUUID(id *openapi_types.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := uuid.UUID(*id)
	return &v
}

func stockStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func stockInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

func stockNext(c string) *string {
	if c == "" {
		return nil
	}
	return &c
}

func stockOpt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func writeStock(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func (a apiWithStock) GetStockLevels(w http.ResponseWriter, r *http.Request, p gen.GetStockLevelsParams) {
	_, outlets, ok := stockCaller(w, r, p.OutletId)
	if !ok {
		return
	}
	list, next, err := a.svc.Levels(r.Context(), stockBusiness(r), stock.LevelQuery{
		Outlets: outlets, VariantID: stockUUID(p.VariantId), CategoryID: stockUUID(p.CategoryId), Search: stockStr(p.Q), AlertsOnly: p.AlertsOnly != nil && *p.AlertsOnly,
		Cursor: stockStr(p.Cursor), Limit: stockInt(p.Limit),
	})
	items := make([]gen.StockLevel, 0, len(list))
	for _, l := range list {
		items = append(items, gen.StockLevel{
			VariantId: l.VariantID, ProductId: l.ProductID, CategoryId: l.CategoryID, ProductName: l.ProductName, VariantName: l.VariantName, Sku: l.SKU,
			OutletId: l.OutletID, OutletName: l.OutletName, OnHand: l.OnHand, MinStock: l.MinStock, Low: l.Low, Negative: l.Negative,
			UpdatedAt: l.UpdatedAt,
		})
	}
	writeStock(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": stockNext(next)}, err)
}

func (a apiWithStock) GetStockMovements(w http.ResponseWriter, r *http.Request, p gen.GetStockMovementsParams) {
	_, outlets, ok := stockCaller(w, r, p.OutletId)
	if !ok {
		return
	}
	reason := ""
	if p.Reason != nil {
		reason = string(*p.Reason)
	}
	list, next, err := a.svc.Movements(r.Context(), stockBusiness(r), stock.MovementQuery{
		Outlets: outlets, VariantID: stockUUID(p.VariantId), Reason: reason, Search: stockStr(p.Q), Cursor: stockStr(p.Cursor), Limit: stockInt(p.Limit),
	})
	items := make([]gen.StockMovement, 0, len(list))
	for _, m := range list {
		items = append(items, toGenMovement(m))
	}
	writeStock(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": stockNext(next)}, err)
}

func toGenMovement(m stock.Movement) gen.StockMovement {
	out := gen.StockMovement{
		Id: m.ID, OutletId: m.OutletID, OutletName: m.OutletName, VariantId: m.VariantID, ProductName: m.ProductName,
		VariantName: m.VariantName, Sku: m.SKU, QtyDelta: m.QtyDelta, Reason: gen.StockReason(m.Reason),
		RefType: stockOpt(m.RefType), RefId: m.RefID, RefLineId: m.RefLineID, RefNumber: stockOpt(m.RefNumber), Note: stockOpt(m.Note),
		ActorId: m.ActorID, ActorName: stockOpt(m.ActorName), DeviceId: m.DeviceID, DeviceName: stockOpt(m.DeviceName),
		CreatedAt: m.CreatedAt, RecordedAt: m.RecordedAt,
	}
	if m.AdjustReason != "" {
		ar := gen.StockMovementAdjustReason(m.AdjustReason)
		out.AdjustReason = &ar
	}
	return out
}

func (a apiWithStock) PostStockAdjustments(w http.ResponseWriter, r *http.Request, _ gen.PostStockAdjustmentsParams) {
	var in gen.PostStockAdjustmentsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlet := in.OutletId
	p, _, ok := stockCaller(w, r, &outlet)
	if !ok {
		return
	}
	m, err := a.svc.Adjust(r.Context(), p.BusinessID, stock.Adjustment{
		ID: in.Id, OutletID: in.OutletId, VariantID: in.VariantId, QtyDelta: in.QtyDelta, Reason: string(in.Reason), Note: stockStr(in.Note),
	}, stockActor(p))
	writeStock(w, r, http.StatusCreated, toGenMovement(m), err)
}

func (a apiWithStock) PutStockVariantsVariantIdMinStock(w http.ResponseWriter, r *http.Request, variantID openapi_types.UUID, _ gen.PutStockVariantsVariantIdMinStockParams) {
	p, _, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	var in gen.PutStockVariantsVariantIdMinStockJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, err := a.svc.SetMinStock(r.Context(), p.BusinessID, variantID, in.MinStock, stockActor(p))
	writeStock(w, r, http.StatusOK, map[string]any{"variant_id": variantID, "min_stock": v}, err)
}

func toGenCount(c stock.Count) gen.StockCount {
	lines := make([]gen.StockCountLine, 0, len(c.Lines))
	for _, l := range c.Lines {
		lines = append(lines, gen.StockCountLine{
			VariantId: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName, Sku: l.SKU, CountedQty: l.CountedQty,
			SystemQty: l.SystemQty, Difference: l.Difference, CountedBy: l.CountedBy, CountedByName: l.CountedByName, UpdatedAt: l.UpdatedAt,
		})
	}
	return gen.StockCount{
		Id: c.ID, OutletId: c.OutletID, OutletName: c.OutletName, Status: gen.StockCountStatus(c.Status), StartedAt: c.StartedAt,
		ClosedAt: c.ClosedAt, Note: c.Note, CreatedBy: c.CreatedBy, CreatedByName: c.CreatedByName, ClosedBy: c.ClosedBy,
		ClosedByName: c.ClosedByName, LineCount: c.LineCount, Lines: lines,
	}
}

func (a apiWithStock) GetStockCounts(w http.ResponseWriter, r *http.Request, p gen.GetStockCountsParams) {
	_, outlets, ok := stockCaller(w, r, p.OutletId)
	if !ok {
		return
	}
	status := ""
	if p.Status != nil {
		status = string(*p.Status)
	}
	list, next, err := a.svc.Counts(r.Context(), stockBusiness(r), outlets, status, stockStr(p.Cursor), stockInt(p.Limit))
	items := make([]gen.StockCount, 0, len(list))
	for _, c := range list {
		items = append(items, toGenCount(c))
	}
	writeStock(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": stockNext(next)}, err)
}

func (a apiWithStock) PostStockCounts(w http.ResponseWriter, r *http.Request, _ gen.PostStockCountsParams) {
	var in gen.PostStockCountsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlet := in.OutletId
	p, _, ok := stockCaller(w, r, &outlet)
	if !ok {
		return
	}
	c, err := a.svc.StartCount(r.Context(), p.BusinessID, in.Id, in.OutletId, stockStr(in.Note), stockActor(p))
	writeStock(w, r, http.StatusCreated, toGenCount(c), err)
}

func (a apiWithStock) GetStockCountsCountId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetStockCountsCountIdParams) {
	p, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	c, err := a.svc.Count(r.Context(), p.BusinessID, id, outlets)
	writeStock(w, r, http.StatusOK, toGenCount(c), err)
}

func (a apiWithStock) PutStockCountsCountIdLines(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutStockCountsCountIdLinesParams) {
	p, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	var in gen.PutStockCountsCountIdLinesJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	lines := make([]stock.CountLineInput, 0, len(in.Lines))
	for _, l := range in.Lines {
		lines = append(lines, stock.CountLineInput{VariantID: l.VariantId, CountedQty: l.CountedQty})
	}
	c, err := a.svc.SetCountLines(r.Context(), p.BusinessID, id, lines, outlets, stockActor(p))
	writeStock(w, r, http.StatusOK, toGenCount(c), err)
}

func (a apiWithStock) PostStockCountsCountIdFinish(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockCountsCountIdFinishParams) {
	p, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	c, err := a.svc.FinishCount(r.Context(), p.BusinessID, id, outlets, stockActor(p))
	writeStock(w, r, http.StatusOK, toGenCount(c), err)
}

func (a apiWithStock) PostStockCountsCountIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockCountsCountIdCancelParams) {
	p, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	c, err := a.svc.CancelCount(r.Context(), p.BusinessID, id, outlets, stockActor(p))
	writeStock(w, r, http.StatusOK, toGenCount(c), err)
}

// businessOf is the business of the signed-in caller (set by the auth middleware).
func stockBusiness(r *http.Request) uuid.UUID {
	p, _ := auth.PrincipalFrom(r.Context())
	return p.BusinessID
}
