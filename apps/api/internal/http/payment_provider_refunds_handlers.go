package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
)

// GetPaymentsProviderRefunds lists the asks to a provider to give QRIS money back (CORE-38, payments.md section 5).
// Who may call is the route policy's (settings.manage).
func (a apiWithPitiAccounts) GetPaymentsProviderRefunds(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsProviderRefundsParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	src, ok := a.svc.(payments.ProviderRefunds)
	if !ok {
		httpx.WriteProblem(w, r, payments.ErrPitiOff)
		return
	}
	status := ""
	if params.Status != nil {
		status = string(*params.Status)
	}
	list, err := src.ProviderRefunds(r.Context(), p.BusinessID, status)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := make([]gen.ProviderRefund, 0, len(list.Data))
	for _, x := range list.Data {
		out = append(out, toGenProviderRefund(x))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"data": out, "needs_attention": list.NeedsAttention})
}

func toGenProviderRefund(x payments.ProviderRefund) gen.ProviderRefund {
	return gen.ProviderRefund{Id: x.ID, RefundId: x.RefundID, OrderId: x.OrderID, OrderNumber: x.OrderNumber, IntentId: x.IntentID, ProviderCode: x.ProviderCode, Amount: x.Amount,
		Status: gen.ProviderRefundStatus(x.Status), Attempt: x.Attempt, ProviderRefundRef: strOrNil(x.ProviderRefundRef), Attempts: x.Attempts,
		LastError: strOrNil(x.LastError), CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}
}

// PostPaymentsProviderRefundsIdRetry asks a provider again for a refund that needs the owner (CORE-38).
func (a apiWithPitiAccounts) PostPaymentsProviderRefundsIdRetry(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPaymentsProviderRefundsIdRetryParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	src, ok := a.svc.(payments.ProviderRefunds)
	if !ok {
		httpx.WriteProblem(w, r, payments.ErrPitiOff)
		return
	}
	out, err := src.RetryProviderRefund(r.Context(), p.BusinessID, id, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenProviderRefund(out))
}
