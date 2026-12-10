package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	imei "pos/api/internal/modules/imei/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// imeiHandlers serves the admin side of the module retail.imei (PAR-20). Who may call is the route policy's
// (imei.manage); the module being on is the service's (409 module_not_active).
type imeiHandlers struct {
	svc imei.Service
}

// apiWithImei puts the imei handlers over the rest of the API (see apiWithAuth).
type apiWithImei struct {
	gen.ServerInterface
	*imeiHandlers
}

func (h *imeiHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, imei.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, imei.Actor{}, false
	}
	return p.BusinessID, imei.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

// scope checks every outlet the request names against the member's scope (403 outlet_out_of_scope) and returns the
// member's outlets (nil: all), the same rule as stockCaller.
func (h *imeiHandlers) scope(w http.ResponseWriter, r *http.Request, named ...uuid.UUID) ([]uuid.UUID, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return nil, false
	}
	for _, id := range named {
		if _, err := p.Scope.Filter(&id); err != nil {
			httpx.WriteProblem(w, r, err)
			return nil, false
		}
	}
	outlets, _ := p.Scope.Filter(nil)
	return outlets, true
}

func (h *imeiHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func imeiVariantView(v imei.VariantSummary) gen.ImeiVariantSummary {
	return gen.ImeiVariantSummary{
		VariantId: v.VariantID, ProductId: v.ProductID, ProductName: v.ProductName, VariantName: v.VariantName, Sku: v.SKU,
		Kind: gen.ImeiVariantSummaryKind(v.Kind), InStock: int(v.InStock), Returned: int(v.Returned), Sold: int(v.Sold),
	}
}

func imeiUnitView(u imei.Unit) gen.ImeiUnit {
	out := gen.ImeiUnit{
		Id: u.ID, VariantId: u.VariantID, ProductName: u.ProductName, VariantName: u.VariantName, Serial: u.Serial,
		Status: gen.ImeiUnitStatus(u.Status), OutletId: u.OutletID, Reference: u.Reference, SoldAt: u.SoldAt, CreatedAt: u.CreatedAt,
	}
	if u.SoldOrderID != nil {
		id := openapi_types.UUID(*u.SoldOrderID)
		out.SoldOrderId = &id
	}
	return out
}

func imeiHistoryView(h imei.UnitHistory) gen.ImeiUnitHistory {
	out := gen.ImeiUnitHistory{Unit: imeiUnitView(h.Unit), Events: make([]gen.ImeiEvent, 0, len(h.Events))}
	for _, e := range h.Events {
		ev := gen.ImeiEvent{Id: e.ID, Event: gen.ImeiEventEvent(e.Event), Note: e.Note, CreatedAt: e.CreatedAt,
			FromOutletId: uuidPtrOf(e.FromOutlet), TransferId: uuidPtrOf(e.TransferID)}
		ev.OrderId, ev.OrderLineId, ev.RefundId, ev.OutletId = uuidPtrOf(e.OrderID), uuidPtrOf(e.OrderLineID), uuidPtrOf(e.RefundID), uuidPtrOf(e.OutletID)
		out.Events = append(out.Events, ev)
	}
	return out
}

func uuidPtrOf(u *uuid.UUID) *openapi_types.UUID {
	if u == nil {
		return nil
	}
	id := openapi_types.UUID(*u)
	return &id
}

func (a apiWithImei) GetImeiVariants(w http.ResponseWriter, r *http.Request, _ gen.GetImeiVariantsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rows, err := a.svc.Variants(r.Context(), biz)
	items := make([]gen.ImeiVariantSummary, 0, len(rows))
	for _, v := range rows {
		items = append(items, imeiVariantView(v))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithImei) PutImeiVariantsVariantId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutImeiVariantsVariantIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.ImeiVariantInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, err := a.svc.SetVariant(r.Context(), biz, id, string(in.Kind), by)
	a.reply(w, r, http.StatusOK, imeiVariantView(v), err)
}

func (a apiWithImei) DeleteImeiVariantsVariantId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.DeleteImeiVariantsVariantIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := a.svc.RemoveVariant(r.Context(), biz, id, by); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithImei) GetImeiUnits(w http.ResponseWriter, r *http.Request, p gen.GetImeiUnitsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	f := imei.ListFilter{Limit: 50}
	if p.VariantId != nil {
		f.VariantID = *p.VariantId
	}
	if p.Status != nil {
		f.Status = string(*p.Status)
	}
	if p.Q != nil {
		f.Query = *p.Q
	}
	if p.Before != nil {
		f.Before = *p.Before
	}
	if p.Limit != nil {
		f.Limit = *p.Limit
	}
	rows, err := a.svc.Units(r.Context(), biz, f)
	items := make([]gen.ImeiUnit, 0, len(rows))
	for _, u := range rows {
		items = append(items, imeiUnitView(u))
	}
	out := gen.ImeiUnitList{Items: items}
	if err == nil && len(rows) == f.Limit && len(rows) > 0 {
		last := openapi_types.UUID(rows[len(rows)-1].ID)
		out.NextBefore = &last
	}
	a.reply(w, r, http.StatusOK, out, err)
}

