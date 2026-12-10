package http

import (
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	broadcast "pos/api/internal/modules/broadcast/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// PublicBroadcastLimit is how many consent-page calls one address may make per minute (a link opened, a button
// pressed). Assumption: a person never needs more; a scanner that does is slowed down.
const PublicBroadcastLimit = 60

// broadcastHandlers serves the module crm.broadcast (MOD-10): the admin API, the provider webhook and the public
// consent pages. Who may call the admin API is the route policy's; the module switch is the service's. The public
// pages are proven by the signed link of the customer, the webhook by the provider's signature.
type broadcastHandlers struct {
	svc            broadcast.Service
	webhookLimit   *windowLimiter
	publicLimit    *windowLimiter
	proxyHops      int
	clientIPHeader string
}

// apiWithBroadcast puts the handlers over the rest of the API (see apiWithAuth).
type apiWithBroadcast struct {
	gen.ServerInterface
	*broadcastHandlers
}

func (h *broadcastHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, broadcast.Actor, bool) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return uuid.Nil, broadcast.Actor{}, false
	}
	return p.BusinessID, broadcast.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}, true
}

func (h *broadcastHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

type broadcastSegmentJSON struct {
	VisitedWithinDays    *int   `json:"visited_within_days"`
	NotVisitedWithinDays *int   `json:"not_visited_within_days"`
	MinSpend             *int64 `json:"min_spend"`
	HasKasbon            bool   `json:"has_kasbon"`
}

func (s broadcastSegmentJSON) toAPI() broadcast.Segment { return broadcast.Segment(s) }

type broadcastStatsJSON struct {
	Total     int64 `json:"total"`
	Pending   int64 `json:"pending"`
	Sent      int64 `json:"sent"`
	Delivered int64 `json:"delivered"`
	Read      int64 `json:"read"`
	Failed    int64 `json:"failed"`
	Skipped   int64 `json:"skipped"`
}

type broadcastCampaignJSON struct {
	ID          uuid.UUID            `json:"id"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	Segment     broadcastSegmentJSON `json:"segment"`
	Mode        string               `json:"mode"`
	Status      string               `json:"status"`
	ScheduledAt *time.Time           `json:"scheduled_at"`
	StartedAt   *time.Time           `json:"started_at"`
	FinishedAt  *time.Time           `json:"finished_at"`
	CreatedAt   time.Time            `json:"created_at"`
	Stats       broadcastStatsJSON   `json:"stats"`
}

func toBroadcastCampaign(c broadcast.Campaign) broadcastCampaignJSON {
	return broadcastCampaignJSON{
		ID: c.ID, Name: c.Name, Body: c.Body, Segment: broadcastSegmentJSON(c.Segment), Mode: c.Mode, Status: c.Status,
		ScheduledAt: c.ScheduledAt, StartedAt: c.StartedAt, FinishedAt: c.FinishedAt, CreatedAt: c.CreatedAt,
		Stats: broadcastStatsJSON(c.Stats),
	}
}

type broadcastRecipientJSON struct {
	ID           uuid.UUID  `json:"id"`
	CustomerID   uuid.UUID  `json:"customer_id"`
	CustomerName string     `json:"customer_name"`
	Status       string     `json:"status"`
	SkipReason   *string    `json:"skip_reason"`
	ErrorCode    *string    `json:"error_code"`
	SentAt       *time.Time `json:"sent_at"`
	DeliveredAt  *time.Time `json:"delivered_at"`
	ReadAt       *time.Time `json:"read_at"`
	FailedAt     *time.Time `json:"failed_at"`
	WaLink       *string    `json:"wa_link"`
	CreatedAt    time.Time  `json:"created_at"`
}

func toBroadcastRecipient(r broadcast.Recipient) broadcastRecipientJSON {
	return broadcastRecipientJSON(r)
}

type broadcastConsentJSON struct {
	CustomerID   uuid.UUID  `json:"customer_id"`
	Status       string     `json:"status"`
	Source       *string    `json:"source"`
	ConsentedAt  *time.Time `json:"consented_at"`
	OptedOutAt   *time.Time `json:"opted_out_at"`
	HasPhone     bool       `json:"has_phone"`
	ConsentWords string     `json:"consent_wording"`
	OptInLink    *string    `json:"opt_in_link"`
	WaOptInLink  *string    `json:"wa_opt_in_link"`
	History      []struct {
		Kind      string    `json:"kind"`
		Source    string    `json:"source"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"history"`
}

// toBroadcastConsent is the answer for the admin. The customer's agree link (and the wa.me text that carries it)
// goes only to a caller with broadcast.manage: with it a cashier could open the link and press "Saya setuju",
// recording a consent that looks like the customer's own (review wave 8, m1). Others still record `staff` consent.
func toBroadcastConsent(c broadcast.Consent, withLinks bool) broadcastConsentJSON {
	out := broadcastConsentJSON{
		CustomerID: c.CustomerID, Status: c.Status, Source: c.Source, ConsentedAt: c.ConsentedAt, OptedOutAt: c.OptedOutAt,
		HasPhone: c.HasPhone, ConsentWords: c.ConsentWords,
	}
	if withLinks {
		out.OptInLink, out.WaOptInLink = &c.OptInLink, c.WaOptInLink
	}
	out.History = make([]struct {
		Kind      string    `json:"kind"`
		Source    string    `json:"source"`
		CreatedAt time.Time `json:"created_at"`
	}, 0, len(c.History))
	for _, e := range c.History {
		out.History = append(out.History, struct {
			Kind      string    `json:"kind"`
			Source    string    `json:"source"`
			CreatedAt time.Time `json:"created_at"`
		}{e.Kind, e.Source, e.CreatedAt})
	}
	return out
}

type broadcastSettingsJSON struct {
	ConsentWording string     `json:"consent_wording"`
	Footer         string     `json:"footer"`
	IsDefault      bool       `json:"is_default"`
	UpdatedAt      *time.Time `json:"updated_at"`
}

func (a apiWithBroadcast) GetBroadcastSettings(w http.ResponseWriter, r *http.Request, _ gen.GetBroadcastSettingsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	s, err := a.svc.GetSettings(r.Context(), biz)
	a.reply(w, r, http.StatusOK, broadcastSettingsJSON(s), err)
}

func (a apiWithBroadcast) PutBroadcastSettings(w http.ResponseWriter, r *http.Request, _ gen.PutBroadcastSettingsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		ConsentWording string `json:"consent_wording"`
		Footer         string `json:"footer"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.SaveSettings(r.Context(), biz, broadcast.Settings{ConsentWording: in.ConsentWording, Footer: in.Footer}, by)
	a.reply(w, r, http.StatusOK, broadcastSettingsJSON(s), err)
}

func (a apiWithBroadcast) GetBroadcastSummary(w http.ResponseWriter, r *http.Request, _ gen.GetBroadcastSummaryParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	s, err := a.svc.Summary(r.Context(), biz)
	a.reply(w, r, http.StatusOK, map[string]any{
		"opted_in": s.OptedIn, "opted_out": s.OptedOut, "with_phone": s.WithPhone, "provider_ready": s.ProviderReady,
	}, err)
}

func (a apiWithBroadcast) PostBroadcastSegmentsPreview(w http.ResponseWriter, r *http.Request, _ gen.PostBroadcastSegmentsPreviewParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		Segment broadcastSegmentJSON `json:"segment"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := a.svc.PreviewSegment(r.Context(), biz, in.Segment.toAPI())
	a.reply(w, r, http.StatusOK, map[string]any{"eligible": p.Eligible, "matching": p.Matching}, err)
}

func (a apiWithBroadcast) GetBroadcastCampaigns(w http.ResponseWriter, r *http.Request, _ gen.GetBroadcastCampaignsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Campaigns(r.Context(), biz)
	items := make([]broadcastCampaignJSON, 0, len(list))
	for _, c := range list {
		items = append(items, toBroadcastCampaign(c))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithBroadcast) PostBroadcastCampaigns(w http.ResponseWriter, r *http.Request, _ gen.PostBroadcastCampaignsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		ID          uuid.UUID            `json:"id"`
		Name        string               `json:"name"`
		Body        string               `json:"body"`
		Segment     broadcastSegmentJSON `json:"segment"`
		Mode        string               `json:"mode"`
		ScheduledAt *time.Time           `json:"scheduled_at"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.CreateCampaign(r.Context(), biz, broadcast.CampaignInput{
		ID: in.ID, Name: in.Name, Body: in.Body, Segment: in.Segment.toAPI(), Mode: in.Mode, ScheduledAt: in.ScheduledAt,
	}, by)
	a.reply(w, r, http.StatusCreated, toBroadcastCampaign(c), err)
}

func (a apiWithBroadcast) GetBroadcastCampaignsCampaignId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetBroadcastCampaignsCampaignIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	c, err := a.svc.Campaign(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, toBroadcastCampaign(c), err)
}

