package http

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	purchasing "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// purchasingHandlers serves the module inventory.purchasing (docs/specs/modules/inventory-purchasing.md).
// Who may call is the route policy's (purchasing.manage); the service refuses everything while the
// module is off and applies the outlet scope of the caller.
type purchasingHandlers struct {
	svc purchasing.Service
}

// apiWithPurchasing puts the purchasing handlers over the rest of the API (see apiWithAuth).
type apiWithPurchasing struct {
	gen.ServerInterface
	*purchasingHandlers
}

// purchasingCaller returns the member and the outlets in the scope (nil: all).
func purchasingCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, []uuid.UUID, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, nil, false
	}
	outlets, err := p.Scope.Filter(nil)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return p, nil, false
	}
	return p, outlets, true
}

func purchasingWrite(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, v)
}

func purchasingActor(p auth.Principal) purchasing.Actor {
	return purchasing.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}

func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optDate(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func purchasingDate(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func toGenSupplier(s purchasing.Supplier) gen.PurchasingSupplier {
	return gen.PurchasingSupplier{
		Id: s.ID, Name: s.Name, Contact: optText(s.Contact), Phone: optText(s.Phone), Address: optText(s.Address),
		Note: optText(s.Note), TermDays: s.TermDays, Archived: s.Archived, Outstanding: s.Outstanding, Overdue: s.Overdue,
		UpdatedAt: s.UpdatedAt,
	}
}

func (a apiWithPurchasing) GetPurchasingSuppliers(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingSuppliersParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	items, err := a.svc.Suppliers(r.Context(), p.BusinessID, q.IncludeArchived != nil && *q.IncludeArchived)
	out := make([]gen.PurchasingSupplier, 0, len(items))
	for _, s := range items {
		out = append(out, toGenSupplier(s))
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) PostPurchasingSuppliers(w http.ResponseWriter, r *http.Request, _ gen.PostPurchasingSuppliersParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingSuppliersJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.CreateSupplier(r.Context(), p.BusinessID, purchasing.NewSupplier{
		ID: in.Id, Name: in.Name, Contact: stockStr(in.Contact), Phone: stockStr(in.Phone), Address: stockStr(in.Address),
		Note: stockStr(in.Note), TermDays: stockInt(in.TermDays),
	})
	purchasingWrite(w, r, http.StatusCreated, toGenSupplier(s), err)
}

func (a apiWithPurchasing) PatchPurchasingSuppliersSupplierId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchPurchasingSuppliersSupplierIdParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PatchPurchasingSuppliersSupplierIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.UpdateSupplier(r.Context(), p.BusinessID, id, purchasing.SupplierPatch{
		Name: in.Name, Contact: in.Contact, Phone: in.Phone, Address: in.Address, Note: in.Note, TermDays: in.TermDays, Archived: in.Archived,
	})
	purchasingWrite(w, r, http.StatusOK, toGenSupplier(s), err)
}

func (a apiWithPurchasing) GetPurchasingPayablesSummary(w http.ResponseWriter, r *http.Request, _ gen.GetPurchasingPayablesSummaryParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.Summary(r.Context(), p.BusinessID, outlets)
	out := gen.PurchasingSummary{
		Outstanding: s.Outstanding, OpenCount: s.OpenCount, Overdue: s.Overdue, OverdueCount: s.OverdueCount,
		DueSoon: s.DueSoon, DueSoonCount: s.DueSoonCount,
	}
	out.Aging.Current, out.Aging.Days130, out.Aging.Days3160, out.Aging.Days6190, out.Aging.Over90 =
		s.Aging.Current, s.Aging.Days1To30, s.Aging.Days31To60, s.Aging.Days61To90, s.Aging.Over90
	purchasingWrite(w, r, http.StatusOK, out, err)
}
