package http

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	storefront "pos/api/internal/modules/storefront/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// Limits of the public shop pages (api-conventions.md section 8). Each API instance counts on its own, which is enough
// to slow a flood down. The per-address limits are loose (a family or an office shares one address); the per-shop limits and
// the one-address-per-shop order limit are what protect an owner.
const (
	PublicStoreReadLimit      = 600 // shop, link page and tracking reads per address per minute
	PublicStoreSlugReadLimit  = 3000
	PublicStoreQuoteLimit     = 60 // quotes per address per minute (each may call the courier provider)
	PublicStoreSubmitLimit    = 10 // submitted orders per address per minute
	PublicStoreSlugSubmit     = 30 // submitted orders per shop per minute
	PublicStoreGuestLimit     = 3  // orders per address and shop per 10 minutes
	publicStoreGuestWindow    = 10 * time.Minute
	PublicStoreClickLimit     = 60 // link clicks per address per minute
	publicStoreWindow         = time.Minute
	maxStoreBody              = 64 << 10
	publicStoreTokenReadLimit = 240 // tracking reads per token per minute
)

// storefrontHandlers serves the module sales.storefront (PAR-18): the public shop pages (no credential: the slug or the
// tracking token the browser made is the key) and the owner's admin. The route policy decides who may call the admin side.
type storefrontHandlers struct {
	svc            storefront.Service
	read           *windowLimiter
	slugRead       *windowLimiter
	quote          *windowLimiter
	submit         *windowLimiter
	slugSubmit     *windowLimiter
	guest          *windowLimiter
	click          *windowLimiter
	tokenRead      *windowLimiter
	webhook        *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// apiWithStorefront puts the storefront handlers over the rest of the API (see apiWithAuth).
type apiWithStorefront struct {
	gen.ServerInterface
	*storefrontHandlers
}

func newStorefrontHandlers(svc storefront.Service, hops int, header string) *storefrontHandlers {
	return &storefrontHandlers{
		svc: svc, proxyHops: hops, clientIPHeader: header,
		read:       newWindowLimiter(PublicStoreReadLimit, publicStoreWindow, nil),
		slugRead:   newWindowLimiter(PublicStoreSlugReadLimit, publicStoreWindow, nil),
		quote:      newWindowLimiter(PublicStoreQuoteLimit, publicStoreWindow, nil),
		submit:     newWindowLimiter(PublicStoreSubmitLimit, publicStoreWindow, nil),
		slugSubmit: newWindowLimiter(PublicStoreSlugSubmit, publicStoreWindow, nil),
		guest:      newWindowLimiter(PublicStoreGuestLimit, publicStoreGuestWindow, nil),
		click:      newWindowLimiter(PublicStoreClickLimit, publicStoreWindow, nil),
		tokenRead:  newWindowLimiter(publicStoreTokenReadLimit, publicStoreWindow, nil),
		webhook:    newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
	}
}

func (h *storefrontHandlers) limited(w http.ResponseWriter, r *http.Request, l *windowLimiter, key string) bool {
	if wait, ok := l.allow(key); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return true
	}
	return false
}

func (h *storefrontHandlers) ip(r *http.Request) string {
	return httpx.ClientIP(r, h.clientIPHeader, h.proxyHops)
}

// limitedRead counts a shop read against the address (loose) and the shop (the real limit).
func (h *storefrontHandlers) limitedRead(w http.ResponseWriter, r *http.Request, slug string) bool {
	return h.limited(w, r, h.read, h.ip(r)) || h.limited(w, r, h.slugRead, "s:"+slug)
}

// jsonBody checks the content type (CSRF: no cookie is read here, and a JSON body cannot be sent by a plain cross-site
// form) and decodes at most maxStoreBody bytes.
func (h *storefrontHandlers) jsonBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Content-Type harus application/json."))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStoreBody)
	if err := decode(r, dst); err != nil {
		httpx.WriteProblem(w, r, err)
		return false
	}
	return true
}