func (a apiWithBroadcast) PostBroadcastCampaignsCampaignIdSend(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostBroadcastCampaignsCampaignIdSendParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	c, err := a.svc.Send(r.Context(), biz, id, by)
	a.reply(w, r, http.StatusOK, toBroadcastCampaign(c), err)
}

func (a apiWithBroadcast) PostBroadcastCampaignsCampaignIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostBroadcastCampaignsCampaignIdCancelParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	c, err := a.svc.Cancel(r.Context(), biz, id, by)
	a.reply(w, r, http.StatusOK, toBroadcastCampaign(c), err)
}

func (a apiWithBroadcast) GetBroadcastCampaignsCampaignIdRecipients(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, params gen.GetBroadcastCampaignsCampaignIdRecipientsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var status, cursor string
	var limit int
	if params.Status != nil {
		status = string(*params.Status)
	}
	if params.Cursor != nil {
		cursor = *params.Cursor
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	page, err := a.svc.Recipients(r.Context(), biz, id, status, cursor, limit)
	items := make([]broadcastRecipientJSON, 0, len(page.Items))
	for _, rec := range page.Items {
		items = append(items, toBroadcastRecipient(rec))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items, "next": page.Next}, err)
}

func (h *broadcastHandlers) canManage(r *http.Request) bool {
	p, ok := auth.PrincipalFrom(r.Context())
	return ok && p.Can(auth.BroadcastManage)
}

