package http

import (
	"net/http"

	"github.com/google/uuid"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// paymentMethodsHandlers serves the admin list of payment methods (CORE-18). Who may call is the
// route policy's (settings.manage); validation, change_log and audit are the service's.
type paymentMethodsHandlers struct {
	svc payments.Methods
}

// apiWithPaymentMethods puts the payment method handlers over the rest of the API (see apiWithAuth).
type apiWithPaymentMethods struct {
	gen.ServerInterface
	*paymentMethodsHandlers
}

func (a apiWithPaymentMethods) GetPaymentMethods(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentMethodsParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	list, err := a.svc.List(r.Context(), p.BusinessID)
	a.writeList(w, r, list, err)
}

// GetPaymentMethodsNames lets readers of transactions, shifts and reports name a method code
// (report.view, report.view_own_shift or settings.manage): codes and names only, no order or ids.
func (a apiWithPaymentMethods) GetPaymentMethodsNames(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentMethodsNamesParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	list, err := a.svc.List(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PaymentMethodName, 0, len(list))
	for _, m := range list {
		items = append(items, gen.PaymentMethodName{Code: m.Code, Name: m.Name, Kind: gen.PaymentMethodNameKind(m.Kind), Enabled: m.Enabled})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithPaymentMethods) PostPaymentMethods(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentMethodsParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentMethodsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.Create(r.Context(), p.BusinessID, in.Name, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenMethod(m))
}

func (a apiWithPaymentMethods) PutPaymentMethodsOrder(w http.ResponseWriter, r *http.Request, _ gen.PutPaymentMethodsOrderParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PutPaymentMethodsOrderJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	list, err := a.svc.Reorder(r.Context(), p.BusinessID, in.Codes, paymentsActor(p))
	a.writeList(w, r, list, err)
}

func (a apiWithPaymentMethods) PatchPaymentMethodsMethodCode(w http.ResponseWriter, r *http.Request, code string, _ gen.PatchPaymentMethodsMethodCodeParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PatchPaymentMethodsMethodCodeJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.Update(r.Context(), p.BusinessID, code, payments.MethodPatch{Name: in.Name, Enabled: in.Enabled}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenMethod(m))
}

func (h *paymentMethodsHandlers) principal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (h *paymentMethodsHandlers) writeList(w http.ResponseWriter, r *http.Request, list []payments.Method, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PaymentMethod, 0, len(list))
	for _, m := range list {
		items = append(items, toGenMethod(m))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func paymentsActor(p auth.Principal) payments.Actor {
	return payments.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}

func toGenMethod(m payments.Method) gen.PaymentMethod {
	return gen.PaymentMethod{Id: m.ID, Code: m.Code, Name: m.Name, Kind: gen.PaymentMethodKind(m.Kind), Enabled: m.Enabled, Sort: int(m.Sort)}
}
