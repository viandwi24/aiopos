package http

import (
	"mime"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	qr "pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// Limits of the public order page (api-conventions.md section 8). Each API instance counts on its own,
// which is enough to slow a flood down; the real brake against spam is the cap of waiting requests per
// table in the module (qr.MaxPendingPerTable).
const (
	// Guests share the cafe's Wi-Fi, so one address is many people: the per-address limits are only a
	// flood brake, loose enough for a full room polling their status every few seconds. The limits that
	// protect a place are the per-table ones.
	PublicQrReadLimit      = 900 // menu and status reads per address per minute
	PublicQrSubmitLimit    = 60  // submitted orders per address per minute
	PublicQrTableLimit     = 30  // submitted orders per table (token) per minute
	PublicQrTableReadLimit = 300 // menu and status reads per table (token) per minute
	// One address filling one table's queue: this many submits per address and table per 10 minutes (the
	// table cap of waiting requests, qr.MaxPendingPerTable, is the hard stop).
	PublicQrGuestLimit    = 3
	publicQrGuestWindow   = 10 * time.Minute
	maxQrBody             = 64 << 10
	publicQrOrderTimeCost = time.Minute
)

// fnbQrHandlers serves the module fnb.qr_order (MOD-04): the public order page (no credential: the token
// in the QR is the key) and the admin sheet. The route policy decides who may call the admin side.
type fnbQrHandlers struct {
	public         qr.Public
	admin          qr.Admin
	read           *windowLimiter
	submit         *windowLimiter
	perTable       *windowLimiter
	tableRead      *windowLimiter
	guest          *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// apiWithFnbQr puts the QR order handlers over the rest of the API (see apiWithAuth).
type apiWithFnbQr struct {
	gen.ServerInterface
	*fnbQrHandlers
}

func newFnbQrHandlers(public qr.Public, admin qr.Admin, hops int, header string) *fnbQrHandlers {
	return &fnbQrHandlers{
		public: public, admin: admin, proxyHops: hops, clientIPHeader: header,
		read:      newWindowLimiter(PublicQrReadLimit, publicQrOrderTimeCost, nil),
		submit:    newWindowLimiter(PublicQrSubmitLimit, publicQrOrderTimeCost, nil),
		perTable:  newWindowLimiter(PublicQrTableLimit, publicQrOrderTimeCost, nil),
		tableRead: newWindowLimiter(PublicQrTableReadLimit, publicQrOrderTimeCost, nil),
		guest:     newWindowLimiter(PublicQrGuestLimit, publicQrGuestWindow, nil),
	}
}

// publicHeaders: never cached, never indexed, no referrer worth keeping.
func publicHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
}

func (h *fnbQrHandlers) limited(w http.ResponseWriter, r *http.Request, l *windowLimiter, key string) bool {
	if wait, ok := l.allow(key); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return true
	}
	return false
}

// limitedRead counts a menu or status read against the address (loose) and the table (the real limit).
func (h *fnbQrHandlers) limitedRead(w http.ResponseWriter, r *http.Request, token string) bool {
	return h.limited(w, r, h.read, httpx.ClientIP(r, h.clientIPHeader, h.proxyHops)) || h.limited(w, r, h.tableRead, "t:"+token)
}

type qrMenuJSON struct {
	BusinessName string         `json:"business_name"`
	OutletName   string         `json:"outlet_name"`
	TableName    string         `json:"table_name"`
	Accepting    bool           `json:"accepting"`
	PayMode      string         `json:"pay_mode"`
	Categories   []qrCategory   `json:"categories"`
	Products     []qrProductOut `json:"products"`
}

type qrCategory struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type qrProductOut struct {
	ID             uuid.UUID      `json:"id"`
	Name           string         `json:"name"`
	CategoryID     *uuid.UUID     `json:"category_id"`
	Variants       []qrVariantOut `json:"variants"`
	ModifierGroups []qrGroupOut   `json:"modifier_groups"`
}

type qrVariantOut struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Price int64     `json:"price"`
}

type qrGroupOut struct {
	ID        uuid.UUID     `json:"id"`
	Name      string        `json:"name"`
	MinSelect int           `json:"min_select"`
	MaxSelect int           `json:"max_select"`
	Options   []qrOptionOut `json:"options"`
}

type qrOptionOut struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceDelta int64     `json:"price_delta"`
}