func (a apiWithBroadcast) GetBroadcastCampaignsCampaignIdRecipientsRecipientId(w http.ResponseWriter, r *http.Request, id, recipientID openapi_types.UUID, _ gen.GetBroadcastCampaignsCampaignIdRecipientsRecipientIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rec, err := a.svc.RecipientLink(r.Context(), biz, id, recipientID)
	a.reply(w, r, http.StatusOK, toBroadcastRecipient(rec), err)
}

func (a apiWithBroadcast) PostBroadcastCampaignsCampaignIdRecipientsRecipientIdMarkSent(w http.ResponseWriter, r *http.Request, id, recipientID openapi_types.UUID, _ gen.PostBroadcastCampaignsCampaignIdRecipientsRecipientIdMarkSentParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	rec, err := a.svc.MarkSent(r.Context(), biz, id, recipientID, by)
	a.reply(w, r, http.StatusOK, toBroadcastRecipient(rec), err)
}

func (a apiWithBroadcast) GetBroadcastCustomersCustomerIdConsent(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetBroadcastCustomersCustomerIdConsentParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	c, err := a.svc.Consent(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, toBroadcastConsent(c, a.canManage(r)), err)
}

func (a apiWithBroadcast) PostBroadcastCustomersCustomerIdConsent(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostBroadcastCustomersCustomerIdConsentParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.RecordConsent(r.Context(), biz, id, in.Action, by)
	a.reply(w, r, http.StatusOK, toBroadcastConsent(c, a.canManage(r)), err)
}

func (a apiWithBroadcast) PostBroadcastMockSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostBroadcastMockSimulateParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		RecipientID uuid.UUID `json:"recipient_id"`
		Type        string    `json:"type"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	err := a.svc.Simulate(r.Context(), biz, in.RecipientID, in.Type)
	a.reply(w, r, http.StatusOK, map[string]any{"ok": true}, err)
}

// PostWebhooksBroadcastProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithBroadcast) PostWebhooksBroadcastProvider(w http.ResponseWriter, r *http.Request, providerCode string) {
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

func (a apiWithBroadcast) publicGuard(w http.ResponseWriter, r *http.Request) bool {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	if wait, ok := a.publicLimit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return false
	}
	return true
}

func publicConsentJSON(c broadcast.PublicConsent) map[string]any {
	return map[string]any{"business_name": c.BusinessName, "wording": c.Wording, "status": c.Status}
}

func (a apiWithBroadcast) GetPublicBroadcastToken(w http.ResponseWriter, r *http.Request, token string) {
	if !a.publicGuard(w, r) {
		return
	}
	c, err := a.svc.PublicConsent(r.Context(), token)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, publicConsentJSON(c))
}

func (a apiWithBroadcast) PostPublicBroadcastToken(w http.ResponseWriter, r *http.Request, token string) {
	if !a.publicGuard(w, r) {
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.PublicConsentChange(r.Context(), token, in.Action)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, publicConsentJSON(c))
}
