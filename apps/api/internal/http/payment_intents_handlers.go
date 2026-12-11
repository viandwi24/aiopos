package http

import (
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// maxWebhookBytes bounds a provider notification; they are small JSON documents.
const maxWebhookBytes = 64 << 10

// paymentIntentsHandlers serves QRIS intents for devices, the provider webhook, and the admin
// intents list and orphan screen (CORE-17, US-064). Who may call is the route policy's.
type paymentIntentsHandlers struct {
	svc             payments.Intents
	accountWebhooks payments.AccountWebhooks
	// platformLimit is the bucket of the shared Piti address (every business on the platform key sends from the same few
	// addresses), larger than the per-address bucket of the other providers and of the own-keys addresses.
	platformLimit  *windowLimiter
	webhookLimit   *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// PaymentWebhookLimit is how many provider notifications one address may send per minute. The
// route has no session, so this bounds what a stranger can make the API do.
const PaymentWebhookLimit = 300

// PaymentPlatformWebhookLimit is the larger bucket of the shared Piti address (CORE-38): many businesses, few sender addresses.
const PaymentPlatformWebhookLimit = 6000

type apiWithPaymentIntents struct {
	gen.ServerInterface
	*paymentIntentsHandlers
}

func devicePrincipal(w http.ResponseWriter, r *http.Request) (payments.Device, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindDevice {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return payments.Device{}, false
	}
	return payments.Device{BusinessID: p.BusinessID, OutletID: p.OutletID, DeviceID: p.DeviceID}, true
}

func memberPrincipal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (a apiWithPaymentIntents) PostPaymentIntents(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentIntentsParams) {
	d, ok := devicePrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentIntentsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	it, created, err := a.svc.Create(r.Context(), d, payments.CreateIntent{
		ID: in.Id, OrderID: in.OrderId, ActorID: in.ActorId, MethodCode: in.MethodCode, Amount: in.Amount,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, toGenIntent(it))
}

func (a apiWithPaymentIntents) GetPaymentIntentsIntentId(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	d, ok := devicePrincipal(w, r)
	if !ok {
		return
	}
	it, err := a.svc.Get(r.Context(), d, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenIntent(it))
}

func (a apiWithPaymentIntents) PostPaymentIntentsIntentIdCancel(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	d, ok := devicePrincipal(w, r)
	if !ok {
		return
	}
	it, err := a.svc.Cancel(r.Context(), d, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenIntent(it))
}

// PostPaymentIntentsIntentIdRenewQr gives a pending intent a current QR (Piti QRs live minutes, the intent 15).
func (a apiWithPaymentIntents) PostPaymentIntentsIntentIdRenewQr(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	d, ok := devicePrincipal(w, r)
	if !ok {
		return
	}
	it, err := a.svc.RenewQR(r.Context(), d, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenIntent(it))
}

// PostWebhooksPaymentsProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithPaymentIntents) PostWebhooksPaymentsProvider(w http.ResponseWriter, r *http.Request, provider string) {
	limit := a.webhookLimit
	if provider == "piti" && a.platformLimit != nil {
		limit = a.platformLimit
	}
	if wait, ok := limit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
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
	if err := a.svc.HandleWebhook(r.Context(), provider, r.Header, body); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"received": true})
}

// PostWebhooksPaymentsPitiAccountId is the own-keys address of one account (CORE-38): same raw-body rules as above.
func (a apiWithPaymentIntents) PostWebhooksPaymentsPitiAccountId(w http.ResponseWriter, r *http.Request, accountID uuid.UUID) {
	if a.accountWebhooks == nil {
		httpx.WriteProblem(w, r, payments.ErrProviderUnknown)
		return
	}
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
	if err := a.accountWebhooks.HandleAccountWebhook(r.Context(), payments.ProviderPitiOwn, accountID, r.Header, body); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"received": true})
}

func (a apiWithPaymentIntents) GetPaymentsIntents(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsIntentsParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	outlets, err := p.Scope.Filter(nil)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	f := payments.IntentFilter{Outlets: outlets}
	if params.Status != nil {
		f.Status = string(*params.Status)
	}
	if params.Limit != nil {
		f.Limit = *params.Limit
	}
	if params.Cursor != nil {
		f.Cursor = *params.Cursor
	}
	list, next, err := a.svc.List(r.Context(), p.BusinessID, f)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.AdminPaymentIntent, 0, len(list))
	for _, it := range list {
		items = append(items, toGenAdminIntent(it))
	}
	var nextp *string
	if next != "" {
		nextp = &next
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": nextp})
}

