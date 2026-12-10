package http

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	marketplace "pos/api/internal/modules/marketplace/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// marketplaceHandlers serves the module sales.marketplace (MOD-11): shops, listings, mapping, orders and the report
// for the admin, and the provider's signed webhook. Who may call is the route policy's; the module switch and the
// provider's signature are the service's. The business id comes from the caller's membership, never from a body.
type marketplaceHandlers struct {
	svc            marketplace.Service
	webhookLimit   *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// apiWithMarketplace puts the handlers over the rest of the API (see apiWithAuth).
type apiWithMarketplace struct {
	gen.ServerInterface
	*marketplaceHandlers
}

func (h *marketplaceHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, marketplace.Actor, bool) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return uuid.Nil, marketplace.Actor{}, false
	}
	return p.BusinessID, marketplace.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}, true
}

func (h *marketplaceHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

type mpShopJSON struct {
	ID           uuid.UUID `json:"id"`
	ProviderCode string    `json:"provider_code"`
	Name         string    `json:"name"`
	ShopRef      string    `json:"shop_ref"`
	ConnectCode  *string   `json:"connect_code"`
	OutletID     uuid.UUID `json:"outlet_id"`
	OutletName   string    `json:"outlet_name"`
	BufferQty    int       `json:"buffer_qty"`
	FeeBP        int       `json:"fee_bp"`
	Archived     bool      `json:"archived"`
	ListingCount int       `json:"listing_count"`
	MappedCount  int       `json:"mapped_count"`
	FailedCount  int       `json:"failed_count"`
}

func toMPShop(s marketplace.Shop) mpShopJSON { return mpShopJSON(s) }

type mpVariantJSON struct {
	ID          uuid.UUID `json:"id"`
	ProductName string    `json:"product_name"`
	VariantName string    `json:"variant_name"`
	SKU         string    `json:"sku"`
	TrackStock  bool      `json:"track_stock"`
}

func toMPVariant(v *marketplace.VariantRef) *mpVariantJSON {
	if v == nil {
		return nil
	}
	return &mpVariantJSON{ID: v.ID, ProductName: v.ProductName, VariantName: v.VariantName, SKU: v.SKU, TrackStock: v.TrackStock}
}

type mpListingJSON struct {
	ID          uuid.UUID      `json:"id"`
	ShopID      uuid.UUID      `json:"shop_id"`
	ListingRef  string         `json:"listing_ref"`
	Title       string         `json:"title"`
	SKU         *string        `json:"sku"`
	Variant     *mpVariantJSON `json:"variant"`
	Suggestion  *mpVariantJSON `json:"suggestion"`
	SyncEnabled bool           `json:"sync_enabled"`
	PushStatus  string         `json:"push_status"`
	LastQty     *int           `json:"last_qty"`
	LastPushAt  *time.Time     `json:"last_push_at"`
	LastError   *string        `json:"last_error"`
	Pending     bool           `json:"pending"`
	Dead        bool           `json:"dead"`
	Attempts    int            `json:"attempts"`
}

func toMPListing(l marketplace.Listing) mpListingJSON {
	return mpListingJSON{
		ID: l.ID, ShopID: l.ShopID, ListingRef: l.ListingRef, Title: l.Title, SKU: l.SKU, Variant: toMPVariant(l.Variant),
		Suggestion: toMPVariant(l.Suggestion), SyncEnabled: l.SyncEnabled, PushStatus: l.PushStatus, LastQty: l.LastQty,
		LastPushAt: l.LastPushAt, LastError: l.LastError, Pending: l.Pending, Dead: l.Dead, Attempts: l.Attempts,
	}
}

func (a apiWithMarketplace) GetMarketplaceShops(w http.ResponseWriter, r *http.Request, params gen.GetMarketplaceShopsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Shops(r.Context(), biz, params.IncludeArchived != nil && *params.IncludeArchived)
	scope := a.scopeOf(r)
	out := make([]mpShopJSON, 0, len(list))
	for _, s := range list {
		if !scope.Allows(s.OutletID) {
			continue
		}
		out = append(out, toMPShop(s))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"shops": out}, err)
}