func toQrMenu(m qr.Menu) qrMenuJSON {
	out := qrMenuJSON{
		BusinessName: m.BusinessName, OutletName: m.OutletName, TableName: m.TableName, Accepting: m.Accepting, PayMode: m.PayMode,
		Categories: make([]qrCategory, 0, len(m.Categories)), Products: make([]qrProductOut, 0, len(m.Products)),
	}
	for _, c := range m.Categories {
		out.Categories = append(out.Categories, qrCategory{ID: c.ID, Name: c.Name})
	}
	for _, p := range m.Products {
		o := qrProductOut{ID: p.ID, Name: p.Name, CategoryID: p.CategoryID, Variants: make([]qrVariantOut, 0, len(p.Variants)), ModifierGroups: make([]qrGroupOut, 0, len(p.Groups))}
		for _, v := range p.Variants {
			o.Variants = append(o.Variants, qrVariantOut{ID: v.ID, Name: v.Name, Price: v.Price})
		}
		for _, g := range p.Groups {
			go_ := qrGroupOut{ID: g.ID, Name: g.Name, MinSelect: g.MinSelect, MaxSelect: g.MaxSelect, Options: make([]qrOptionOut, 0, len(g.Options))}
			for _, op := range g.Options {
				go_.Options = append(go_.Options, qrOptionOut{ID: op.ID, Name: op.Name, PriceDelta: op.PriceDelta})
			}
			o.ModifierGroups = append(o.ModifierGroups, go_)
		}
		out.Products = append(out.Products, o)
	}
	return out
}

type qrPlacedJSON struct {
	ID        uuid.UUID      `json:"id"`
	Status    string         `json:"status"`
	Reason    string         `json:"reason,omitempty"`
	TableName string         `json:"table_name"`
	Subtotal  int64          `json:"subtotal"`
	CreatedAt time.Time      `json:"created_at"`
	Lines     []qrPlacedLine `json:"lines"`
	Payment   *qrPaymentJSON `json:"payment"`
}

type qrPaymentJSON struct {
	Status        string     `json:"status"`
	ServiceCharge int64      `json:"service_charge"`
	Tax           int64      `json:"tax"`
	Rounding      int64      `json:"rounding"`
	Total         int64      `json:"total"`
	QRPayload     string     `json:"qr_payload,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	Simulator     bool       `json:"simulator"`
}

type qrPlacedLine struct {
	Name      string   `json:"name"`
	Variant   string   `json:"variant"`
	Qty       int      `json:"qty"`
	Modifiers []string `json:"modifiers"`
	Note      string   `json:"note"`
	Amount    int64    `json:"amount"`
}

func toQrPlaced(p qr.Placed) qrPlacedJSON {
	out := qrPlacedJSON{ID: p.ID, Status: p.Status, Reason: p.Reason, TableName: p.TableName, Subtotal: p.Subtotal, CreatedAt: p.CreatedAt, Lines: make([]qrPlacedLine, 0, len(p.Lines))}
	if pay := p.Payment; pay != nil {
		out.Payment = &qrPaymentJSON{Status: pay.Status, ServiceCharge: pay.ServiceCharge, Tax: pay.Tax, Rounding: pay.Rounding,
			Total: pay.Total, QRPayload: pay.QRPayload, ExpiresAt: pay.ExpiresAt, Simulator: pay.Simulator}
	}
	for _, l := range p.Lines {
		mods := l.Modifiers
		if mods == nil {
			mods = []string{}
		}
		out.Lines = append(out.Lines, qrPlacedLine{Name: l.Name, Variant: l.Variant, Qty: l.Qty, Modifiers: mods, Note: l.Note, Amount: l.Amount})
	}
	return out
}

func (a apiWithFnbQr) GetPublicQrToken(w http.ResponseWriter, r *http.Request, token string) {
	publicHeaders(w)
	if a.limitedRead(w, r, token) {
		return
	}
	m, err := a.public.Menu(r.Context(), token)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toQrMenu(m))
}

// qrOrderIn is the body of a submitted order. There is no price field: whatever else a browser sends is
// not read.
type qrOrderIn struct {
	ID           uuid.UUID `json:"id"`
	CustomerName string    `json:"customer_name"`
	Note         string    `json:"note"`
	Lines        []struct {
		VariantID   uuid.UUID   `json:"variant_id"`
		Qty         int         `json:"qty"`
		ModifierIDs []uuid.UUID `json:"modifier_ids"`
		Note        string      `json:"note"`
	} `json:"lines"`
}

func (a apiWithFnbQr) PostPublicQrTokenOrders(w http.ResponseWriter, r *http.Request, token string) {
	publicHeaders(w)
	// CSRF: no cookie or session is read here, and a JSON body cannot be sent by a plain cross-site form
	// (the browser would need a CORS preflight, which only the registered web origin passes).
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Content-Type harus application/json."))
		return
	}
	ip := httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)
	if a.limited(w, r, a.submit, ip) || a.limited(w, r, a.perTable, "t:"+token) || a.limited(w, r, a.guest, ip+"|"+token) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxQrBody)
	var in qrOrderIn
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	order := qr.NewOrder{ID: in.ID, CustomerName: in.CustomerName, Note: in.Note, Lines: make([]qr.NewLine, 0, len(in.Lines))}
	for _, l := range in.Lines {
		order.Lines = append(order.Lines, qr.NewLine{VariantID: l.VariantID, Qty: l.Qty, ModifierIDs: l.ModifierIDs, Note: l.Note})
	}
	got, err := a.public.Submit(r.Context(), token, order)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toQrPlaced(got))
}

func (a apiWithFnbQr) GetPublicQrTokenOrdersOrderId(w http.ResponseWriter, r *http.Request, token string, orderID openapi_types.UUID) {
	publicHeaders(w)
	if a.limitedRead(w, r, token) {
		return
	}
	got, err := a.public.Status(r.Context(), token, orderID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toQrPlaced(got))
}

type qrTableJSON struct {
	TableID   uuid.UUID  `json:"table_id"`
	OutletID  uuid.UUID  `json:"outlet_id"`
	Name      string     `json:"name"`
	AreaName  *string    `json:"area_name"`
	Token     string     `json:"token"`
	RotatedAt time.Time  `json:"rotated_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	Expired   bool       `json:"expired"`
	Pending   int        `json:"pending"`
}