func (a apiWithImei) PostImeiUnits(w http.ResponseWriter, r *http.Request, _ gen.PostImeiUnitsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.ImeiReceiveInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	recv := imei.Receive{VariantID: in.VariantId, OutletID: in.OutletId}
	if in.Reference != nil {
		recv.Reference = *in.Reference
	}
	for _, it := range in.Items {
		recv.Items = append(recv.Items, imei.ReceiveItem{ID: it.Id, Serial: it.Serial})
	}
	res, err := a.svc.Receive(r.Context(), biz, recv, by)
	out := gen.ImeiReceiveResult{Created: res.Created, Rejected: make([]gen.ImeiReceiveRejected, 0, len(res.Rejected))}
	for _, x := range res.Rejected {
		out.Rejected = append(out.Rejected, gen.ImeiReceiveRejected{Serial: x.Serial, Code: gen.ImeiReceiveRejectedCode(x.Code)})
	}
	a.reply(w, r, http.StatusOK, out, err)
}

func (a apiWithImei) GetImeiUnitsUnitId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetImeiUnitsUnitIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	h, err := a.svc.History(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, imeiHistoryView(h), err)
}

func (a apiWithImei) PostImeiUnitsUnitIdActions(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostImeiUnitsUnitIdActionsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.ImeiUnitAction
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	note := ""
	if in.Note != nil {
		note = *in.Note
	}
	h, err := a.svc.Act(r.Context(), biz, id, string(in.Action), note, by)
	a.reply(w, r, http.StatusOK, imeiHistoryView(h), err)
}

func (a apiWithImei) GetImeiGap(w http.ResponseWriter, r *http.Request, p gen.GetImeiGapParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	outlets, ok := a.scope(w, r)
	if !ok {
		return
	}
	rows, err := a.svc.Gap(r.Context(), biz, p.OnlyGap != nil && *p.OnlyGap, outlets)
	items := make([]gen.ImeiGapRow, 0, len(rows))
	for _, g := range rows {
		items = append(items, gen.ImeiGapRow{
			VariantId: g.VariantID, ProductName: g.ProductName, VariantName: g.VariantName, Sku: g.SKU, OutletId: g.OutletID,
			OutletName: g.OutletName, TrackStock: g.TrackStock, CoreQty: g.CoreQty, InStock: int(g.InStock),
			Returned: int(g.Returned), Gap: g.Gap,
		})
	}
	a.reply(w, r, http.StatusOK, gen.ImeiGapList{Items: items}, err)
}

func (a apiWithImei) PostImeiImports(w http.ResponseWriter, r *http.Request, _ gen.PostImeiImportsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(MaxBodyBytes); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih berkas .xlsx atau .csv."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBodyBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if len(data) > MaxBodyBytes {
		httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
		return
	}
	in := imei.ImportRequest{Data: data, Reference: r.FormValue("reference")}
	if in.OutletID, err = uuid.Parse(r.FormValue("outlet_id")); err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("outlet_id", "invalid", "Pilih outlet."))
		return
	}
	if v := r.FormValue("variant_id"); v != "" {
		if in.VariantID, err = uuid.Parse(v); err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("variant_id", "invalid", "Pilih barang."))
			return
		}
	}
	if v := r.FormValue("dry_run"); v != "" {
		if in.DryRun, err = strconv.ParseBool(v); err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
	}
	if _, ok := a.scope(w, r, in.OutletID); !ok {
		return
	}
	res, err := a.svc.Import(r.Context(), biz, in, by)
	out := gen.ImeiImportResult{
		DryRun: res.DryRun, Committed: res.Committed, TotalRows: res.TotalRows, ValidRows: res.ValidRows, Created: res.Created,
		Rows: make([]gen.ImeiImportRow, 0, len(res.Rows)),
	}
	for _, row := range res.Rows {
		ir := gen.ImeiImportRow{Row: row.Row, Serial: row.Serial, Status: gen.ImeiImportRowStatus(row.Status)}
		if row.SKU != "" {
			sku := row.SKU
			ir.Sku = &sku
		}
		if row.Message != "" {
			msg := row.Message
			ir.Message = &msg
		}
		out.Rows = append(out.Rows, ir)
	}
	a.reply(w, r, http.StatusOK, out, err)
}

func (a apiWithImei) GetImeiImportsTemplate(w http.ResponseWriter, r *http.Request, p gen.GetImeiImportsTemplateParams) {
	if _, _, ok := a.actor(w, r); !ok {
		return
	}
	format := ""
	if p.Format != nil {
		format = string(*p.Format)
	}
	data, ctype, name, err := a.svc.ImportTemplate(format)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a apiWithImei) PostImeiTransfers(w http.ResponseWriter, r *http.Request, _ gen.PostImeiTransfersParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.ImeiTransferInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	req := imei.TransferInput{ID: in.Id, FromOutletID: in.FromOutletId, ToOutletID: in.ToOutletId}
	if in.Note != nil {
		req.Note = *in.Note
	}
	for _, id := range in.UnitIds {
		req.UnitIDs = append(req.UnitIDs, id)
	}
	outlets, ok := a.scope(w, r, in.FromOutletId, in.ToOutletId)
	if !ok {
		return
	}
	res, err := a.svc.Transfer(r.Context(), biz, req, outlets, by)
	a.reply(w, r, http.StatusOK, gen.ImeiTransferResult{
		Id: res.ID, Moved: res.Moved, AlreadyMoved: res.AlreadyMoved, StockTransferNumber: res.StockTransferNumber,
	}, err)
}

func (a apiWithImei) PostImeiTransfersTransferIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostImeiTransfersTransferIdCancelParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	outlets, ok := a.scope(w, r)
	if !ok {
		return
	}
	res, err := a.svc.CancelTransfer(r.Context(), biz, id, outlets, by)
	a.reply(w, r, http.StatusOK, map[string]any{"id": res.ID, "returned": res.Returned, "left": res.Left}, err)
}
