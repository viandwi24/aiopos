package http

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	online "pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// onlineOrdersHandlers serves the module sales.online_orders (MOD-06): channels, prices and the report for
// the admin, and the provider's signed webhook. Who may call is the route policy's; the module switch and the
// provider's signature are the service's.
type onlineOrdersHandlers struct {
	svc            online.Service
	webhookLimit   *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// apiWithOnlineOrders puts the handlers over the rest of the API (see apiWithAuth).
type apiWithOnlineOrders struct {
	gen.ServerInterface
	*onlineOrdersHandlers
}

type onlineChannelJSON struct {
	ID                  uuid.UUID  `json:"id"`
	Name                string     `json:"name"`
	CommissionBP        int        `json:"commission_bp"`
	PaymentMethodCode   *string    `json:"payment_method_code"`
	ProviderCode        *string    `json:"provider_code"`
	ProviderStoreRef    *string    `json:"provider_store_ref"`
	ProviderConnectCode *string    `json:"provider_connect_code"`
	InboundOutletID     *uuid.UUID `json:"inbound_outlet_id"`
	Sort                int        `json:"sort"`
	Archived            bool       `json:"archived"`
	PriceCount          int        `json:"price_count"`
}

func toOnlineChannelJSON(c online.Channel) onlineChannelJSON {
	return onlineChannelJSON{
		ID: c.ID, Name: c.Name, CommissionBP: c.CommissionBP, PaymentMethodCode: c.PaymentMethodCode,
		ProviderCode: c.ProviderCode, ProviderStoreRef: c.ProviderStoreRef, ProviderConnectCode: c.ProviderConnectCode, InboundOutletID: c.InboundOutletID,
		Sort: c.Sort, Archived: c.Archived, PriceCount: c.PriceCount,
	}
}

func onlineChannelList(list []online.Channel) map[string]any {
	out := make([]onlineChannelJSON, 0, len(list))
	for _, c := range list {
		out = append(out, toOnlineChannelJSON(c))
	}
	return map[string]any{"channels": out}
}

func (h *onlineOrdersHandlers) caller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	return memberPrincipal(w, r)
}

func (a apiWithOnlineOrders) GetOnlineChannels(w http.ResponseWriter, r *http.Request, params gen.GetOnlineChannelsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	archived := params.IncludeArchived != nil && *params.IncludeArchived
	list, err := a.svc.Channels(r.Context(), p.BusinessID, archived)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onlineChannelList(list))
}

func (a apiWithOnlineOrders) PostOnlineChannels(w http.ResponseWriter, r *http.Request, _ gen.PostOnlineChannelsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		ID                uuid.UUID `json:"id"`
		Name              string    `json:"name"`
		CommissionBP      int       `json:"commission_bp"`
		PaymentMethodCode *string   `json:"payment_method_code"`
		Sort              int       `json:"sort"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.ID == uuid.Nil {
		httpx.WriteProblem(w, r, online.ErrInvalid.WithField("id", "required", "Id kanal wajib (UUIDv7 dari klien)."))
		return
	}
	got, err := a.svc.CreateChannel(r.Context(), p.BusinessID, online.ChannelInput{
		ID: in.ID, Name: in.Name, CommissionBP: in.CommissionBP, PaymentMethodCode: in.PaymentMethodCode, Sort: in.Sort,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toOnlineChannelJSON(got))
}

func (a apiWithOnlineOrders) PostOnlineChannelsDefaults(w http.ResponseWriter, r *http.Request, _ gen.PostOnlineChannelsDefaultsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	list, err := a.svc.CreateDefaults(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onlineChannelList(list))
}

func (a apiWithOnlineOrders) PatchOnlineChannelsChannelId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchOnlineChannelsChannelIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	// A key that is present with null means "clear it"; an absent key means "keep".
	var raw map[string]json.RawMessage
	if err := decode(r, &raw); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var patch online.ChannelPatch
	bad := func() { httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan tidak sesuai.")) }
	str := func(key string, dst **string) (present, valid bool) {
		v, ok := raw[key]
		if !ok {
			return false, true
		}
		if string(v) == "null" {
			return true, true
		}
		var s string
		if json.Unmarshal(v, &s) != nil {
			return true, false
		}
		*dst = &s
		return true, true
	}
	if _, ok := str("name", &patch.Name); !ok {
		bad()
		return
	}
	if v, ok := raw["commission_bp"]; ok {
		var n int
		if json.Unmarshal(v, &n) != nil {
			bad()
			return
		}
		patch.CommissionBP = &n
	}
	if v, ok := raw["sort"]; ok {
		var n int
		if json.Unmarshal(v, &n) != nil {
			bad()
			return
		}
		patch.Sort = &n
	}
	if v, ok := raw["archived"]; ok {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			bad()
			return
		}
		patch.Archived = &b
	}
	var valid bool
	if patch.SetPaymentMethod, valid = str("payment_method_code", &patch.PaymentMethodCode); !valid {
		bad()
		return
	}
	pc, v1 := str("provider_code", &patch.ProviderCode)
	pr, v2 := str("provider_store_ref", &patch.ProviderStoreRef)
	if !v1 || !v2 {
		bad()
		return
	}
	patch.SetProvider = pc || pr
	if v, ok := raw["inbound_outlet_id"]; ok {
		patch.SetInboundOutlet = true
		if string(v) != "null" {
			var u uuid.UUID
			if json.Unmarshal(v, &u) != nil {
				bad()
				return
			}
			patch.InboundOutletID = &u
		}
	}
	got, err := a.svc.UpdateChannel(r.Context(), p.BusinessID, id, patch)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toOnlineChannelJSON(got))
}

type onlinePriceJSON struct {
	VariantID uuid.UUID `json:"variant_id"`
	Price     int64     `json:"price"`
}

func onlinePrices(list []online.Price) map[string]any {
	out := make([]onlinePriceJSON, 0, len(list))
	for _, x := range list {
		out = append(out, onlinePriceJSON{VariantID: x.VariantID, Price: x.Price})
	}
	return map[string]any{"prices": out}
}

func (a apiWithOnlineOrders) GetOnlineChannelsChannelIdPrices(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetOnlineChannelsChannelIdPricesParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Prices(r.Context(), p.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onlinePrices(list))
}

func (a apiWithOnlineOrders) PutOnlineChannelsChannelIdPrices(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutOnlineChannelsChannelIdPricesParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		Items []struct {
			VariantID uuid.UUID `json:"variant_id"`
			Price     *int64    `json:"price"`
		} `json:"items"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]online.PriceInput, 0, len(in.Items))
	for _, it := range in.Items {
		items = append(items, online.PriceInput{VariantID: it.VariantID, Price: it.Price})
	}
	list, err := a.svc.SetPrices(r.Context(), p.BusinessID, id, items)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onlinePrices(list))
}