func toQrTable(t qr.TableQR) qrTableJSON {
	return qrTableJSON{TableID: t.TableID, OutletID: t.OutletID, Name: t.Name, AreaName: t.AreaName, Token: t.Token, RotatedAt: t.RotatedAt,
		ExpiresAt: t.ExpiresAt, Expired: t.Expired, Pending: t.Pending}
}

func (h *fnbQrHandlers) caller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (a apiWithFnbQr) GetFnbQr(w http.ResponseWriter, r *http.Request, params gen.GetFnbQrParams) {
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
	ov, err := a.admin.Overview(r.Context(), p.BusinessID, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	type category struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	type product struct {
		ID         uuid.UUID  `json:"id"`
		Name       string     `json:"name"`
		CategoryID *uuid.UUID `json:"category_id"`
		SoldOut    bool       `json:"sold_out"`
	}
	out := struct {
		Accepting       bool          `json:"accepting"`
		TokenTTLHours   int           `json:"token_ttl_hours"`
		PayMode         string        `json:"pay_mode"`
		PayNowAvailable bool          `json:"pay_now_available"`
		CategoryFilter  bool          `json:"category_filter"`
		CategoryIDs     []uuid.UUID   `json:"category_ids"`
		Categories      []category    `json:"categories"`
		Products        []product     `json:"products"`
		Tables          []qrTableJSON `json:"tables"`
	}{
		Accepting: ov.Settings.Accepting, TokenTTLHours: ov.Settings.TokenTTLHours, PayMode: ov.Settings.PayMode, PayNowAvailable: ov.PayNowAvailable,
		CategoryFilter: ov.Settings.CategoryFilter, CategoryIDs: ov.Settings.CategoryIDs,
		Categories: make([]category, 0, len(ov.Categories)), Products: make([]product, 0, len(ov.Products)), Tables: make([]qrTableJSON, 0, len(ov.Tables)),
	}
	for _, c := range ov.Categories {
		out.Categories = append(out.Categories, category{ID: c.ID, Name: c.Name})
	}
	for _, pr := range ov.Products {
		out.Products = append(out.Products, product{ID: pr.ID, Name: pr.Name, CategoryID: pr.CategoryID, SoldOut: pr.SoldOut})
	}
	for _, t := range ov.Tables {
		out.Tables = append(out.Tables, toQrTable(t))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithFnbQr) PutFnbQrSettings(w http.ResponseWriter, r *http.Request, _ gen.PutFnbQrSettingsParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in gen.FnbQrSettingsInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	patch := qr.SettingsPatch{Accepting: in.Accepting, CategoryFilter: in.CategoryFilter}
	if in.TokenTtlHours != nil {
		v := int(*in.TokenTtlHours)
		patch.TokenTTLHours = &v
	}
	if in.PayMode != nil {
		v := string(*in.PayMode)
		patch.PayMode = &v
	}
	if in.CategoryIds != nil {
		ids := make([]uuid.UUID, 0, len(*in.CategoryIds))
		for _, id := range *in.CategoryIds {
			ids = append(ids, uuid.UUID(id))
		}
		patch.CategoryIDs = &ids
	}
	if err := a.admin.UpdateSettings(r.Context(), p.BusinessID, patch); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithFnbQr) PutFnbQrProductsProductId(w http.ResponseWriter, r *http.Request, productID openapi_types.UUID, _ gen.PutFnbQrProductsProductIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in gen.FnbQrProductInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := a.admin.SetAvailable(r.Context(), p.BusinessID, p.MembershipID, productID, in.Available); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PostPublicQrTokenOrdersOrderIdSimulatePay is the mock provider's "bayar" button of the guest page. It is as open as
// the status read (the token is the key) and limited the same way; the service answers 404 unless the simulator is on.
func (a apiWithFnbQr) PostPublicQrTokenOrdersOrderIdSimulatePay(w http.ResponseWriter, r *http.Request, token string, orderID openapi_types.UUID) {
	publicHeaders(w)
	if a.limitedRead(w, r, token) {
		return
	}
	got, err := a.public.SimulatePay(r.Context(), token, orderID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toQrPlaced(got))
}

func (a apiWithFnbQr) PostFnbQrTablesTableIdRotate(w http.ResponseWriter, r *http.Request, tableID openapi_types.UUID, _ gen.PostFnbQrTablesTableIdRotateParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	got, err := a.admin.Rotate(r.Context(), p.BusinessID, p.Scope, tableID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toQrTable(got))
}
