package http

import (
	"io"
	"net/http"
	"sync"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	receipts "pos/api/internal/core/receipts/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// PublicReceiptLimit is how many digital receipts one address may open per minute
// (api-conventions.md section 8).
const PublicReceiptLimit = 60

// PublicReviewLimit is how many reviews one address may send per hour (PAR-10), on top of PublicReceiptLimit.
const PublicReviewLimit = 5

// receiptsHandlers serves the public digital receipt (CORE-22). The token in the path is the only
// credential; the access log writes the route pattern, so the token never reaches a log line.
type receiptsHandlers struct {
	// files serves the logo behind the receipt token (PAR-01); nil answers 404.
	files          platform.Files
	svc            receipts.Service
	limit          *windowLimiter
	reviewLimit    *windowLimiter // PublicReviewLimit per hour per address, on top of limit
	proxyHops      int
	clientIPHeader string
}

// apiWithReceipts puts the receipt handler over the rest of the API (see apiWithAuth).
type apiWithReceipts struct {
	gen.ServerInterface
	*receiptsHandlers
}

func (a apiWithReceipts) GetPublicReceiptsToken(w http.ResponseWriter, r *http.Request, token string) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	if wait, ok := a.limit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	rc, err := a.svc.Public(r.Context(), token)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := toPublicReceipt(rc)
	if rc.Review != nil {
		out.Review = &struct {
			Submitted bool `json:"submitted"`
		}{Submitted: rc.Review.Submitted}
	}
	if rc.ShowLogo && rc.LogoFileID != nil && a.files != nil {
		u := "/v1/public/receipts/" + token + "/logo"
		out.LogoUrl = &u
	}
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

// GetPublicReceiptsTokenLogo serves the thumbnail of the business logo for a digital receipt. The receipt token is
// checked exactly like the page itself (same limit, same not-found and expiry), and the logo shown is the one of
// the business the receipt belongs to.
func (a apiWithReceipts) GetPublicReceiptsTokenLogo(w http.ResponseWriter, r *http.Request, token string) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	if wait, ok := a.limit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	rc, err := a.svc.Public(r.Context(), token)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if !rc.ShowLogo || rc.LogoFileID == nil || a.files == nil {
		httpx.WriteProblem(w, r, apperr.ErrNotFound.WithDetail("Usaha ini belum punya logo."))
		return
	}
	c, err := a.files.Open(r.Context(), rc.BusinessID, *rc.LogoFileID, true)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	defer c.Body.Close()
	writeImage(w, c)
	_, _ = io.Copy(w, c.Body)
}

func toPublicReceipt(rc receipts.Receipt) gen.PublicReceipt {
	out := gen.PublicReceipt{
		BusinessName: rc.BusinessName, OutletName: rc.OutletName, OutletAddress: rc.OutletAddress,
		Number: rc.Number, Status: gen.PublicReceiptStatus(rc.Status), ClosedAt: rc.ClosedAt,
		ExpiresAt: rc.ExpiresAt, TimeZone: rc.TimeZone, CashierName: rc.CashierName, ShowLogo: rc.ShowLogo,
		Subtotal: rc.Subtotal, DiscountTotal: rc.DiscountTotal, ServiceChargeTotal: rc.ServiceChargeTotal,
		TaxTotal: rc.TaxTotal, Rounding: rc.Rounding, Total: rc.Total, Change: rc.Change,
		RefundedTotal: rc.RefundedTotal, Footer: rc.Footer,
		NumberPrefix: optText(rc.NumberPrefix), Sequence: optText(rc.Sequence), TotalQty: optText(rc.TotalQty), TaxPercent: optText(rc.TaxPercent),
	}
	var taxRows, feeRows []gen.ReceiptCharge
	for _, t := range rc.Taxes {
		c := gen.ReceiptCharge{Name: t.Name, Amount: t.Amount}
		if t.RateBP > 0 {
			rate := t.RateBP
			c.RateBp = &rate
		}
		taxRows = append(taxRows, c)
	}
	for _, f := range rc.Fees {
		feeRows = append(feeRows, gen.ReceiptCharge{Name: f.Name, Amount: f.Amount})
	}
	if len(taxRows) > 0 {
		out.Taxes = &taxRows
	}
	if len(feeRows) > 0 {
		out.Fees = &feeRows
	}
	out.Lines = make([]struct {
		Amount    gen.Money `json:"amount"`
		Modifiers []string  `json:"modifiers"`
		Name      string    `json:"name"`
		Qty       string    `json:"qty"`
		UnitPrice gen.Money `json:"unit_price"`
	}, len(rc.Lines))
	for i, l := range rc.Lines {
		out.Lines[i].Amount, out.Lines[i].Modifiers, out.Lines[i].Name = l.Amount, l.Modifiers, l.Name
		out.Lines[i].Qty, out.Lines[i].UnitPrice = l.Qty, l.UnitPrice
	}
	out.Payments = make([]struct {
		Amount gen.Money `json:"amount"`
		Method string    `json:"method"`
	}, len(rc.Payments))
	for i, p := range rc.Payments {
		out.Payments[i].Amount, out.Payments[i].Method = p.Amount, p.Method
	}
	return out
}

