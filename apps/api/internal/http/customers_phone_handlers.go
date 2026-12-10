package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	customers "pos/api/internal/core/customers/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// PostCustomersCustomerIdPhoneTake moves the number of another customer to this one in one
// transaction (CORE-30 phone conflict, "pindahkan nomor").
func (a apiWithCustomers) PostCustomersCustomerIdPhoneTake(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostCustomersCustomerIdPhoneTakeParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	taker, can := a.svc.(customers.PhoneTaker)
	if !can {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
		return
	}
	var in gen.PostCustomersCustomerIdPhoneTakeJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := taker.TakePhone(r.Context(), biz, id, in.FromCustomerId, by)
	a.write(w, r, http.StatusOK, toCustomerJSON(c), err)
}