func (a apiWithPaymentIntents) GetPaymentsOrphans(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsOrphansParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	outlets, err := p.Scope.Filter(nil)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	list, err := a.svc.Orphans(r.Context(), p.BusinessID, outlets, params.Resolved != nil && *params.Resolved)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.OrphanPayment, 0, len(list))
	for _, o := range list {
		items = append(items, toGenOrphan(o))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithPaymentIntents) PostPaymentsOrphansIntentIdLink(w http.ResponseWriter, r *http.Request, id uuid.UUID, _ gen.PostPaymentsOrphansIntentIdLinkParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentsOrphansIntentIdLinkJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	note := ""
	if in.Note != nil {
		note = *in.Note
	}
	o, err := a.svc.Link(r.Context(), p.BusinessID, id, in.OrderId, note, p.Scope, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenOrphan(o))
}

func (a apiWithPaymentIntents) PostPaymentsOrphansIntentIdRefundedOutside(w http.ResponseWriter, r *http.Request, id uuid.UUID, _ gen.PostPaymentsOrphansIntentIdRefundedOutsideParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentsOrphansIntentIdRefundedOutsideJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	o, err := a.svc.RefundedOutside(r.Context(), p.BusinessID, id, in.Note, p.Scope, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenOrphan(o))
}

func (a apiWithPaymentIntents) PostPaymentsMockSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsMockSimulateParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentsMockSimulateJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	it, err := a.svc.Simulate(r.Context(), p.BusinessID, in.IntentId, string(in.Outcome), in.Amount)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenAdminIntent(it))
}

func toGenIntent(it payments.Intent) gen.PaymentIntent {
	return gen.PaymentIntent{
		Id: it.ID, OrderId: it.OrderID, MethodCode: it.MethodCode, Amount: it.Amount, Status: gen.PaymentIntentStatus(it.Status),
		QrPayload: it.QRPayload, ExpiresAt: it.ExpiresAt, CapturedAt: it.CapturedAt, CapturedAmount: it.CapturedAmount,
		PaymentId: it.PaymentID, QrExpiresAt: it.QRExpiresAt,
	}
}

func toGenAdminIntent(it payments.Intent) gen.AdminPaymentIntent {
	out := gen.AdminPaymentIntent{
		Id: it.ID, OrderId: it.OrderID, OutletId: it.OutletID, DeviceId: it.DeviceID, MethodCode: it.MethodCode,
		ProviderCode: it.ProviderCode, Amount: it.Amount, CapturedAmount: it.CapturedAmount,
		Status: gen.AdminPaymentIntentStatus(it.Status), LateCapture: it.LateCapture, ExpiresAt: it.ExpiresAt,
		CreatedAt: it.CreatedAt, CapturedAt: it.CapturedAt, ClosedAt: it.ClosedAt, PaymentId: it.PaymentID,
	}
	if it.ProviderRef != "" {
		ref := it.ProviderRef
		out.ProviderRef = &ref
	}
	return out
}

func toGenOrphan(o payments.Orphan) gen.OrphanPayment {
	out := gen.OrphanPayment{Intent: toGenAdminIntent(o.Intent), Reason: gen.OrphanPaymentReason(o.Reason)}
	if res := o.Resolution; res != nil {
		out.Resolution = &struct {
			Action     gen.OrphanPaymentResolutionAction `json:"action"`
			Note       *string                           `json:"note"`
			OrderId    *uuid.UUID                        `json:"order_id"`
			PaymentId  *uuid.UUID                        `json:"payment_id"`
			ResolvedAt time.Time                         `json:"resolved_at"`
			ResolvedBy uuid.UUID                         `json:"resolved_by"`
		}{Action: gen.OrphanPaymentResolutionAction(res.Action), OrderId: res.OrderID, PaymentId: res.PaymentID,
			ResolvedAt: res.ResolvedAt, ResolvedBy: res.ResolvedBy}
		if res.Note != "" {
			n := res.Note
			out.Resolution.Note = &n
		}
	}
	return out
}