// windowLimiter counts requests per key in fixed one-minute windows, in memory. Each API instance
// counts on its own, which is enough for a page that only slows down guessing (128-bit tokens).
type windowLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	start  time.Time
	counts map[string]int
}

func newWindowLimiter(max int, window time.Duration, now func() time.Time) *windowLimiter {
	if now == nil {
		now = time.Now
	}
	return &windowLimiter{max: max, window: window, now: now, counts: map[string]int{}}
}

// allow counts one request of key. When the key is over the limit it answers false and the whole
// seconds until the window ends (at least 1).
func (l *windowLimiter) allow(key string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.start) >= l.window {
		l.start = now
		clear(l.counts) // a new window: memory never grows past one minute of addresses
	}
	l.counts[key]++
	if l.counts[key] <= l.max {
		return 0, true
	}
	wait := int((l.window - now.Sub(l.start) + time.Second - 1) / time.Second)
	return max(wait, 1), false
}

// PostPublicReceiptsTokenReview takes a buyer's rating from the digital receipt (PAR-10). The token is the only
// credential and is bound to one order; one review per order. Both limits count every attempt, so guessing tokens
// through this route is no faster than through the receipt page.
func (a apiWithReceipts) PostPublicReceiptsTokenReview(w http.ResponseWriter, r *http.Request, token string) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	ip := httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)
	if wait, ok := a.limit.allow(ip); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	if wait, ok := a.reviewLimit.allow(ip); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	var in gen.PostPublicReceiptsTokenReviewJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	ri := receipts.ReviewInput{Rating: in.Rating}
	if in.Comment != nil {
		ri.Comment = *in.Comment
	}
	if in.Nickname != nil {
		ri.Nickname = *in.Nickname
	}
	if err := a.svc.SubmitReview(r.Context(), token, ri); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, map[string]bool{"submitted": true})
}

func reviewCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, false
	}
	return p, true
}

// GetReviews is the owner's list and summary (report.view, by the route policy).
func (a apiWithReceipts) GetReviews(w http.ResponseWriter, r *http.Request, params gen.GetReviewsParams) {
	p, ok := reviewCaller(w, r)
	if !ok {
		return
	}
	f := receipts.ReviewFilter{}
	if params.Rating != nil {
		f.Rating = *params.Rating
	}
	if params.IncludeHidden != nil {
		f.IncludeHidden = *params.IncludeHidden
	}
	if params.Limit != nil {
		f.Limit = *params.Limit
	}
	if params.Offset != nil {
		f.Offset = *params.Offset
	}
	l, err := a.svc.ListReviews(r.Context(), p.BusinessID, f)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.ReviewList{Enabled: l.Enabled, Total: l.Total, Items: make([]gen.Review, 0, len(l.Items))}
	out.Summary.Count, out.Summary.Average, out.Summary.RecentCount = l.Summary.Total, l.Summary.Average, l.Summary.Recent
	out.Summary.Distribution = l.Summary.Distribution[:]
	for _, v := range l.Items {
		out.Items = append(out.Items, gen.Review{
			Id: v.ID, OrderId: v.OrderID, OrderNumber: v.OrderNumber, Rating: v.Rating, Comment: v.Comment,
			Nickname: v.Nickname, CreatedAt: v.CreatedAt, HiddenAt: v.HiddenAt, HiddenReason: v.HiddenReason,
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

// PutReviewsSettings switches the feature (settings.manage, by the route policy).
func (a apiWithReceipts) PutReviewsSettings(w http.ResponseWriter, r *http.Request, _ gen.PutReviewsSettingsParams) {
	p, ok := reviewCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutReviewsSettingsJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := a.svc.SetReviewsEnabled(r.Context(), p.BusinessID, p, in.Enabled); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]bool{"enabled": in.Enabled})
}

// PostReviewsReviewIdHide hides one review (review.manage, by the route policy).
func (a apiWithReceipts) PostReviewsReviewIdHide(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostReviewsReviewIdHideParams) {
	p, ok := reviewCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostReviewsReviewIdHideJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := a.svc.HideReview(r.Context(), p.BusinessID, id, p, in.Reason); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
