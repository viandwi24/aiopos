package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	customers "pos/api/internal/core/customers/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// PutCustomersCustomerIdAddress sets the address printed under the customer name (PAR-19).
func (a apiWithCustomers) PutCustomersCustomerIdAddress(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutCustomersCustomerIdAddressParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	setter, can := a.svc.(customers.AddressSetter)
	if !can {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
		return
	}
	var in gen.PutCustomersCustomerIdAddressJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := setter.SetAddress(r.Context(), biz, id, in.Address, by)
	a.write(w, r, http.StatusOK, toCustomerJSON(c), err)
}

// PostCustomersCustomerIdMemberCard issues (or replaces) the member card of a customer (PAR-23).
func (a apiWithCustomers) PostCustomersCustomerIdMemberCard(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostCustomersCustomerIdMemberCardParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	cards, can := a.svc.(customers.MemberCards)
	if !can {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
		return
	}
	c, err := cards.IssueMemberCard(r.Context(), biz, id, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	a.write(w, r, http.StatusOK, gen.MemberCard{
		CustomerId: c.CustomerID, Name: c.Name, Token: c.Token, QrText: c.QRText, IssuedAt: c.IssuedAt,
	}, nil)
}