func (h *storefrontHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func (h *storefrontHandlers) caller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

// ---- public ----

func (a apiWithStorefront) GetPublicStoreSlug(w http.ResponseWriter, r *http.Request, slug string) {
	publicHeaders(w)
	if a.limitedRead(w, r, slug) {
		return
	}
	got, err := a.svc.Shop(r.Context(), slug)
	a.reply(w, r, http.StatusOK, got, err)
}

// GetPublicStoreSlugPhotoProductId streams the thumbnail of a listed product. It counts against the same limits as the page and
// answers like it for an unknown shop; the photo is fetched only for a product on the shop's catalog.
func (a apiWithStorefront) GetPublicStoreSlugPhotoProductId(w http.ResponseWriter, r *http.Request, slug string, productID openapi_types.UUID) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	if a.limitedRead(w, r, slug) {
		return
	}
	c, err := a.svc.Photo(r.Context(), slug, productID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	defer c.Body.Close()
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Content-Type", c.ContentType)
	h.Set("Content-Disposition", `inline; filename="gambar"`)
	h.Set("X-Content-Type-Options", "nosniff")
	if c.Size > 0 {
		h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, c.Body)
}

func (a apiWithStorefront) GetPublicStoreSlugLinks(w http.ResponseWriter, r *http.Request, slug string) {
	publicHeaders(w)
	if a.limitedRead(w, r, slug) {
		return
	}
	got, err := a.svc.Links(r.Context(), slug)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostPublicStoreSlugLinksLinkIdClick(w http.ResponseWriter, r *http.Request, slug string, linkID openapi_types.UUID) {
	publicHeaders(w)
	if a.limited(w, r, a.click, a.ip(r)) || a.limited(w, r, a.slugRead, "s:"+slug) {
		return
	}
	if err := a.svc.ClickLink(r.Context(), slug, linkID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type storeLinesIn []struct {
	VariantID uuid.UUID `json:"variant_id"`
	Qty       int       `json:"qty"`
}

func (l storeLinesIn) toAPI() []storefront.QuoteLine {
	out := make([]storefront.QuoteLine, 0, len(l))
	for _, x := range l {
		out = append(out, storefront.QuoteLine{VariantID: x.VariantID, Qty: x.Qty})
	}
	return out
}

// storeQuoteIn is the body of a quote. There is no price field: whatever else a browser sends is not read.
type storeQuoteIn struct {
	Lines       storeLinesIn `json:"lines"`
	Fulfillment string       `json:"fulfillment"`
	City        string       `json:"city"`
	Service     string       `json:"service"`
}

func (a apiWithStorefront) PostPublicStoreSlugQuote(w http.ResponseWriter, r *http.Request, slug string) {
	publicHeaders(w)
	if a.limited(w, r, a.quote, a.ip(r)) || a.limited(w, r, a.slugRead, "s:"+slug) {
		return
	}
	var in storeQuoteIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.Quote(r.Context(), slug, storefront.QuoteInput{Lines: in.Lines.toAPI(), Fulfillment: in.Fulfillment, City: in.City, Service: in.Service})
	a.reply(w, r, http.StatusOK, got, err)
}

type storeOrderIn struct {
	ID          uuid.UUID    `json:"id"`
	Token       string       `json:"token"`
	Lines       storeLinesIn `json:"lines"`
	Fulfillment string       `json:"fulfillment"`
	Service     string       `json:"service"`
	PayMethod   string       `json:"pay_method"`
	Recipient   string       `json:"recipient"`
	Phone       string       `json:"phone"`
	Address     string       `json:"address"`
	City        string       `json:"city"`
	Note        string       `json:"note"`
}

func (a apiWithStorefront) PostPublicStoreSlugOrders(w http.ResponseWriter, r *http.Request, slug string) {
	publicHeaders(w)
	ip := a.ip(r)
	if a.limited(w, r, a.submit, ip) || a.limited(w, r, a.slugSubmit, "s:"+slug) || a.limited(w, r, a.guest, ip+"|"+slug) {
		return
	}
	var in storeOrderIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.Place(r.Context(), slug, storefront.NewOrder{
		ID: in.ID, Token: in.Token, PayMethod: in.PayMethod, Note: in.Note,
		Quote: storefront.QuoteInput{Lines: in.Lines.toAPI(), Fulfillment: in.Fulfillment, City: in.City, Service: in.Service},
		Buyer: storefront.Buyer{Recipient: in.Recipient, Phone: in.Phone, Address: in.Address, City: in.City},
	})
	a.reply(w, r, http.StatusCreated, got, err)
}

func (a apiWithStorefront) GetPublicStoreOrdersToken(w http.ResponseWriter, r *http.Request, token string) {
	publicHeaders(w)
	if a.limited(w, r, a.read, a.ip(r)) || a.limited(w, r, a.tokenRead, "t:"+token) {
		return
	}
	got, err := a.svc.Track(r.Context(), token)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostPublicStoreOrdersTokenSimulatePay(w http.ResponseWriter, r *http.Request, token string) {
	publicHeaders(w)
	if a.limited(w, r, a.read, a.ip(r)) || a.limited(w, r, a.tokenRead, "t:"+token) {
		return
	}
	got, err := a.svc.SimulatePay(r.Context(), token)
	a.reply(w, r, http.StatusOK, got, err)
}

// ---- admin ----

func (a apiWithStorefront) GetStorefront(w http.ResponseWriter, r *http.Request, _ gen.GetStorefrontParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.svc.Overview(r.Context(), p.BusinessID)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PutStorefrontSettings(w http.ResponseWriter, r *http.Request, _ gen.PutStorefrontSettingsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in storefront.Settings
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.PutSettings(r.Context(), p.BusinessID, in)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) GetStorefrontProducts(w http.ResponseWriter, r *http.Request, _ gen.GetStorefrontProductsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.svc.Products(r.Context(), p.BusinessID)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PutStorefrontProductsProductId(w http.ResponseWriter, r *http.Request, productID openapi_types.UUID, _ gen.PutStorefrontProductsProductIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		Listed      bool   `json:"listed"`
		Description string `json:"description"`
		WeightG     int    `json:"weight_g"`
		Sort        int    `json:"sort"`
	}
	if !a.jsonBody(w, r, &in) {
		return
	}
	if err := a.svc.SetProduct(r.Context(), p.BusinessID, productID, storefront.CatalogPatch{Listed: in.Listed, Description: in.Description, WeightG: in.WeightG, Sort: in.Sort}); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type storeRateIn struct {
	City    string `json:"city"`
	Fee     int64  `json:"fee"`
	ETADays *int   `json:"eta_days"`
}

func (a apiWithStorefront) GetStorefrontRates(w http.ResponseWriter, r *http.Request, _ gen.GetStorefrontRatesParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.svc.Rates(r.Context(), p.BusinessID)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostStorefrontRates(w http.ResponseWriter, r *http.Request, _ gen.PostStorefrontRatesParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in storeRateIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.AddRate(r.Context(), p.BusinessID, in.City, in.Fee, in.ETADays)
	a.reply(w, r, http.StatusCreated, got, err)
}

func (a apiWithStorefront) PutStorefrontRatesRateId(w http.ResponseWriter, r *http.Request, rateID openapi_types.UUID, _ gen.PutStorefrontRatesRateIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in storeRateIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.UpdateRate(r.Context(), p.BusinessID, rateID, in.City, in.Fee, in.ETADays)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) DeleteStorefrontRatesRateId(w http.ResponseWriter, r *http.Request, rateID openapi_types.UUID, _ gen.DeleteStorefrontRatesRateIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	if err := a.svc.ArchiveRate(r.Context(), p.BusinessID, rateID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithStorefront) GetStorefrontOrders(w http.ResponseWriter, r *http.Request, params gen.GetStorefrontOrdersParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	status, after, limit := "", "", 0
	if params.Status != nil {
		status = string(*params.Status)
	}
	if params.Cursor != nil {
		after = *params.Cursor
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	rows, next, err := a.svc.Orders(r.Context(), p.BusinessID, status, after, limit)
	var nextPtr *string
	if next != "" {
		nextPtr = &next
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": rows, "next_cursor": nextPtr}, err)
}

func (a apiWithStorefront) GetStorefrontOrdersOrderId(w http.ResponseWriter, r *http.Request, orderID openapi_types.UUID, _ gen.GetStorefrontOrdersOrderIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.svc.Order(r.Context(), p.BusinessID, orderID)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostStorefrontOrdersOrderIdActions(w http.ResponseWriter, r *http.Request, orderID openapi_types.UUID, _ gen.PostStorefrontOrdersOrderIdActionsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		Action     string `json:"action"`
		Note       string `json:"note"`
		TrackingNo string `json:"tracking_no"`
	}
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.Act(r.Context(), p.BusinessID, p.MembershipID, orderID, storefront.OrderAction{Action: in.Action, Note: in.Note, TrackingNo: in.TrackingNo})
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostStorefrontOrdersOrderIdSimulateCourier(w http.ResponseWriter, r *http.Request, orderID openapi_types.UUID, _ gen.PostStorefrontOrdersOrderIdSimulateCourierParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.SimulateCourier(r.Context(), p.BusinessID, orderID, in.Status)
	a.reply(w, r, http.StatusOK, got, err)
}

type storeLinkIn struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	URL     string `json:"url"`
	Enabled *bool  `json:"enabled"`
	Sort    int    `json:"sort"`
}

func (in storeLinkIn) toAPI() storefront.LinkInput {
	on := true
	if in.Enabled != nil {
		on = *in.Enabled
	}
	return storefront.LinkInput{Kind: in.Kind, Label: in.Label, URL: in.URL, Enabled: on, Sort: in.Sort}
}

func (a apiWithStorefront) GetStorefrontLinks(w http.ResponseWriter, r *http.Request, _ gen.GetStorefrontLinksParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.svc.AdminLinks(r.Context(), p.BusinessID)
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) PostStorefrontLinks(w http.ResponseWriter, r *http.Request, _ gen.PostStorefrontLinksParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in storeLinkIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.AddLink(r.Context(), p.BusinessID, in.toAPI())
	a.reply(w, r, http.StatusCreated, got, err)
}

func (a apiWithStorefront) PutStorefrontLinksLinkId(w http.ResponseWriter, r *http.Request, linkID openapi_types.UUID, _ gen.PutStorefrontLinksLinkIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in storeLinkIn
	if !a.jsonBody(w, r, &in) {
		return
	}
	got, err := a.svc.UpdateLink(r.Context(), p.BusinessID, linkID, in.toAPI())
	a.reply(w, r, http.StatusOK, got, err)
}

func (a apiWithStorefront) DeleteStorefrontLinksLinkId(w http.ResponseWriter, r *http.Request, linkID openapi_types.UUID, _ gen.DeleteStorefrontLinksLinkIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	if err := a.svc.ArchiveLink(r.Context(), p.BusinessID, linkID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PostWebhooksShippingProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithStorefront) PostWebhooksShippingProvider(w http.ResponseWriter, r *http.Request, providerCode string) {
	if a.limited(w, r, a.webhook, a.ip(r)) {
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