type onlineReportRowJSON struct {
	ChannelID          *uuid.UUID `json:"channel_id"`
	ChannelName        string     `json:"channel_name"`
	OrderCount         int64      `json:"order_count"`
	Gross              int64      `json:"gross"`
	Refunds            int64      `json:"refunds"`
	CommissionEstimate int64      `json:"commission_estimate"`
	Net                int64      `json:"net"`
}

func toOnlineReportRow(r online.ReportRow, withID bool) onlineReportRowJSON {
	out := onlineReportRowJSON{
		ChannelName: r.ChannelName, OrderCount: r.OrderCount, Gross: r.Gross, Refunds: r.Refunds,
		CommissionEstimate: r.CommissionEstimate, Net: r.Net,
	}
	if withID {
		id := r.ChannelID
		out.ChannelID = &id
	}
	return out
}

func (a apiWithOnlineOrders) GetOnlineReport(w http.ResponseWriter, r *http.Request, params gen.GetOnlineReportParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var outlet *uuid.UUID
	if params.OutletId != nil {
		id := uuid.UUID(*params.OutletId)
		outlet = &id
	}
	outlets, err := p.Scope.Filter(outlet)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rep, err := a.svc.Report(r.Context(), p.BusinessID, params.From.Format("2006-01-02"), params.To.Format("2006-01-02"), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rows := make([]onlineReportRowJSON, 0, len(rep.Rows))
	for _, x := range rep.Rows {
		rows = append(rows, toOnlineReportRow(x, true))
	}
	rep.Totals.ChannelName = "Total"
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"from": rep.From, "to": rep.To, "timezone": rep.Timezone, "rows": rows, "totals": toOnlineReportRow(rep.Totals, false),
	})
}

func (a apiWithOnlineOrders) PostOnlineMockSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostOnlineMockSimulateParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		ChannelID    uuid.UUID              `json:"channel_id"`
		ExternalRef  string                 `json:"external_ref"`
		CustomerName string                 `json:"customer_name"`
		Note         string                 `json:"note"`
		Lines        []online.SimulatedLine `json:"lines"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	id, err := a.svc.Simulate(r.Context(), p.BusinessID, in.ChannelID, online.SimulatedOrder{
		ExternalRef: in.ExternalRef, CustomerName: in.CustomerName, Note: in.Note, Lines: in.Lines,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusAccepted, map[string]any{"event_id": id})
}

// PostWebhooksOnlineOrdersProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithOnlineOrders) PostWebhooksOnlineOrdersProvider(w http.ResponseWriter, r *http.Request, providerCode string) {
	if wait, ok := a.webhookLimit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest)
		return
	}
	if len(body) > maxWebhookBytes {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindPayloadTooLarge, "payload_too_large", "Notifikasi terlalu besar"))
		return
	}
	if err := a.svc.HandleWebhook(r.Context(), providerCode, r.Header, body); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"received": true})
}
