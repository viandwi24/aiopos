package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	pricetypes "pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// priceTypesHandlers serves the admin side of the module retail.price_types (PAR-07). Who may call is the route
// policy's (catalog.manage for types and prices, customer.manage for a customer's type); the module being on is
// the service's (409 module_not_active).
type priceTypesHandlers struct {
	svc pricetypes.Service
}

// apiWithPriceTypes puts the price-type handlers over the rest of the API (see apiWithAuth).
type apiWithPriceTypes struct {
	gen.ServerInterface
	*priceTypesHandlers
}

func (h *priceTypesHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, pricetypes.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, pricetypes.Actor{}, false
	}
	return p.BusinessID, pricetypes.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

func (h *priceTypesHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func priceTypeView(t pricetypes.Type) gen.PriceType {
	return gen.PriceType{Id: t.ID, Name: t.Name, Sort: int(t.Sort), CustomerCount: t.CustomerCount, PriceCount: t.PriceCount}
}

func priceTypeCustomerView(c pricetypes.CustomerType) gen.PriceTypeCustomer {
	out := gen.PriceTypeCustomer{CustomerId: c.CustomerID}
	if c.TypeID != nil {
		id := *c.TypeID
		out.TypeId = &id
	}
	return out
}

func (a apiWithPriceTypes) GetPriceTypes(w http.ResponseWriter, r *http.Request, _ gen.GetPriceTypesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	ts, err := a.svc.ListTypes(r.Context(), biz)
	items := make([]gen.PriceType, 0, len(ts))
	for _, t := range ts {
		items = append(items, priceTypeView(t))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithPriceTypes) PostPriceTypes(w http.ResponseWriter, r *http.Request, _ gen.PostPriceTypesParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PriceTypeCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	t, err := a.svc.CreateType(r.Context(), biz, in.Id, pricetypes.TypeInput{Name: in.Name, Sort: int32(deref(in.Sort))}, by)
	a.reply(w, r, http.StatusCreated, priceTypeView(t), err)
}

func (a apiWithPriceTypes) PatchPriceTypesTypeId(w http.ResponseWriter, r *http.Request, typeID openapi_types.UUID, _ gen.PatchPriceTypesTypeIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PriceTypeInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	t, err := a.svc.UpdateType(r.Context(), biz, typeID, pricetypes.TypeInput{
		Name: in.Name, Sort: int32(deref(in.Sort)), Archived: deref(in.Archived),
	}, by)
	a.reply(w, r, http.StatusOK, priceTypeView(t), err)
}

func (a apiWithPriceTypes) GetPriceTypesPrices(w http.ResponseWriter, r *http.Request, p gen.GetPriceTypesPricesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	m, err := a.svc.Matrix(r.Context(), biz, pricetypes.MatrixQuery{Query: deref(p.Query), Limit: deref(p.Limit), Offset: deref(p.Offset)})
	out := gen.PriceMatrix{HasMore: m.HasMore, Types: make([]gen.PriceType, 0, len(m.Types)), Items: make([]gen.PriceMatrixItem, 0, len(m.Items))}
	for _, t := range m.Types {
		out.Types = append(out.Types, priceTypeView(t))
	}
	for _, it := range m.Items {
		row := gen.PriceMatrixItem{
			VariantId: it.VariantID, ProductName: it.ProductName, VariantName: it.VariantName, Sku: it.SKU, Barcode: it.Barcode,
			BasePrice: it.BasePrice, Prices: make([]gen.PriceMatrixPrice, 0, len(it.Prices)),
		}
		for _, p := range it.Prices {
			row.Prices = append(row.Prices, gen.PriceMatrixPrice{TypeId: p.TypeID, Price: p.Price})
		}
		out.Items = append(out.Items, row)
	}
	a.reply(w, r, http.StatusOK, out, err)
}

func (a apiWithPriceTypes) PutPriceTypesPrices(w http.ResponseWriter, r *http.Request, _ gen.PutPriceTypesPricesParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PriceTypePriceSet
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	err := a.svc.SetPrice(r.Context(), biz, in.TypeId, in.VariantId, in.Price, by)
	a.reply(w, r, http.StatusOK, in, err)
}

func (a apiWithPriceTypes) GetPriceTypesPricesExport(w http.ResponseWriter, r *http.Request, p gen.GetPriceTypesPricesExportParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	f, err := a.svc.ExportPrices(r.Context(), biz, string(deref(p.Format)), by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

// importRequest reads the multipart upload shared by both imports.
func (a apiWithPriceTypes) importRequest(w http.ResponseWriter, r *http.Request) (pricetypes.ImportRequest, bool) {
	if err := r.ParseMultipartForm(MaxBodyBytes); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return pricetypes.ImportRequest{}, false
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file."))
		return pricetypes.ImportRequest{}, false
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih berkas .xlsx atau .csv."))
		return pricetypes.ImportRequest{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBodyBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return pricetypes.ImportRequest{}, false
	}
	if len(data) > MaxBodyBytes {
		httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
		return pricetypes.ImportRequest{}, false
	}
	in := pricetypes.ImportRequest{FileName: hdr.Filename, Data: data}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return pricetypes.ImportRequest{}, false
		}
		in.DryRun = b
	}
	return in, true
}

func priceTypeImportView(res pricetypes.ImportResult) gen.PriceTypeImportResult {
	out := gen.PriceTypeImportResult{
		DryRun: res.DryRun, Committed: res.Committed, TotalRows: res.TotalRows, Changed: res.Changed, Unchanged: res.Unchanged,
		Errors: make([]gen.PriceTypeImportError, 0, len(res.Errors)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.PriceTypeImportError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	return out
}

func (a apiWithPriceTypes) PostPriceTypesPricesImports(w http.ResponseWriter, r *http.Request, _ gen.PostPriceTypesPricesImportsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	in, ok := a.importRequest(w, r)
	if !ok {
		return
	}
	res, err := a.svc.ImportPrices(r.Context(), biz, in, by)
	a.reply(w, r, http.StatusOK, priceTypeImportView(res), err)
}

func (a apiWithPriceTypes) PostPriceTypesCustomersImports(w http.ResponseWriter, r *http.Request, _ gen.PostPriceTypesCustomersImportsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	in, ok := a.importRequest(w, r)
	if !ok {
		return
	}
	res, err := a.svc.ImportCustomerTypes(r.Context(), biz, in, by)
	a.reply(w, r, http.StatusOK, priceTypeImportView(res), err)
}

func (a apiWithPriceTypes) GetPriceTypesCustomerTypes(w http.ResponseWriter, r *http.Request, p gen.GetPriceTypesCustomerTypesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var ids []uuid.UUID
	for _, part := range strings.Split(p.Ids, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := uuid.Parse(part)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("ids", "invalid", "ids berisi id pelanggan dipisah koma."))
			return
		}
		ids = append(ids, id)
	}
	cs, err := a.svc.CustomerTypes(r.Context(), biz, ids)
	items := make([]gen.PriceTypeCustomer, 0, len(cs))
	for _, c := range cs {
		items = append(items, priceTypeCustomerView(c))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithPriceTypes) PutPriceTypesCustomersCustomerId(w http.ResponseWriter, r *http.Request, customerID openapi_types.UUID, _ gen.PutPriceTypesCustomersCustomerIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PutPriceTypesCustomersCustomerIdJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var typeID *uuid.UUID
	if in.TypeId != nil {
		id := uuid.UUID(*in.TypeId)
		typeID = &id
	}
	c, err := a.svc.SetCustomerType(r.Context(), biz, customerID, typeID, by)
	a.reply(w, r, http.StatusOK, priceTypeCustomerView(c), err)
}