func (a apiWithMarketplace) PostMarketplaceShops(w http.ResponseWriter, r *http.Request, _ gen.PostMarketplaceShopsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		ID           uuid.UUID `json:"id"`
		ProviderCode string    `json:"provider_code"`
		Name         string    `json:"name"`
		ShopRef      string    `json:"shop_ref"`
		OutletID     uuid.UUID `json:"outlet_id"`
		BufferQty    int       `json:"buffer_qty"`
		FeeBP        int       `json:"fee_bp"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := a.scopeOf(r).Check(in.OutletID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.ConnectShop(r.Context(), biz, marketplace.ShopInput{
		ID: in.ID, ProviderCode: in.ProviderCode, Name: in.Name, ShopRef: in.ShopRef, OutletID: in.OutletID,
		BufferQty: in.BufferQty, FeeBP: in.FeeBP,
	}, by)
	a.reply(w, r, http.StatusCreated, toMPShop(s), err)
}

func (a apiWithMarketplace) PatchMarketplaceShopsShopId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchMarketplaceShopsShopIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.shopInScope(w, r, uuid.UUID(id)) {
		return
	}
	var in struct {
		Name      *string    `json:"name"`
		OutletID  *uuid.UUID `json:"outlet_id"`
		BufferQty *int       `json:"buffer_qty"`
		FeeBP     *int       `json:"fee_bp"`
		Archived  *bool      `json:"archived"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.OutletID != nil {
		if err := a.scopeOf(r).Check(*in.OutletID); err != nil {
			httpx.WriteProblem(w, r, err)
			return
		}
	}
	s, err := a.svc.UpdateShop(r.Context(), biz, uuid.UUID(id), marketplace.ShopPatch{
		Name: in.Name, OutletID: in.OutletID, BufferQty: in.BufferQty, FeeBP: in.FeeBP, Archived: in.Archived,
	}, by)
	a.reply(w, r, http.StatusOK, toMPShop(s), err)
}

func (a apiWithMarketplace) GetMarketplaceShopsShopIdListings(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetMarketplaceShopsShopIdListingsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.shopInScope(w, r, uuid.UUID(id)) {
		return
	}
	list, err := a.svc.Listings(r.Context(), biz, uuid.UUID(id))
	out := make([]mpListingJSON, 0, len(list))
	for _, l := range list {
		out = append(out, toMPListing(l))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"listings": out}, err)
}

func (a apiWithMarketplace) PostMarketplaceShopsShopIdListings(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostMarketplaceShopsShopIdListingsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.shopInScope(w, r, uuid.UUID(id)) {
		return
	}
	var in struct {
		ID         uuid.UUID `json:"id"`
		ListingRef string    `json:"listing_ref"`
		Title      string    `json:"title"`
		SKU        string    `json:"sku"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	l, err := a.svc.AddListing(r.Context(), biz, uuid.UUID(id), marketplace.ListingInput{ID: in.ID, ListingRef: in.ListingRef, Title: in.Title, SKU: in.SKU})
	a.reply(w, r, http.StatusCreated, toMPListing(l), err)
}

func (a apiWithMarketplace) PostMarketplaceShopsShopIdListingsImport(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostMarketplaceShopsShopIdListingsImportParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.shopInScope(w, r, uuid.UUID(id)) {
		return
	}
	res, err := a.svc.ImportListings(r.Context(), biz, uuid.UUID(id))
	a.reply(w, r, http.StatusOK, map[string]any{"added": res.Added, "mapped": res.Mapped}, err)
}

func (a apiWithMarketplace) PostMarketplaceShopsShopIdListingsAutoMap(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostMarketplaceShopsShopIdListingsAutoMapParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.shopInScope(w, r, uuid.UUID(id)) {
		return
	}
	n, err := a.svc.AutoMap(r.Context(), biz, uuid.UUID(id))
	a.reply(w, r, http.StatusOK, map[string]any{"mapped": n}, err)
}

func (a apiWithMarketplace) PatchMarketplaceListingsListingId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchMarketplaceListingsListingIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.listingInScope(w, r, uuid.UUID(id)) {
		return
	}
	var in struct {
		SyncEnabled *bool `json:"sync_enabled"`
	}
	if err := decode(r, &in); err != nil || in.SyncEnabled == nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("sync_enabled wajib."))
		return
	}
	l, err := a.svc.SetSync(r.Context(), biz, uuid.UUID(id), *in.SyncEnabled)
	a.reply(w, r, http.StatusOK, toMPListing(l), err)
}

func (a apiWithMarketplace) PutMarketplaceListingsListingIdMapping(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutMarketplaceListingsListingIdMappingParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.listingInScope(w, r, uuid.UUID(id)) {
		return
	}
	var raw map[string]json.RawMessage
	if err := decode(r, &raw); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, present := raw["variant_id"]
	if !present {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("variant_id wajib (boleh null)."))
		return
	}
	var variant *uuid.UUID
	if err := json.Unmarshal(v, &variant); err != nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("variant_id bukan UUID."))
		return
	}
	l, err := a.svc.MapListing(r.Context(), biz, uuid.UUID(id), variant)
	a.reply(w, r, http.StatusOK, toMPListing(l), err)
}

func (a apiWithMarketplace) PostMarketplaceListingsListingIdPush(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostMarketplaceListingsListingIdPushParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.listingInScope(w, r, uuid.UUID(id)) {
		return
	}
	l, err := a.svc.PushNow(r.Context(), biz, uuid.UUID(id))
	a.reply(w, r, http.StatusAccepted, toMPListing(l), err)
}

func (a apiWithMarketplace) GetMarketplaceListingsListingIdPushes(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetMarketplaceListingsListingIdPushesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	if !a.listingInScope(w, r, uuid.UUID(id)) {
		return
	}
	list, err := a.svc.PushLog(r.Context(), biz, uuid.UUID(id), 0)
	type pushJSON struct {
		ID             uuid.UUID `json:"id"`
		IdempotencyKey string    `json:"idempotency_key"`
		Qty            int       `json:"qty"`
		Status         string    `json:"status"`
		Attempt        int       `json:"attempt"`
		Error          *string   `json:"error"`
		At             time.Time `json:"at"`
	}
	out := make([]pushJSON, 0, len(list))
	for _, e := range list {
		out = append(out, pushJSON{ID: e.ID, IdempotencyKey: e.IdempotencyKey, Qty: e.Qty, Status: e.Status, Attempt: e.Attempt, Error: e.Error, At: e.At})
	}
	a.reply(w, r, http.StatusOK, map[string]any{"pushes": out}, err)
}

func (a apiWithMarketplace) GetMarketplaceVariants(w http.ResponseWriter, r *http.Request, params gen.GetMarketplaceVariantsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := ""
	if params.Q != nil {
		q = *params.Q
	}
	list, err := a.svc.Variants(r.Context(), biz, q)
	out := make([]mpVariantJSON, 0, len(list))
	for i := range list {
		out = append(out, *toMPVariant(&list[i]))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"variants": out}, err)
}

func (a apiWithMarketplace) GetMarketplaceOrders(w http.ResponseWriter, r *http.Request, params gen.GetMarketplaceOrdersParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	outlets, err := p.Scope.Filter(nil)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	q := marketplace.OrderQuery{Outlets: outlets}
	if params.ShopId != nil {
		id := uuid.UUID(*params.ShopId)
		q.ShopID = &id
	}
	if params.Status != nil {
		q.Status = string(*params.Status)
	}
	if params.Cursor != nil {
		q.Cursor = string(*params.Cursor)
	}
	if params.Limit != nil {
		q.Limit = int(*params.Limit)
	}
	list, next, err := a.svc.Orders(r.Context(), p.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	type lineJSON struct {
		ID           uuid.UUID  `json:"id"`
		ListingRef   string     `json:"listing_ref"`
		Name         string     `json:"name"`
		SKU          *string    `json:"sku"`
		VariantID    *uuid.UUID `json:"variant_id"`
		Qty          int        `json:"qty"`
		UnitPrice    int64      `json:"unit_price"`
		StockApplied bool       `json:"stock_applied"`
	}
	type orderJSON struct {
		ID            uuid.UUID  `json:"id"`
		ShopID        uuid.UUID  `json:"shop_id"`
		ShopName      string     `json:"shop_name"`
		OutletID      uuid.UUID  `json:"outlet_id"`
		ExternalRef   string     `json:"external_ref"`
		Status        string     `json:"status"`
		CustomerName  *string    `json:"customer_name"`
		Note          *string    `json:"note"`
		Total         int64      `json:"total"`
		FeeBP         int        `json:"fee_bp"`
		FeeEstimate   int64      `json:"fee_estimate"`
		UnmappedLines int        `json:"unmapped_lines"`
		OrderedAt     time.Time  `json:"ordered_at"`
		CancelledAt   *time.Time `json:"cancelled_at"`
		Lines         []lineJSON `json:"lines"`
	}
	out := make([]orderJSON, 0, len(list))
	for _, o := range list {
		lines := make([]lineJSON, 0, len(o.Lines))
		for _, l := range o.Lines {
			lines = append(lines, lineJSON(l))
		}
		out = append(out, orderJSON{
			ID: o.ID, ShopID: o.ShopID, ShopName: o.ShopName, OutletID: o.OutletID, ExternalRef: o.ExternalRef, Status: o.Status,
			CustomerName: o.CustomerName, Note: o.Note, Total: o.Total, FeeBP: o.FeeBP, FeeEstimate: o.FeeEstimate,
			UnmappedLines: o.UnmappedLines, OrderedAt: o.OrderedAt, CancelledAt: o.CancelledAt, Lines: lines,
		})
	}
	var nc *string
	if next != "" {
		nc = &next
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"orders": out, "next_cursor": nc})
}

type mpReportRowJSON struct {
	ShopID         uuid.UUID `json:"shop_id"`
	ShopName       string    `json:"shop_name"`
	OrderCount     int64     `json:"order_count"`
	Gross          int64     `json:"gross"`
	CancelledCount int64     `json:"cancelled_count"`
	CancelledTotal int64     `json:"cancelled_total"`
	FeeEstimate    int64     `json:"fee_estimate"`
	Net            int64     `json:"net"`
}

func (a apiWithMarketplace) GetMarketplaceReport(w http.ResponseWriter, r *http.Request, params gen.GetMarketplaceReportParams) {
	p, ok := memberPrincipal(w, r)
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
	rows := make([]mpReportRowJSON, 0, len(rep.Rows))
	for _, x := range rep.Rows {
		rows = append(rows, mpReportRowJSON(x))
	}
	rep.Totals.ShopName = "Total"
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"from": rep.From, "to": rep.To, "timezone": rep.Timezone, "rows": rows, "totals": mpReportRowJSON(rep.Totals),
	})
}

func (a apiWithMarketplace) PostMarketplaceMockSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostMarketplaceMockSimulateParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		ShopID   uuid.UUID `json:"shop_id"`
		Type     string    `json:"type"`
		OrderRef string    `json:"order_ref"`
		Lines    []struct {
			ListingRef string `json:"listing_ref"`
			SKU        string `json:"sku"`
			Name       string `json:"name"`
			Qty        int64  `json:"qty"`
			UnitPrice  int64  `json:"unit_price"`
		} `json:"lines"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if !a.shopInScope(w, r, in.ShopID) {
		return
	}
	ev := marketplace.SimulatedEvent{Type: in.Type, OrderRef: in.OrderRef}
	for _, l := range in.Lines {
		ev.Lines = append(ev.Lines, marketplace.SimulatedLine{ListingRef: l.ListingRef, SKU: l.SKU, Name: l.Name, Qty: l.Qty, UnitPrice: l.UnitPrice})
	}
	id, err := a.svc.Simulate(r.Context(), biz, in.ShopID, ev)
	a.reply(w, r, http.StatusAccepted, map[string]any{"event_id": id}, err)
}

// PostWebhooksMarketplaceProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithMarketplace) PostWebhooksMarketplaceProvider(w http.ResponseWriter, r *http.Request, providerCode string) {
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

// scopeOf is the outlets the caller may work at. A caller without a member principal gets an empty scope (nothing).
func (a apiWithMarketplace) scopeOf(r *http.Request) auth.OutletScope {
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		return p.Scope
	}
	return auth.ScopeOf(nil)
}

// shopInScope lets an unrestricted caller through; a caller limited to some outlets may only touch shops that sell
// from those outlets, and a shop of another outlet answers like one that does not exist.
func (a apiWithMarketplace) shopInScope(w http.ResponseWriter, r *http.Request, shopID uuid.UUID) bool {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return false
	}
	if p.Scope.All() {
		return true
	}
	shops, err := a.svc.Shops(r.Context(), p.BusinessID, true)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return false
	}
	for _, s := range shops {
		if s.ID == shopID && p.Scope.Allows(s.OutletID) {
			return true
		}
	}
	httpx.WriteProblem(w, r, marketplace.ErrShopNotFound)
	return false
}

func (a apiWithMarketplace) listingInScope(w http.ResponseWriter, r *http.Request, listingID uuid.UUID) bool {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return false
	}
	if p.Scope.All() {
		return true
	}
	shop, err := a.svc.ListingShop(r.Context(), p.BusinessID, listingID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return false
	}
	return a.shopInScope(w, r, shop)
}
